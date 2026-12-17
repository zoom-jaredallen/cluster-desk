package main

import (
	"io"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// One packaged Helm library, covered by the parent's archive digest.
// Never resolve dependencies, load nested charts or install child objects.
type chartDependency struct {
	Name, Version, Repository string
	Extra                     map[string]any `yaml:",inline"`
}

type libraryInspection struct {
	declared, locked []chartDependency
	directory        string
	metadata         struct {
		API                 string `yaml:"apiVersion"`
		Name, Version, Type string
		Dependencies        []any
	}
}

var libraryVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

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
	if !ok || !found || dir == "" || v.directory != "" && dir != v.directory {
		return false
	}
	v.directory = dir
	switch file {
	case "Chart.yaml":
		return yaml.NewDecoder(r).Decode(&v.metadata) == nil
	case "Chart.lock":
		var lock struct{ Dependencies []any }
		return yaml.NewDecoder(r).Decode(&lock) == nil && len(lock.Dependencies) == 0
	case "values.yaml", ".helmignore", "README.md", "RELEASE_NOTES":
		return true
	default:
		return path.Dir(file) == "templates" && strings.HasPrefix(path.Base(file), "_") && strings.HasSuffix(file, ".tpl")
	}
}

func (v *libraryInspection) valid() bool {
	if len(v.declared) == 0 {
		return len(v.locked) == 0 && v.directory == ""
	}
	if len(v.declared) != 1 || len(v.locked) != 1 {
		return false
	}
	d, l, m := v.declared[0], v.locked[0], v.metadata
	if d.Name == "" || d.Name != v.directory || d.Name != l.Name || m.Name != l.Name || len(d.Extra)+len(l.Extra) != 0 ||
		d.Repository == "" || d.Repository != l.Repository || m.API != "v2" || m.Type != "library" || len(m.Dependencies) != 0 ||
		!libraryVersion.MatchString(l.Version) || l.Version != m.Version {
		return false
	}
	return d.Version == l.Version || d.Version == l.Version[:strings.LastIndex(l.Version, ".")]+".*"
}
