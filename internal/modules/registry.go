// Package modules loads administrator-selected read-only resource views.
// Manifest columns are limited to the explicitly projected fields in reader.go.
package modules

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type resource struct {
	Group    string            `json:"group"`
	Version  string            `json:"version"`
	Resource string            `json:"resource"`
	Kind     string            `json:"kind"`
	Columns  map[string]string `json:"columns"`
}
type manifest struct {
	APIVersion string     `json:"apiVersion"`
	Name       string     `json:"name"`
	Resources  []resource `json:"resources"`
}
type module struct {
	resources []resource
	custom    bool
}
type Registry struct{ modules map[string]module }
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string { return e.Message }

var (
	label      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$`)
	dnsLabel   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	plural     = regexp.MustCompile(`^[a-z][a-z0-9]{0,62}$`)
	kindName   = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,62}$`)
	columnName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 ]{0,30}$`)
)

func builtins() map[string]module {
	replicas := map[string]string{"Desired": "spec.replicas", "Ready": "status.readyReplicas"}
	gitops := map[string]string{"Ready": "condition.Ready", "Interval": "spec.interval"}
	return map[string]module{
		"workloads":    {resources: []resource{{"apps", "v1", "deployments", "Deployment", replicas}, {"apps", "v1", "statefulsets", "StatefulSet", replicas}, {"", "v1", "pods", "Pod", map[string]string{"Phase": "status.phase", "Ready": "condition.Ready"}}}},
		"certificates": {resources: []resource{{"cert-manager.io", "v1", "certificates", "Certificate", map[string]string{"Issuer": "spec.issuerRef.name", "Ready": "condition.Ready", "Expires": "status.notAfter", "Renewal": "status.renewalTime"}}}},
		"gitops":       {resources: []resource{{"kustomize.toolkit.fluxcd.io", "v1", "kustomizations", "Kustomization", map[string]string{"Ready": "condition.Ready", "Revision": "status.lastAppliedRevision"}}, {"helm.toolkit.fluxcd.io", "v2", "helmreleases", "HelmRelease", gitops}}},
	}
}

// New builds a registry from built-ins plus JSON manifests in dir; an empty
// directory argument enables just built-ins. The resulting registry is immutable.
func New(dir string) (*Registry, error) {
	r := &Registry{modules: builtins()}
	if dir == "" {
		return r, nil
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		if len(r.modules) >= 35 {
			return nil, errors.New("at most 32 external modules are supported")
		}
		p := filepath.Join(dir, entry.Name())
		m, e := loadManifest(p)
		if e != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), e)
		}
		if _, exists := r.modules[m.Name]; exists {
			return nil, fmt.Errorf("duplicate module name %q", m.Name)
		}
		r.modules[m.Name] = module{m.Resources, true}
	}
	return r, nil
}
func loadManifest(path string) (manifest, error) {
	var m manifest
	f, e := os.Open(path)
	if e != nil {
		return m, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return m, e
	}
	if !st.Mode().IsRegular() || st.Size() > 64<<10 {
		return m, errors.New("manifest must be a regular JSON file under 64 KiB")
	}
	dec := json.NewDecoder(io.LimitReader(f, 64<<10))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&m); e != nil {
		return m, e
	}
	if e = dec.Decode(new(any)); e != io.EOF {
		return m, errors.New("trailing JSON in manifest")
	}
	if m.APIVersion != "clusterdesk.local/v1" || !label.MatchString(m.Name) || len(m.Resources) < 1 || len(m.Resources) > 4 {
		return m, errors.New("invalid module version, name or resource count")
	}
	seen := map[string]bool{}
	for _, res := range m.Resources {
		group := strings.Split(res.Group, ".")
		if len(group) < 2 || len(res.Group) > 253 || res.Group == "k8s.io" || strings.HasSuffix(res.Group, ".k8s.io") || res.Group == "kubernetes.io" || strings.HasSuffix(res.Group, ".kubernetes.io") {
			return m, errors.New("custom resources require a non-reserved DNS group")
		}
		for _, part := range group {
			if len(part) > 63 || !dnsLabel.MatchString(part) {
				return m, errors.New("invalid group name")
			}
		}
		if !plural.MatchString(res.Version) || !plural.MatchString(res.Resource) || !kindName.MatchString(res.Kind) || res.Resource == "secrets" || strings.EqualFold(res.Kind, "Secret") {
			return m, errors.New("invalid or reserved resource")
		}
		key := res.Group + "/" + res.Version + "/" + res.Resource
		if seen[key] {
			return m, errors.New("duplicate resource")
		}
		seen[key] = true
		if len(res.Columns) == 0 || len(res.Columns) > 8 {
			return m, errors.New("expected one to eight columns")
		}
		for title, path := range res.Columns {
			if !columnName.MatchString(title) || fields[path] == nil {
				return m, fmt.Errorf("unsupported column %q or field %q", title, path)
			}
		}
	}
	return m, nil
}
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.modules))
	for n := range r.modules {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
