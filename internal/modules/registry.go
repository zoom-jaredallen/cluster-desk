// Package modules loads administrator-selected read-only resource views.
// Manifest columns are limited to the explicitly projected fields in reader.go.
package modules

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/projection"
	"clusterdesk.local/clusterdesk/sdk/marketplace"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type resource = projection.Resource
type module struct {
	resources []resource
	viewer    *viewerPackage
}
type Registry struct {
	applications                *catalog.Discovery
	trust                       *marketplace.Store
	policyDigest, registryError string
	packages                    []client.MarketPackage
	modules                     map[string]module
	disabled                    map[string]bool
	key                         ed25519.PublicKey
}
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string { return e.Message }

var label = projection.Label

const maxPackages = 32

func (r *Registry) reservedName(name string) bool {
	m, ok := r.modules[name]
	return ok && m.viewer == nil || projection.Reserved(name)
}

func builtins() map[string]module {
	replicas := map[string]string{"Desired": "spec.replicas", "Ready": "status.readyReplicas", "Owner": "metadata.controller", "Rollout": "status.rollout"}
	gitops := map[string]string{"Ready": "condition.Ready", "Interval": "spec.interval"}
	return map[string]module{
		"workloads":    {resources: []resource{{Group: "apps", Version: "v1", Resource: "deployments", Kind: "Deployment", Columns: replicas}, {Group: "apps", Version: "v1", Resource: "statefulsets", Kind: "StatefulSet", Columns: replicas}, {Group: "apps", Version: "v1", Resource: "daemonsets", Kind: "DaemonSet", Columns: nil}, {Group: "batch", Version: "v1", Resource: "jobs", Kind: "Job", Columns: nil}, {Group: "batch", Version: "v1", Resource: "cronjobs", Kind: "CronJob", Columns: nil}, {Group: "", Version: "v1", Resource: "pods", Kind: "Pod", Columns: map[string]string{"Phase": "status.phase", "Ready": "condition.Ready", "Owner": "metadata.controller", "Containers": "spec.containerNames"}}}},
		"certificates": {resources: []resource{{Group: "cert-manager.io", Version: "v1", Resource: "certificates", Kind: "Certificate", Columns: map[string]string{"Issuer": "spec.issuerRef.name", "Ready": "condition.Ready", "Expires": "status.notAfter", "Renewal": "status.renewalTime"}}}},
		"gitops":       {resources: []resource{{Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations", Kind: "Kustomization", Columns: map[string]string{"Ready": "condition.Ready", "Revision": "status.lastAppliedRevision"}}, {Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases", Kind: "HelmRelease", Columns: gitops}}},
	}
}

// New builds a registry from built-ins plus JSON manifests in dir; an empty
// directory argument enables just built-ins. The resulting registry is immutable.
func New(dir string) (*Registry, error) {
	return loadDirectory(dir, nil)
}

// NewVerified accepts only manifests signed by the administrator-selected key.
// With no directory, it enables just built-ins and retains the trust anchor.
func NewVerified(dir, keyFile string) (*Registry, error) {
	if keyFile == "" {
		return nil, errors.New("signed modules require an Ed25519 public key")
	}
	key, err := readPublicKey(keyFile)
	if err != nil {
		return nil, err
	}
	return loadDirectory(dir, key)
}
func loadDirectory(dir string, key ed25519.PublicKey) (*Registry, error) {
	r := &Registry{modules: builtins(), key: key}
	return r.load(dir)
}
func (r *Registry) load(dir string) (*Registry, error) {
	if dir == "" {
		return r, nil
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	builtInCount := len(r.modules)
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		if len(r.modules)-builtInCount >= maxPackages {
			return nil, errors.New("at most 32 external modules are supported")
		}
		p := filepath.Join(dir, entry.Name())
		m, e := r.loadManifest(p)
		if e != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), e)
		}
		if _, exists := r.modules[m.Name]; exists || r.reservedName(m.Name) {
			return nil, fmt.Errorf("duplicate module name %q", m.Name)
		}
		r.modules[m.Name] = module{resources: m.Resources, viewer: m}
	}
	return r, nil
}
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.modules))
	for n := range r.modules {
		if r.Enabled(n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// Disable applies an administrator-selected feature profile before serving requests.
func (r *Registry) Disable(csv string) error {
	disabled := make(map[string]bool)
	for _, raw := range strings.Split(csv, ",") {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if _, ok := r.modules[name]; !ok && name != "vms" && name != "disks" {
			return fmt.Errorf("unknown feature %q", name)
		}
		disabled[name] = true
	}
	r.disabled = disabled
	return nil
}
func (r *Registry) Enabled(name string) bool { return r == nil || !r.disabled[name] }
func (r *Registry) Features() []string {
	names := r.Names()
	for _, name := range []string{"disks", "vms"} {
		if r.Enabled(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// InventoryResource describes an administrator-enabled collection. Callers
// cannot supply arbitrary groups, resources or verbs through discovery.
type InventoryResource struct {
	Group, Version, Resource, Kind string
}

func (r *Registry) InventoryResources(name string) []InventoryResource {
	if r == nil || !r.Enabled(name) {
		return nil
	}
	switch name {
	case "vms":
		return []InventoryResource{{"kubevirt.io", "v1", "virtualmachines", "VirtualMachine"}, {"kubevirt.io", "v1", "virtualmachineinstances", "VirtualMachineInstance"}}
	case "disks":
		return []InventoryResource{{"", "v1", "persistentvolumeclaims", "PersistentVolumeClaim"}, {"cdi.kubevirt.io", "v1beta1", "datavolumes", "DataVolume"}}
	}
	var out []InventoryResource
	for _, res := range r.modules[name].resources {
		out = append(out, InventoryResource{res.Group, res.Version, res.Resource, res.Kind})
	}
	return out
}
