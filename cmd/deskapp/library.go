package main

import (
	"io"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
	"k8s.io/apimachinery/pkg/util/version"
)

// Only local children covered by the parent's archive digest are eligible.
// Permit one template library or explicitly disabled, locked application charts.
type chartDependency struct {
	Name, Version, Repository string
	Extra                     map[string]any `yaml:",inline"`
}
type chartChild struct {
	API                 string `yaml:"apiVersion"`
	Name, Version, Type string
	Dependencies        []any
	libraryFilesOnly    bool
}
type libraryInspection struct {
	declared, locked []chartDependency
	children         map[string]*chartChild
	fixed            map[string]any
}

var libraryVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
var dependencyName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

func (v *libraryInspection) inspect(name string, r io.Reader) bool {
	if name == "Chart.lock" {
		var lock struct{ Dependencies []chartDependency }
		if yaml.NewDecoder(r).Decode(&lock) != nil {
			return false
		}
		v.locked = lock.Dependencies
		return true
	}
	if !strings.Contains("/"+name, "/charts/") {
		return true
	}
	rest, ok := strings.CutPrefix(name, "charts/")
	dir, file, found := strings.Cut(rest, "/")
	if !ok || !found || !dependencyName.MatchString(dir) || strings.Contains("/"+file, "/charts/") || strings.HasPrefix(file, "crds/") {
		return false
	}
	if v.children == nil {
		v.children = map[string]*chartChild{}
	}
	child := v.children[dir]
	if child == nil {
		child = &chartChild{libraryFilesOnly: true}
		v.children[dir] = child
	}
	switch file {
	case "Chart.yaml":
		return yaml.NewDecoder(r).Decode(child) == nil
	case "Chart.lock":
		var lock struct{ Dependencies []any }
		return yaml.NewDecoder(r).Decode(&lock) == nil && len(lock.Dependencies) == 0
	case "values.yaml", ".helmignore", "README.md", "RELEASE_NOTES":
		return true
	default:
		if path.Dir(file) != "templates" || !strings.HasPrefix(path.Base(file), "_") || !strings.HasSuffix(file, ".tpl") {
			child.libraryFilesOnly = false
		}
		return true
	}
}

func (v *libraryInspection) valid() bool {
	if len(v.declared) != len(v.locked) || len(v.locked) != len(v.children) {
		return false
	}
	seen := map[string]bool{}
	for i, d := range v.declared {
		l, m := v.locked[i], v.children[d.Name]
		if m == nil || seen[d.Name] || d.Name != l.Name || m.Name != l.Name || len(l.Extra) != 0 || d.Repository == "" || d.Repository != l.Repository || m.API != "v2" || len(m.Dependencies) != 0 || !libraryVersion.MatchString(l.Version) || l.Version != m.Version {
			return false
		}
		seen[d.Name] = true
		switch m.Type {
		case "library":
			if len(v.declared) != 1 || len(d.Extra) != 0 || !m.libraryFilesOnly || d.Version != l.Version && d.Version != l.Version[:strings.LastIndex(l.Version, ".")]+".*" {
				return false
			}
		case "", "application":
			if !d.disabled(v.fixed, l.Version) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Never infer a disabled component from upstream defaults or user answers.
// An alias, tags or a fallback condition can change Helm's enablement rules.
func (d chartDependency) disabled(fixed map[string]any, locked string) bool {
	values, _ := fixed[d.Name].(map[string]any)
	if values["enabled"] != false || d.Extra["condition"] != d.Name+".enabled" {
		return false
	}
	for key, raw := range d.Extra {
		switch key {
		case "condition":
		case "import-values":
			imports, ok := raw.([]any)
			if !ok || len(imports) != 1 {
				return false
			}
			pair, ok := imports[0].(map[string]any)
			if !ok || len(pair) != 2 || pair["child"] != "service" || pair["parent"] != d.Name+".service" {
				return false
			}
		default:
			return false
		}
	}
	if d.Version == locked {
		return true
	}
	min, ok := strings.CutPrefix(d.Version, ">=")
	if !ok || !libraryVersion.MatchString(min) {
		return false
	}
	lower, err := version.ParseSemantic(min)
	actual, e := version.ParseSemantic(locked)
	return err == nil && e == nil && actual.AtLeast(lower)
}
