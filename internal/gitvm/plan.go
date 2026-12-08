// Package gitvm prepares narrow, reviewable edits to plain Flux VM manifests.
package gitvm

import (
	"errors"
	"io"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

var unsafe = errors.New("Cannot prove a single, direct VM declaration. Review the Kustomize source in Git.")
var segment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

func SafePath(p string) bool {
	if len(p) > 400 || strings.Count(p, "/") > 10 {
		return false
	}
	for _, s := range strings.Split(p, "/") {
		if !segment.MatchString(s) {
			return false
		}
	}
	return true
}

type Change struct{ Path, Content, Before, After string }
type Read func(string) (string, error)

func valid(n *yaml.Node, depth int) bool {
	if depth > 45 || n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
		return false
	}
	seen := map[string]bool{}
	for i, v := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 {
			if v.Kind != yaml.ScalarNode || v.Tag != "!!str" || seen[v.Value] {
				return false
			}
			seen[v.Value] = true
		}
		if !valid(v, depth+1) {
			return false
		}
	}
	return true
}
func parse(s string) (*yaml.Node, error) {
	if len(s) > 512<<10 || strings.Contains(s, "\r") {
		return nil, unsafe
	}
	d := yaml.NewDecoder(strings.NewReader(s))
	var n yaml.Node
	if d.Decode(&n) != nil || len(n.Content) != 1 || n.Content[0].Kind != yaml.MappingNode || !valid(&n, 0) || d.Decode(&yaml.Node{}) != io.EOF {
		return nil, unsafe
	}
	return n.Content[0], nil
}
func field(n *yaml.Node, k string) *yaml.Node {
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			if n.Content[i].Value == k {
				return n.Content[i+1]
			}
		}
	}
	return &yaml.Node{}
}
func text(n *yaml.Node, k string) string { return field(n, k).Value }
func resources(n *yaml.Node) (*yaml.Node, error) {
	for i := 0; i < len(n.Content); i += 2 {
		switch n.Content[i].Value {
		case "apiVersion", "kind", "namespace", "resources", "labels", "commonLabels":
		default:
			return nil, unsafe
		}
	}
	r := field(n, "resources")
	if r.Kind != yaml.SequenceNode || r.Style != 0 {
		return nil, unsafe
	}
	return r, nil
}

// Only edit a line whose entire syntax is understood. Keep comments, unrelated
// resources and the inactive VM file intact for recovery.
func Plan(read Read, root, file, ns, name, op string) (Change, error) {
	var zero Change
	if root != "." && !SafePath(root) || !SafePath(file) || !(strings.HasSuffix(file, ".yaml") || strings.HasSuffix(file, ".yml")) {
		return zero, unsafe
	}
	dir, remaining, namespace := root, file, ""
	var removal Change
	for {
		p := path.Join(dir, "kustomization.yaml")
		s, err := read(p)
		if err != nil {
			return zero, err
		}
		n, err := parse(s)
		if err != nil {
			return zero, err
		}
		if v := text(n, "namespace"); v != "" {
			if v != ns {
				return zero, unsafe
			}
			namespace = v
		}
		r, err := resources(n)
		if err != nil {
			return zero, err
		}
		var hit *yaml.Node
		for _, entry := range r.Content {
			if entry.Kind != yaml.ScalarNode {
				return zero, unsafe
			}
			ref := strings.TrimPrefix(entry.Value, "./")
			if !SafePath(ref) {
				return zero, unsafe
			}
			if remaining == ref || strings.HasPrefix(remaining, ref+"/") {
				if hit != nil {
					return zero, unsafe
				}
				hit = entry
			}
		}
		if hit == nil {
			return zero, unsafe
		}
		ref := strings.TrimPrefix(hit.Value, "./")
		if ref == remaining {
			if op == "delete" {
				lines := strings.Split(s, "\n")
				i := hit.Line - 1
				if len(r.Content) < 2 || strings.TrimSpace(lines[i]) != "- "+hit.Value {
					return zero, unsafe
				}
				lines = append(lines[:i], lines[i+1:]...)
				removal = Change{p, strings.Join(lines, "\n"), "- " + hit.Value, "Remove this resource entry"}
				revised, err := parse(removal.Content)
				if err != nil || len(field(revised, "resources").Content) != len(r.Content)-1 {
					return zero, unsafe
				}
			}
			break
		}
		dir = path.Join(dir, ref)
		remaining = strings.TrimPrefix(remaining, ref+"/")
	}
	p := path.Join(root, file)
	s, err := read(p)
	if err != nil {
		return zero, err
	}
	n, err := parse(s)
	if err != nil {
		return zero, err
	}
	m := field(n, "metadata")
	spec := field(n, "spec")
	if v := text(m, "namespace"); v != "" {
		if v != ns {
			return zero, unsafe
		}
		namespace = v
	}
	if namespace == "" {
		namespace = "default"
	}
	if text(n, "apiVersion") != "kubevirt.io/v1" || text(n, "kind") != "VirtualMachine" || text(m, "name") != name || namespace != ns || spec.Kind != yaml.MappingNode {
		return zero, unsafe
	}
	if op == "delete" {
		if text(spec, "runStrategy") != "Halted" || field(spec, "running").Kind != 0 {
			return zero, errors.New("Set runStrategy to Halted in Git and wait for Flux before removal.")
		}
		if field(spec, "dataVolumeTemplates").Kind != 0 {
			return zero, unsafe
		}
		return removal, nil
	}
	next := map[string]string{"stop": "Halted", "start": "Always"}[op]
	strategy := field(spec, "runStrategy")
	if next == "" || strategy.Value != "Always" && strategy.Value != "Halted" || strategy.Value == next || field(spec, "running").Kind != 0 || !segment.MatchString(strategy.Value) {
		return zero, unsafe
	}
	lines := strings.Split(s, "\n")
	i := strategy.Line - 1
	before, after := "runStrategy: "+strategy.Value, "runStrategy: "+next
	if strings.TrimSpace(lines[i]) != before {
		return zero, unsafe
	}
	lines[i] = strings.Replace(lines[i], before, after, 1)
	return Change{p, strings.Join(lines, "\n"), before, after}, nil
}
