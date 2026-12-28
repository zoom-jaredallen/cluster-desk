package app

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	yamlv3 "go.yaml.in/yaml/v3"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

func stackAnnotation(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

const stackTemplateKey = "clusterdesk.local/stack-template"

func stackDocuments(d stackDraft, portable bool) ([]any, error) {
	o, err := planStack(d, false)
	if err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(o.deployments)+len(o.services)+len(o.claims))
	for i, c := range d.Components {
		dep := o.deployments[c.Id]
		dep.Annotations = map[string]string{}
		if i == 0 {
			dep.Annotations[stackSlotsKey] = stackAnnotation(d.Volumes)
			if portable {
				dep.Annotations[stackTemplateKey] = "1"
			}
		}
		if len(c.DependsOn) > 0 {
			dep.Annotations[stackDependsKey] = stackAnnotation(c.DependsOn)
		}
		if mounts := c.Deployment.Mounts; len(mounts) > 0 {
			slots := make([]string, 0, len(mounts))
			for _, m := range mounts {
				slots = append(slots, m.Claim)
			}
			dep.Annotations[stackMountsKey] = stackAnnotation(slots)
		}
		if sel := c.Deployment.Selection; sel != nil {
			dep.Annotations[stackRegistryKey] = stackAnnotation(sel)
		}
		rows = append(rows, dep)
		if svc := o.services[c.Id]; svc != nil {
			rows = append(rows, svc)
		}
	}
	for _, v := range d.Volumes {
		if claim := o.claims[v.Slot]; claim != nil {
			rows = append(rows, claim)
		}
	}
	return rows, nil
}

func stackYAML(d stackDraft, portable bool) (string, error) {
	rows, err := stackDocuments(d, portable)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for i, obj := range rows {
		doc, err := yaml.Marshal(obj)
		if err != nil {
			return "", kube.E(422, "The stack settings cannot be represented in YAML.")
		}
		if i != 0 {
			out.WriteString("---\n")
		}
		out.Write(doc)
	}
	if out.Len() > stackInputLimit {
		return "", kube.E(413, "The generated stack YAML exceeds 256 KiB. Reduce the draft size.")
	}
	return out.String(), nil
}

type stackDocumentIdentity struct {
	Kind     string
	Metadata meta.ObjectMeta
}

func parseStackYAML(raw, ns string) (stackDraft, error) {
	bad := kube.E(422, "Keep the supported stack Deployment, internal Service and claim fields. Start from the stack's formatted YAML.")
	if len(raw) > stackInputLimit {
		return stackDraft{}, kube.E(413, "Stack YAML exceeds 256 KiB.")
	}
	d := stackDraft{Version: 1, Volumes: []client.StackVolume{}}
	docs := map[string][]byte{}
	deployments := []*apps.Deployment{}
	services := map[string]*core.Service{}
	decoder := yamlv3.NewDecoder(strings.NewReader(raw))
	for {
		node, err := stackDocument(decoder)
		if err == io.EOF {
			break
		}
		if err != nil {
			return stackDraft{}, err
		}
		if len(docs) >= 2*stackComponentLimit+stackVolumeLimit {
			return stackDraft{}, bad
		}
		var fields map[string]any
		if node.Decode(&fields) != nil {
			return stackDraft{}, bad
		}
		obj, err := json.Marshal(fields)
		if err != nil {
			return stackDraft{}, bad
		}
		var id stackDocumentIdentity
		if json.Unmarshal(obj, &id) != nil || !kube.Label(id.Metadata.Namespace) {
			return stackDraft{}, bad
		}
		if d.Namespace == "" {
			d.Namespace = id.Metadata.Namespace
		}
		if id.Metadata.Namespace != d.Namespace {
			return stackDraft{}, bad
		}
		key := id.Kind + "/" + id.Metadata.Name
		if !kube.Name(id.Metadata.Name) || docs[key] != nil {
			return stackDraft{}, bad
		}
		docs[key] = obj
		switch id.Kind {
		case "Deployment":
			var dep apps.Deployment
			if json.Unmarshal(obj, &dep) != nil || len(deployments) >= stackComponentLimit {
				return stackDraft{}, bad
			}
			deployments = append(deployments, &dep)
		case "Service":
			var svc core.Service
			if json.Unmarshal(obj, &svc) != nil {
				return stackDraft{}, bad
			}
			services[svc.Name] = &svc
		case "PersistentVolumeClaim":
		default:
			return stackDraft{}, bad
		}
	}
	portable := false
	for i, dep := range deployments {
		if i == 0 {
			d.Name = dep.Labels[stackNameKey]
			portable = dep.Annotations[stackTemplateKey] == "1"
			if !readStackAnnotation(dep.Annotations[stackSlotsKey], &d.Volumes) {
				return stackDraft{}, bad
			}
		}
		c, ok := stackFromDeployment(dep, services[dep.Name])
		if !ok {
			return stackDraft{}, bad
		}
		d.Components = append(d.Components, c)
	}
	if d.Namespace != ns && !portable {
		return stackDraft{}, kube.E(409, "The YAML belongs to another namespace. Download a redacted template to use it elsewhere.")
	}
	d, err := normalizeStack(d, d.Namespace)
	if err != nil {
		return stackDraft{}, err
	}
	if portable && sgDigest(d) != sgDigest(stackTemplate(d, d.Namespace)) {
		return stackDraft{}, kube.E(422, "A portable template must have empty destination bindings.")
	}
	rows, err := stackDocuments(d, portable)
	if err != nil {
		return stackDraft{}, err
	}
	if len(docs) != len(rows) {
		return stackDraft{}, bad
	}
	for _, obj := range rows {
		b, err := json.Marshal(obj)
		var id stackDocumentIdentity
		if err != nil || json.Unmarshal(b, &id) != nil || !sameJSON(b, docs[id.Kind+"/"+id.Metadata.Name]) {
			// A typed decode can ignore unknown fields and zero values. Require
			// the whole document to round-trip so unsupported edits are visible.
			return stackDraft{}, bad
		}
	}
	if portable {
		d = stackTemplate(d, ns)
	}
	return d, nil
}

func readStackAnnotation(value string, out any) bool {
	if value == "" {
		return true
	}
	decoder := json.NewDecoder(bytes.NewBufferString(value))
	decoder.DisallowUnknownFields()
	return decoder.Decode(out) == nil && decoder.Decode(new(any)) == io.EOF
}

func stackFromDeployment(dep *apps.Deployment, svc *core.Service) (client.ComponentSpec, bool) {
	c := client.ComponentSpec{Id: dep.Labels[stackComponentKey], Name: dep.Name, Kind: "Deployment", Container: "main"}
	p := dep.Spec.Template.Spec
	if len(p.Containers) != 1 || dep.Spec.Replicas == nil {
		return c, false
	}
	main := p.Containers[0]
	d := &client.ImageDeploymentDraftV1{Name: dep.Name, Namespace: dep.Namespace, Image: main.Image, Replicas: int(*dep.Spec.Replicas),
		Architecture: p.NodeSelector[core.LabelArchStable], CPURequest: main.Resources.Requests.Cpu().String(),
		MemoryRequest: main.Resources.Requests.Memory().String(), Command: main.Command, Args: main.Args,
		Environment: []client.ImageEnvironmentRef{}, Mounts: []client.ImageClaimMount{}, Ports: []int{}}
	c.Image, c.Deployment = d.Image, d
	if _, ok := main.Resources.Limits[core.ResourceCPU]; ok {
		d.CPULimit = main.Resources.Limits.Cpu().String()
	}
	if _, ok := main.Resources.Limits[core.ResourceMemory]; ok {
		d.MemoryLimit = main.Resources.Limits.Memory().String()
	}
	if len(p.ImagePullSecrets) == 1 {
		d.PullSecret = p.ImagePullSecrets[0].Name
	}
	if p.Affinity != nil {
		d.WorkersOnly = new(true)
	}
	for _, t := range p.Tolerations {
		d.Tolerations = append(d.Tolerations, client.CapacityToleration{Key: t.Key, Operator: string(t.Operator), Value: t.Value, Effect: string(t.Effect)})
	}
	for _, port := range main.Ports {
		d.Ports = append(d.Ports, int(port.ContainerPort))
	}
	d.Readiness, d.Liveness = stackProbe(main.ReadinessProbe), stackProbe(main.LivenessProbe)
	for _, env := range main.Env {
		ref := client.ImageEnvironmentRef{Name: env.Name}
		if env.ValueFrom == nil {
			return c, false
		}
		switch {
		case env.ValueFrom.SecretKeyRef != nil:
			v := env.ValueFrom.SecretKeyRef
			ref.Kind, ref.Source, ref.Key = "Secret", v.Name, v.Key
		case env.ValueFrom.ConfigMapKeyRef != nil:
			v := env.ValueFrom.ConfigMapKeyRef
			ref.Kind, ref.Source, ref.Key = "ConfigMap", v.Name, v.Key
		default:
			return c, false
		}
		d.Environment = append(d.Environment, ref)
	}
	var slots []string
	if !readStackAnnotation(dep.Annotations[stackMountsKey], &slots) || len(slots) != len(main.VolumeMounts) ||
		!readStackAnnotation(dep.Annotations[stackDependsKey], &c.DependsOn) || !readStackAnnotation(dep.Annotations[stackRegistryKey], &d.Selection) {
		return c, false
	}
	for i, mount := range main.VolumeMounts {
		d.Mounts = append(d.Mounts, client.ImageClaimMount{Claim: slots[i], MountPath: mount.MountPath, ReadOnly: mount.ReadOnly})
	}
	if svc != nil && len(svc.Spec.Ports) == 1 {
		port, target := int(svc.Spec.Ports[0].Port), svc.Spec.Ports[0].TargetPort.IntValue()
		d.ServicePort, d.TargetPort = &port, &target
	}
	return c, true
}

func stackProbe(p *core.Probe) *client.ImageHTTPProbe {
	if p == nil || p.HTTPGet == nil {
		return nil
	}
	return &client.ImageHTTPProbe{Path: p.HTTPGet.Path, Port: p.HTTPGet.Port.IntValue(), InitialDelaySeconds: int(p.InitialDelaySeconds), PeriodSeconds: int(p.PeriodSeconds)}
}
