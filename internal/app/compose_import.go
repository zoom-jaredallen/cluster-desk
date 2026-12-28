package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"go.yaml.in/yaml/v3"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	stackInputLimit     = 256 << 10
	stackComponentLimit = 20
	stackVolumeLimit    = 20
	stackFindingLimit   = 100
)

type stackDraft = client.StackDraft
type importFinding = client.StackFinding

// Decode into syntax nodes only. Compose loaders can read other files and
// resolve the environment. The import boundary must do neither.
func stackDocument(d *yaml.Decoder) (*yaml.Node, error) {
	var doc yaml.Node
	if err := d.Decode(&doc); errors.Is(err, io.EOF) {
		return nil, io.EOF
	} else if err != nil {
		// Parser diagnostics can echo source and values.
		return nil, kube.E(400, "Invalid YAML. Check indentation and delimiters.")
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, kube.E(400, "Each YAML document must contain one mapping.")
	}
	count := 0
	if !validStackNode(&doc, 0, &count) {
		return nil, kube.E(400, "Use bounded YAML with unique text keys, ordinary scalars and no aliases or explicit tags.")
	}
	return doc.Content[0], nil
}

func validStackNode(node *yaml.Node, depth int, count *int) bool {
	*count++
	if depth > 24 || *count > 12000 || node.Anchor != "" || node.Kind == yaml.AliasNode || node.Style&yaml.TaggedStyle != 0 {
		return false
	}
	switch node.Kind {
	case yaml.ScalarNode:
		return len(node.Value) <= 8192 && slices.Contains([]string{"!!str", "!!int", "!!float", "!!bool", "!!null"}, node.ShortTag())
	case yaml.MappingNode:
		seen := make(map[string]bool, len(node.Content)/2)
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" || seen[key.Value] || len(key.Value) > 256 {
				return false
			}
			seen[key.Value] = true
		}
	}
	for _, child := range node.Content {
		if !validStackNode(child, depth+1, count) {
			return false
		}
	}
	return true
}

func stackMap(node *yaml.Node, walk func(*yaml.Node, *yaml.Node)) {
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i < len(node.Content); i += 2 {
		walk(node.Content[i], node.Content[i+1])
	}
}

func stackValue(node *yaml.Node, key string) *yaml.Node {
	var value *yaml.Node
	stackMap(node, func(k, v *yaml.Node) {
		if k.Value == key {
			value = v
		}
	})
	return value
}

func stackText(node *yaml.Node) string {
	if node != nil && node.Kind == yaml.ScalarNode && node.ShortTag() == "!!str" {
		return node.Value
	}
	return ""
}

func stackInt(node *yaml.Node) (int, bool) {
	if node == nil || node.Kind != yaml.ScalarNode || !slices.Contains([]string{"!!str", "!!int"}, node.ShortTag()) {
		return 0, false
	}
	n, err := strconv.Atoi(node.Value)
	return n, err == nil
}

type composeImport struct {
	draft    stackDraft
	findings []importFinding
}

func parseStack(raw []byte) (stackDraft, []importFinding, error) {
	if len(raw) > stackInputLimit {
		return stackDraft{}, nil, kube.E(413, "Compose input exceeds 256 KiB.")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	doc, err := stackDocument(decoder)
	if errors.Is(err, io.EOF) {
		err = kube.E(400, "Enter one Compose document.")
	}
	if err != nil {
		return stackDraft{}, nil, err
	}
	if _, err := stackDocument(decoder); err != io.EOF {
		return stackDraft{}, nil, kube.E(400, "Enter one Compose document.")
	}
	services := stackValue(doc, "services")
	if services == nil || services.Kind != yaml.MappingNode || len(services.Content) == 0 || len(services.Content) > 2*stackComponentLimit {
		return stackDraft{}, nil, kube.E(400, "Describe between one and 20 services in a services mapping.")
	}
	q := composeImport{draft: stackDraft{Version: 1, Name: "application", Components: []client.ComponentSpec{}, Volumes: []client.StackVolume{}}}
	if name := stackValue(doc, "name"); name != nil {
		if value := stackText(name); kube.Label(value) {
			q.draft.Name = value
		} else {
			q.find(name, "name", "This stack name needs editing.", "Choose a Kubernetes label.", true)
		}
	}
	stackMap(doc, func(k, v *yaml.Node) {
		switch k.Value {
		case "name", "services":
		case "version":
			q.find(k, "version", "The Compose version is informational.", "Review the supported mappings.", false)
		case "volumes":
			q.volumes(v)
		default:
			q.unsupported(k, "")
		}
	})
	stackMap(services, q.service)
	if len(q.draft.Components) != 0 {
		if _, err := stackOrder(q.draft); err != nil {
			q.find(services, "services", "The dependencies reference a missing service or form a cycle.", "Choose a valid startup order in the draft.", true)
		}
	}
	return q.draft, q.findings, nil
}

var composeField = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,47}$`)

func (q *composeImport) unsupported(k *yaml.Node, parent string) {
	field := "unsupported field"
	if composeField.MatchString(k.Value) {
		field = k.Value
	}
	q.find(k, parent+field, "This Compose field has no supported stack mapping.", "Remove it or configure the equivalent separately.", true)
}

func (q *composeImport) find(node *yaml.Node, field, message, resolution string, block bool) {
	if len(q.findings) == stackFindingLimit {
		return
	}
	if len(q.findings) == stackFindingLimit-1 {
		field, message, resolution, block = "document", "Additional findings were omitted.", "Simplify the document and import again.", true
	}
	q.findings = append(q.findings, importFinding{Line: node.Line, Field: field, Message: message, Resolution: resolution, Blocking: block})
}

func (q *composeImport) volumeSlot(slot string) bool {
	for _, v := range q.draft.Volumes {
		if v.Slot == slot {
			return true
		}
	}
	if len(q.draft.Volumes) >= stackVolumeLimit || !kube.Label(slot) {
		return false
	}
	q.draft.Volumes = append(q.draft.Volumes, client.StackVolume{Slot: slot})
	return true
}

func (q *composeImport) volumes(v *yaml.Node) {
	if v.Kind != yaml.MappingNode && v.ShortTag() != "!!null" {
		q.find(v, "volumes", "This volume declaration is invalid.", "Use named volumes in a mapping.", true)
		return
	}
	stackMap(v, func(k, value *yaml.Node) {
		if !q.volumeSlot(k.Value) {
			q.find(k, "volumes", "The volume name is invalid or the slot limit was reached.", "Use up to 20 volume names that are valid DNS labels.", true)
			return
		}
		if value.ShortTag() != "!!null" && (value.Kind != yaml.MappingNode || len(value.Content) != 0) {
			q.find(k, "volumes."+k.Value, "Compose volume options are not applied.", "Bind this slot to an existing claim or create an empty claim.", true)
		}
	})
}

func (q *composeImport) service(k, v *yaml.Node) {
	name := k.Value
	if !validServiceName(name) || len(name) > 52 || v.Kind != yaml.MappingNode {
		q.find(k, "services", "A service name or its settings are invalid.", "Use a Kubernetes Service name up to 52 characters and a mapping.", true)
		return
	}
	field := "services." + name + "."
	d := client.ImageDeploymentDraftV1{Name: name, Replicas: 1, CPURequest: "100m", MemoryRequest: "128Mi", Environment: []client.ImageEnvironmentRef{}, Mounts: []client.ImageClaimMount{}, Ports: []int{}}
	c := client.ComponentSpec{Id: name, Name: name, Kind: "Deployment", Container: "main", Deployment: &d}
	var scaled bool
	stackMap(v, func(key, value *yaml.Node) {
		switch key.Value {
		case "image":
			if image := stackText(value); validWorkImage(image) {
				d.Image = image
			} else {
				q.find(key, field+"image", "This image cannot be imported.", "Enter an explicit image reference without interpolation or credentials.", true)
			}
		case "scale":
			if n, ok := stackInt(value); ok && n >= 1 && n <= 1000 {
				d.Replicas, scaled = n, true
			} else {
				q.find(key, field+"scale", "The replica count is invalid.", "Choose between 1 and 1000 replicas.", true)
			}
		case "deploy":
			q.deploy(value, field+"deploy.", &d)
		case "ports", "expose":
			q.ports(key, value, field+key.Value, &d)
		case "depends_on":
			q.dependencies(key, value, field+"depends_on", &c)
		case "volumes":
			q.mounts(key, value, field+"volumes", &d)
		case "environment":
			q.environment(key, value, field+"environment", &d)
		default:
			q.unsupported(key, field)
		}
	})
	if deployReplicas := stackValue(stackValue(v, "deploy"), "replicas"); scaled && deployReplicas != nil {
		q.find(deployReplicas, field+"deploy.replicas", "The source declares both scale and deploy.replicas.", "Review the intended replica count.", true)
	}
	if d.Image == "" && stackValue(v, "image") == nil {
		q.find(k, field+"image", "The service needs an image.", "Choose a published image and pin its digest before deploy.", true)
	}
	c.Image = d.Image
	q.draft.Components = append(q.draft.Components, c)
}

func (q *composeImport) deploy(v *yaml.Node, field string, d *client.ImageDeploymentDraftV1) {
	if v.Kind != yaml.MappingNode {
		q.find(v, strings.TrimSuffix(field, "."), "Deployment settings must be a mapping.", "Set the replica count in the draft.", true)
		return
	}
	stackMap(v, func(k, n *yaml.Node) {
		if k.Value != "replicas" {
			q.unsupported(k, field)
			return
		}
		if count, ok := stackInt(n); ok && count >= 1 && count <= 1000 {
			d.Replicas = count
		} else {
			q.find(k, field+"replicas", "The replica count is invalid.", "Choose between 1 and 1000 replicas.", true)
		}
	})
}

func (q *composeImport) ports(key, v *yaml.Node, field string, d *client.ImageDeploymentDraftV1) {
	if v.Kind != yaml.SequenceNode {
		q.find(key, field, "Ports must be a list.", "Choose explicit TCP container ports.", true)
		return
	}
	for _, item := range v.Content {
		port, ok := stackInt(item)
		if !ok {
			value := strings.TrimSuffix(stackText(item), "/tcp")
			parts := strings.Split(value, ":")
			port, _ = strconv.Atoi(parts[len(parts)-1])
			if len(parts) > 1 && port > 0 {
				q.find(item, field, "The host port was omitted.", "Use the internal Service or review publishing separately.", false)
			}
		}
		if port < 1 || port > 65535 || len(d.Ports) >= 32 {
			q.find(item, field, "This port has no supported mapping.", "Use individual TCP port numbers between 1 and 65535.", true)
			continue
		}
		if !slices.Contains(d.Ports, port) {
			d.Ports = append(d.Ports, port)
		}
		if d.ServicePort == nil {
			d.ServicePort, d.TargetPort = &port, &port
		} else if port != *d.TargetPort {
			q.find(item, field, "Additional container ports have no internal Service mapping.", "Review which port the private Service should expose.", true)
		}
	}
}

func (q *composeImport) dependencies(key, v *yaml.Node, field string, c *client.ComponentSpec) {
	add := func(item *yaml.Node) {
		if !validServiceName(item.Value) || slices.Contains(c.DependsOn, item.Value) || len(c.DependsOn) >= stackComponentLimit {
			q.find(item, field, "This service dependency is invalid or repeated.", "Choose another component in the same stack.", true)
			return
		}
		c.DependsOn = append(c.DependsOn, item.Value)
	}
	switch v.Kind {
	case yaml.SequenceNode:
		for _, item := range v.Content {
			if item.ShortTag() != "!!str" {
				q.find(item, field, "A dependency must name another service.", "Choose another component in the same stack.", true)
				continue
			}
			add(item)
		}
	case yaml.MappingNode:
		stackMap(v, func(k, settings *yaml.Node) {
			condition := stackText(stackValue(settings, "condition"))
			if settings.Kind != yaml.MappingNode || len(settings.Content) != 2 || condition != "service_started" && condition != "service_healthy" {
				q.find(k, field, "This startup condition needs review.", "Choose a readiness dependency in the stack.", true)
				return
			}
			add(k)
			if condition == "service_healthy" {
				q.find(k, field, "This dependency waits for the Kubernetes readiness gate.", "Add an HTTP readiness probe to the prerequisite to preserve an application-level check.", false)
			}
		})
	default:
		q.find(key, field, "Dependencies must be a list or a conditional mapping.", "Choose prerequisite components.", true)
	}
}

func (q *composeImport) mounts(key, v *yaml.Node, field string, d *client.ImageDeploymentDraftV1) {
	if v.Kind != yaml.SequenceNode {
		q.find(key, field, "Mounts must be a list.", "Add named storage slots.", true)
		return
	}
	for i, item := range v.Content {
		parts := strings.Split(stackText(item), ":")
		if len(parts) < 2 || len(parts) > 3 || len(parts) == 3 && parts[2] != "ro" && parts[2] != "rw" ||
			!path.IsAbs(parts[1]) || path.Clean(parts[1]) != parts[1] || parts[1] == "/" || len(parts[1]) > 256 || strings.ContainsAny(parts[1], "$\x00\r\n") {
			q.find(item, field, "This mount cannot be converted.", "Choose a storage slot and an absolute container path.", true)
			continue
		}
		slot := parts[0]
		declared := slices.ContainsFunc(q.draft.Volumes, func(v client.StackVolume) bool { return v.Slot == slot })
		if !declared {
			slot = fmt.Sprintf("%s-data-%d", d.Name, i+1)
			q.find(item, field, "The source is not a declared named volume. Host data was not imported.", "Bind the fresh slot to a claim. Migrate existing data separately.", true)
		}
		if len(d.Mounts) >= 16 || !q.volumeSlot(slot) {
			q.find(item, field, "The storage slot or mount limit was reached.", "Reduce the number of storage slots and mounts.", true)
			continue
		}
		d.Mounts = append(d.Mounts, client.ImageClaimMount{Claim: slot, MountPath: parts[1], ReadOnly: len(parts) == 3 && parts[2] == "ro"})
	}
}

func (q *composeImport) environment(key, v *yaml.Node, field string, d *client.ImageDeploymentDraftV1) {
	add := func(name string, item *yaml.Node) {
		if len(name) > 128 || len(validation.IsEnvVarName(name)) != 0 || len(d.Environment) >= 64 ||
			slices.ContainsFunc(d.Environment, func(ref client.ImageEnvironmentRef) bool { return ref.Name == name }) {
			q.find(item, field, "The variable name is invalid, duplicated or over the binding limit.", "Choose distinct names for existing Secret key references.", true)
			return
		}
		d.Environment = append(d.Environment, client.ImageEnvironmentRef{Name: name, Kind: "Secret"})
		q.find(item, field, "The source value was removed.", "Choose a key in an existing Secret.", true)
	}
	switch v.Kind {
	case yaml.MappingNode:
		stackMap(v, func(k, _ *yaml.Node) { add(k.Value, k) })
	case yaml.SequenceNode:
		for _, item := range v.Content {
			name, _, _ := strings.Cut(stackText(item), "=")
			add(name, item)
		}
	default:
		q.find(key, field, "Environment settings must be a mapping or list.", "Add existing Secret key references in the stack.", true)
	}
}
