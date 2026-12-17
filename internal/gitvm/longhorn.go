package gitvm

import (
	"bytes"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

var unsafeStorage = errors.New("Cannot verify a single direct Longhorn declaration. Check the manifest and its Kustomize path.")

// Longhorn edits only server-selected fields of a single directly referenced
// manifest. No Git file content is included in the public review.
func Longhorn(read Read, root, file, version, kind, ns, name string, patch map[string]any) (Change, error) {
	var zero Change
	if root != "." && !SafePath(root) || !SafePath(file) || !slices.Contains([]string{".yaml", ".yml"}, path.Ext(file)) || !SafePath(path.Join(root, file)) {
		return zero, unsafeStorage
	}
	dir, remaining := root, file
	for {
		raw, e := read(path.Join(dir, "kustomization.yaml"))
		if e != nil {
			return zero, e
		}
		n, e := parse(raw)
		if e != nil {
			return zero, unsafeStorage
		}
		for i := 0; i < len(n.Content); i += 2 {
			if !slices.Contains([]string{"apiVersion", "kind", "resources", "namespace"}, n.Content[i].Value) {
				return zero, unsafeStorage
			}
		}
		refs, e := resources(n)
		if e != nil || text(n, "namespace") != "" && text(n, "namespace") != ns {
			return zero, unsafeStorage
		}
		next := ""
		for _, v := range refs.Content {
			ref := strings.TrimPrefix(v.Value, "./")
			if v.Kind != yaml.ScalarNode || !SafePath(ref) {
				return zero, unsafeStorage
			}
			if remaining == ref || strings.HasPrefix(remaining, ref+"/") {
				if next != "" {
					return zero, unsafeStorage
				}
				next = ref
			}
		}
		if next == "" {
			return zero, unsafeStorage
		}
		if next == remaining {
			break
		}
		dir = path.Join(dir, next)
		remaining = strings.TrimPrefix(remaining, next+"/")
	}
	p := path.Join(root, file)
	raw, e := read(p)
	if e != nil {
		return zero, e
	}
	n, e := parse(raw)
	if e != nil {
		return zero, unsafeStorage
	}
	m := field(n, "metadata")
	if text(n, "apiVersion") != version || text(n, "kind") != kind || text(m, "name") != name || text(m, "namespace") != ns || field(n, "status").Kind != 0 || field(n, "sops").Kind != 0 || field(m, "ownerReferences").Kind != 0 {
		return zero, unsafeStorage
	}
	for _, group := range []string{"labels", "annotations"} {
		labels := field(m, group)
		for i := 0; i < len(labels.Content); i += 2 {
			k := labels.Content[i].Value
			if k == "clusterdesk.local/protected" || strings.Contains(k, "argocd") || strings.Contains(k, "helm.sh/") || strings.Contains(k, "fluxcd.io/") {
				return zero, unsafeStorage
			}
		}
	}
	if kind == "HelmRelease" {
		spec := field(n, "spec")
		if text(field(field(spec, "chart"), "spec"), "chart") != "longhorn" || field(spec, "valuesFrom").Kind != 0 || field(spec, "postRenderers").Kind != 0 {
			return zero, unsafeStorage
		}
	}
	if !mergeStorage(n, patch) {
		return zero, unsafeStorage
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if enc.Encode(n) != nil || enc.Close() != nil {
		return zero, unsafeStorage
	}
	if _, e = parse(buf.String()); e != nil {
		return zero, unsafeStorage
	}
	return Change{Path: p, Content: buf.String()}, nil
}
func mergeStorage(n *yaml.Node, patch map[string]any) bool {
	if n.Kind != yaml.MappingNode {
		return false
	}
	for _, k := range slices.Sorted(maps.Keys(patch)) {
		value := patch[k]
		dst := field(n, k)
		if value == nil {
			if dst.Kind == 0 {
				return false
			}
			for i := 0; i < len(n.Content); i += 2 {
				if n.Content[i].Value == k {
					n.Content = slices.Delete(n.Content, i, i+2)
					break
				}
			}
			continue
		}
		if dst.Kind == 0 {
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, dst)
		}
		if nested, ok := value.(map[string]any); ok {
			if dst.Kind == 0 {
				dst.Kind = yaml.MappingNode
				dst.Tag = "!!map"
			}
			if !mergeStorage(dst, nested) {
				return false
			}
			continue
		}
		if fields, ok := value.(map[string]string); ok {
			nested := map[string]any{}
			for key, v := range fields {
				nested[key] = v
			}
			if dst.Kind == 0 {
				dst.Kind = yaml.MappingNode
				dst.Tag = "!!map"
			}
			if !mergeStorage(dst, nested) {
				return false
			}
			continue
		}
		var v yaml.Node
		if v.Encode(value) != nil || dst.Kind != 0 && dst.Kind != v.Kind {
			return false
		}
		v.HeadComment = dst.HeadComment
		v.LineComment = dst.LineComment
		v.FootComment = dst.FootComment
		*dst = v
	}
	return true
}
