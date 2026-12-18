package main

import (
	"io"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
	"k8s.io/apimachinery/pkg/util/version"
	strict "sigs.k8s.io/json"
)

// Only local children covered by the parent's archive digest are eligible.
// Permit one template library alongside explicitly disabled, locked application charts.
type chartDependency struct {
	Name, Version, Repository string
	Extra                     map[string]any `yaml:",inline"`
}
type chartChild struct {
	API                 string `yaml:"apiVersion"`
	Name, Version, Type string
	Dependencies        []chartDependency
	helper              *libraryInspection
	libraryFilesOnly    bool
}
type libraryInspection struct {
	declared, locked []chartDependency
	children         map[string]*chartChild
	fixed            map[string]any
	nested           bool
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
		return path.Base(name) != "values.schema.json" || localChartSchema(r)
	}
	rest, ok := strings.CutPrefix(name, "charts/")
	dir, file, found := strings.Cut(rest, "/")
	if !ok || !found || !dependencyName.MatchString(dir) || strings.HasPrefix(file, "crds/") {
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
	if strings.Contains("/"+file, "/charts/") {
		if v.nested || !strings.HasPrefix(file, "charts/common/") {
			return false
		}
		if child.helper == nil {
			child.helper = &libraryInspection{nested: true}
		}
		return child.helper.inspect(file, r)
	}
	if path.Base(file) == "values.schema.json" {
		child.libraryFilesOnly = false
		return localChartSchema(r)
	}
	switch file {
	case "Chart.yaml":
		return yaml.NewDecoder(r).Decode(child) == nil
	case "Chart.lock":
		var lock struct{ Dependencies []chartDependency }
		if yaml.NewDecoder(r).Decode(&lock) != nil {
			return false
		}
		if len(lock.Dependencies) == 0 {
			return true
		}
		if v.nested {
			return false
		}
		if child.helper == nil {
			child.helper = &libraryInspection{nested: true}
		}
		child.helper.locked = lock.Dependencies
		return true
	case "values.yaml", ".helmignore", "README.md", "RELEASE_NOTES":
		return true
	default:
		if !strings.HasPrefix(file, "templates/") || !strings.HasPrefix(path.Base(file), "_") || !strings.HasSuffix(file, ".tpl") {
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
	hasLibrary := false
	for i, d := range v.declared {
		l, m := v.locked[i], v.children[d.Name]
		if m == nil || seen[d.Name] || d.Name != l.Name || m.Name != l.Name || len(l.Extra) != 0 || d.Repository == "" || d.Repository != l.Repository || m.API != "v2" || !libraryVersion.MatchString(l.Version) || l.Version != m.Version {
			return false
		}
		seen[d.Name] = true
		switch m.Type {
		case "library":
			if len(m.Dependencies) != 0 || m.helper != nil || hasLibrary || len(d.Extra) != 0 || !m.libraryFilesOnly || d.Version != l.Version && d.Version != l.Version[:strings.LastIndex(l.Version, ".")]+".*" && d.Version != l.Version[:strings.Index(l.Version, ".")]+".x.x" {
				return false
			}
			hasLibrary = true
		case "", "application":
			if v.nested || !d.disabled(v.fixed, l.Version) || !m.validDisabledHelper() {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// A disabled application may vendor one locked Bitnami common library.
// Keep the exception local to this child and reject deeper chart trees,
// additional workloads, imports, aliases and custom tag combinations.
func (m *chartChild) validDisabledHelper() bool {
	if m.helper == nil {
		return len(m.Dependencies) == 0
	}
	if len(m.Dependencies) != 1 {
		return false
	}
	d := m.Dependencies[0]
	tags, _ := d.Extra["tags"].([]any)
	if d.Name != "common" || d.Repository != "oci://registry-1.docker.io/bitnamicharts" || d.Version != "2.x.x" || len(d.Extra) != 1 || len(tags) != 1 || tags[0] != "bitnami-common" {
		return false
	}
	d.Extra = nil
	m.helper.declared = []chartDependency{d}
	return m.helper.valid()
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
	if d.Version == locked || libraryVersion.MatchString(locked) && d.Version == locked[:strings.LastIndex(locked, ".")]+".*" {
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

// Helm can fetch an external JSON Schema reference even during template.
// Only permit document-local fragments before invoking the offline renderer.
func localChartSchema(r io.Reader) bool {
	raw, err := io.ReadAll(io.LimitReader(r, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		return false
	}
	var schema map[string]any
	problems, err := strict.UnmarshalStrict(raw, &schema)
	if err != nil || len(problems) != 0 || schema == nil {
		return false
	}
	var local func(any) bool
	local = func(value any) bool {
		switch v := value.(type) {
		case map[string]any:
			for key, child := range v {
				switch key {
				case "$ref", "$dynamicRef", "$recursiveRef":
					ref, ok := child.(string)
					if !ok || !strings.HasPrefix(ref, "#") {
						return false
					}
				}
				if !local(child) {
					return false
				}
			}
		case []any:
			for _, child := range v {
				if !local(child) {
					return false
				}
			}
		}
		return true
	}
	return local(schema)
}
