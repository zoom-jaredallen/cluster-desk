package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"go.yaml.in/yaml/v3"
	"k8s.io/apimachinery/pkg/types"
)

// Only the guest spec is editable. Keep volumes (including inline cloud-init),
// object metadata, power policy and status out of the document and patch.
type templateVM struct {
	Metadata kube.VMMetadata
	Spec     struct {
		RunStrategy string
		Running     *bool
		Template    struct{ Spec map[string]json.RawMessage }
	}
	Status editStatus
}

func editableSpec(vm templateVM) (map[string]any, error) {
	fields := maps.Clone(vm.Spec.Template.Spec)
	if fields == nil {
		return nil, kube.E(422, "This VM has no guest template")
	}
	delete(fields, "volumes")
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	if len(data) > 256<<10 {
		return nil, kube.E(413, "Guest template exceeds the editor size limit")
	}
	// JSON strings are quoted. Decode with the same scalar rules as the editor
	// and refuse any conversion that would silently alter an existing number.
	var out map[string]any
	if err = yaml.Unmarshal(data, &out); err != nil {
		return nil, kube.E(422, "This template cannot be represented safely in YAML")
	}
	encoded, err := json.Marshal(out)
	if err != nil || !sameJSON(data, encoded) {
		return nil, kube.E(422, "This template would lose precision in YAML")
	}
	return out, nil
}

func validYAML(n *yaml.Node, depth int) bool {
	if depth > 64 || n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
		return false
	}
	if n.Kind == yaml.ScalarNode {
		switch n.ShortTag() {
		case "!!str", "!!int", "!!float", "!!bool", "!!null":
			return true
		}
		return false
	}
	for i, child := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && (child.Kind != yaml.ScalarNode || child.ShortTag() != "!!str") {
			return false
		}
		if !validYAML(child, depth+1) {
			return false
		}
	}
	return true
}
func parseTemplate(text string) (map[string]any, error) {
	bad := kube.E(400, "Use one YAML mapping with unique text keys, ordinary values and no aliases or custom tags. Quote dates and numeric-looking labels.")
	d := yaml.NewDecoder(strings.NewReader(text))
	var doc, extra yaml.Node
	if d.Decode(&doc) != nil || d.Decode(&extra) != io.EOF || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || !validYAML(&doc, 0) {
		return nil, bad
	}
	var obj map[string]any
	if doc.Decode(&obj) != nil {
		return nil, bad
	}
	if _, err := json.Marshal(obj); err != nil {
		return nil, bad
	}
	if _, ok := obj["volumes"]; ok {
		return nil, kube.E(400, "Manage volume sources in Disks")
	}
	return obj, nil
}
func fieldKeys(a, b map[string]any) []string {
	keys := make([]string, 0, len(a)+len(b))
	for k := range a {
		keys = append(keys, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}
func pointerKey(key string) string { return strings.NewReplacer("~", "~0", "/", "~1").Replace(key) }
func displayValue(v any, exists bool) string {
	if !exists {
		return "(absent)"
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}
func differences(path string, a, b map[string]any, out *[]client.TemplateDifference) {
	for _, k := range fieldKeys(a, b) {
		x, hasX := a[k]
		y, hasY := b[k]
		if hasX == hasY && reflect.DeepEqual(x, y) {
			continue
		}
		p := path + "/" + pointerKey(k)
		left, l := x.(map[string]any)
		right, r := y.(map[string]any)
		if l && r {
			differences(p, left, right, out)
			continue
		}
		*out = append(*out, client.TemplateDifference{Path: p, Before: displayValue(x, hasX), After: displayValue(y, hasY)})
	}
}

func (s *Server) templateYAML(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ctx, ns, name := r.Context(), r.PathValue("ns"), r.PathValue("name")
	uid := r.Header.Get("X-ClusterDesk-VM-UID")
	if uid == "" {
		return kube.E(400, "Select a VM with a known identity")
	}
	var vm templateVM
	if err := kube.ReadVM(ctx, c, s.Cluster.Base, ns, name, &vm); err != nil {
		return err
	}
	version := vm.Metadata.ResourceVersion
	if vm.Metadata.UID != uid || version == "" || vm.Metadata.DeletionTimestamp != "" {
		return kube.E(409, "VM changed or is being removed. Reload the template.")
	}
	current, err := editableSpec(vm)
	if err != nil {
		return err
	}
	if r.Method == http.MethodGet {
		doc, err := yaml.Marshal(current)
		if err != nil {
			return err
		}
		round, err := parseTemplate(string(doc))
		if err != nil || !reflect.DeepEqual(round, current) {
			return kube.E(422, "This template cannot round-trip through the YAML editor")
		}
		output(w, 200, client.TemplateDocument{Document: string(doc), ResourceVersion: version})
		return nil
	}
	if reason := vm.Metadata.EditRestriction(); reason != "" {
		return kube.E(409, reason)
	}
	var edit client.TemplateEdit
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10))
	d.DisallowUnknownFields()
	if d.Decode(&edit) != nil || d.Decode(new(any)) != io.EOF {
		return kube.E(400, "Invalid template request or document exceeds 512 KiB")
	}
	if version != edit.ResourceVersion {
		return kube.E(409, "VM changed. Reload and review your changes again.")
	}
	desired, err := parseTemplate(edit.Document)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current["architecture"], desired["architecture"]) {
		return kube.E(400, "Keep the guest architecture unchanged")
	}
	if _, ok := desired["domain"].(map[string]any); !ok {
		return kube.E(400, "The guest template needs a domain mapping")
	}
	if err := vm.Status.requireStopped(ctx, c, s.Cluster.Base, ns, name, vm.Spec.RunStrategy, vm.Spec.Running, vm.Metadata.DeletionTimestamp); err != nil {
		return err
	}
	patch := []map[string]any{{"op": "test", "path": "/metadata/uid", "value": uid}, {"op": "test", "path": "/metadata/resourceVersion", "value": version}}
	for _, key := range fieldKeys(current, desired) {
		old, had := current[key]
		value, has := desired[key]
		if had == has && reflect.DeepEqual(old, value) {
			continue
		}
		op := map[string]any{"path": "/spec/template/spec/" + pointerKey(key), "op": "remove"}
		if has {
			op["op"] = "add"
			op["value"] = value
		}
		patch = append(patch, op)
	}
	if len(patch) == 2 {
		return kube.E(400, "No template changes to preview")
	}
	payload, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	core, err := kube.Core(s.Cluster.Base, c)
	if err != nil {
		return err
	}
	send := func(preview bool) ([]byte, error) {
		request := core.RESTClient().Patch(types.JSONPatchType).Namespace(ns).Resource("virtualmachines").Name(name).Param("fieldValidation", "Strict").Body(payload)
		if preview {
			request.Param("dryRun", "All")
		}
		raw, err := request.DoRaw(ctx)
		if err != nil {
			// Admission errors can echo the whole object, including omitted volumes.
			var status *kube.Error
			if errors.As(err, &status) {
				if status.Code == 403 {
					return nil, kube.E(403, "Permission denied or admission policy refused this VM patch")
				}
				if status.Code == 409 {
					return nil, kube.E(409, "VM changed. Reload and review the template again.")
				}
				return nil, kube.E(status.Code, "Kubernetes rejected the template. Check field names, values and cluster policy.")
			}
			return nil, err
		}
		return raw, nil
	}
	raw, err := send(true)
	if err != nil {
		return err
	}
	var admitted templateVM
	if json.Unmarshal(raw, &admitted) != nil || admitted.Metadata.UID != uid {
		return kube.E(502, "Invalid admission preview")
	}
	for _, key := range []string{"volumes", "architecture"} {
		if !sameJSON(vm.Spec.Template.Spec[key], admitted.Spec.Template.Spec[key]) {
			return kube.E(409, "Admission changed protected volume sources or guest architecture. Review cluster policy before editing.")
		}
	}
	next, err := editableSpec(admitted)
	if err != nil {
		return err
	}
	var changes []client.TemplateDifference
	differences("", current, next, &changes)
	if len(changes) == 0 {
		return kube.E(422, "Admission produced no changes")
	}
	canonical, err := json.Marshal([]any{ns, name, patch, changes})
	if err != nil {
		return err
	}
	review := fmt.Sprintf("%x", sha256.Sum256(canonical))
	if r.Method == http.MethodPost {
		output(w, 200, client.TemplatePreview{Review: review, Changes: changes})
		return nil
	}
	if edit.Review != review {
		return kube.E(409, "The preview changed. Review the changes again before applying.")
	}
	if _, err = send(false); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func sameJSON(a, b []byte) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	var x, y any
	left, right := json.NewDecoder(bytes.NewReader(a)), json.NewDecoder(bytes.NewReader(b))
	left.UseNumber()
	right.UseNumber()
	return left.Decode(&x) == nil && right.Decode(&y) == nil && reflect.DeepEqual(x, y)
}
