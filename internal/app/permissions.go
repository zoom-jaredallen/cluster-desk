package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
)

// Only review operations exposed by the application. Route and method go
// through the same application policy used by the actual write handler.
// Resource state, dependency reads and admission are checked on their own paths.
type permissionAction struct{ module, method, route, group, resource, verb string }

var actions = map[string]permissionAction{
	"start":           {"vms", "POST", "/vms/{name}/start", "subresources.kubevirt.io", "virtualmachines/start", "update"},
	"stop":            {"vms", "POST", "/vms/{name}/stop", "subresources.kubevirt.io", "virtualmachines/stop", "update"},
	"restart":         {"vms", "POST", "/vms/{name}/restart", "subresources.kubevirt.io", "virtualmachines/restart", "update"},
	"pause":           {"vms", "POST", "/vms/{name}/pause", "subresources.kubevirt.io", "virtualmachineinstances/pause", "update"},
	"resume":          {"vms", "POST", "/vms/{name}/resume", "subresources.kubevirt.io", "virtualmachineinstances/unpause", "update"},
	"serial":          {"vms", "POST", "/vms/{name}/consoles/serial/tickets", "subresources.kubevirt.io", "virtualmachineinstances/console", "get"},
	"vnc":             {"vms", "POST", "/vms/{name}/consoles/vnc/tickets", "subresources.kubevirt.io", "virtualmachineinstances/vnc", "get"},
	"edit":            {"vms", "PATCH", "/vms/{name}/settings", "kubevirt.io", "virtualmachines", "patch"},
	"adminEdit":       {"vms", "PATCH", "/vms/{name}/administration", "kubevirt.io", "virtualmachines", "patch"},
	"vmDelete":        {"vms", "DELETE", "/vms/{name}/administration", "kubevirt.io", "virtualmachines", "delete"},
	"expand":          {"disks", "PATCH", "/disks/{name}/management", "", "persistentvolumeclaims", "patch"},
	"diskDelete":      {"disks", "DELETE", "/disks/{name}/management", "cdi.kubevirt.io", "datavolumes", "delete"},
	"copy":            {"disks", "POST", "/disks/{name}/copies", "cdi.kubevirt.io", "datavolumes", "create"},
	"import":          {"disks", "POST", "/imports", "cdi.kubevirt.io", "datavolumes", "create"},
	"snapshot":        {"vms", "POST", "/vms/{name}/recovery", "snapshot.kubevirt.io", "virtualmachinesnapshots", "create"},
	"clone":           {"vms", "POST", "/vms/{name}/recovery", "clone.kubevirt.io", "virtualmachineclones", "create"},
	"restore":         {"vms", "POST", "/vms/{name}/recovery/{snapshot}", "snapshot.kubevirt.io", "virtualmachinerestores", "create"},
	"snapshotDelete":  {"vms", "DELETE", "/vms/{name}/recovery/{snapshot}", "snapshot.kubevirt.io", "virtualmachinesnapshots", "delete"},
	"poolCreate":      {"vms", "POST", "/pools", "pool.kubevirt.io", "virtualmachinepools", "create"},
	"poolChange":      {"vms", "PATCH", "/pools/{name}", "pool.kubevirt.io", "virtualmachinepools", "patch"},
	"poolDelete":      {"vms", "DELETE", "/pools/{name}", "pool.kubevirt.io", "virtualmachinepools", "delete"},
	"publish":         {"vms", "POST", "/vms/{name}/services", "", "services", "create"},
	"withdraw":        {"vms", "DELETE", "/vms/{name}/services", "", "services", "delete"},
	"bridgeCreate":    {"vms", "POST", "/bridge-networks", "k8s.cni.cncf.io", "network-attachment-definitions", "create"},
	"bridgeDelete":    {"vms", "DELETE", "/bridge-networks", "k8s.cni.cncf.io", "network-attachment-definitions", "delete"},
	"cancelMigration": {"vms", "DELETE", "/vms/{name}/migration", "kubevirt.io", "virtualmachineinstancemigrations", "delete"},
}

func (s *Server) permissionScope(r *http.Request, a permissionAction) string {
	check := r.Clone(r.Context())
	check.Method = a.method
	if !s.permitWrite(check, a.method+" /api/v1/namespaces/{ns}"+a.route) {
		if !s.writable(r) {
			return "This session is read-only."
		}
		if s.Mode == "managed" && !slices.Contains(s.Managed.namespaces, r.PathValue("ns")) {
			return "This namespace is outside your write scope."
		}
		return "Your application role does not allow this action."
	}
	return ""
}

type reviewKey struct {
	identity   [32]byte
	principal  principal
	attributes auth.ResourceAttributes
}

func (s *Server) reviewKey(r *http.Request, a auth.ResourceAttributes) reviewKey {
	return reviewKey{sha256.Sum256([]byte(s.Sessions.Token(r))), s.principal(r), a}
}

type decision struct {
	allowed bool
	expires time.Time
}
type reviews struct {
	mu         sync.Mutex
	entries    map[reviewKey]decision
	generation uint64
	slots      chan struct{}
	discovery  chan struct{}
}

func newReviews() *reviews {
	return &reviews{entries: make(map[reviewKey]decision), slots: make(chan struct{}, 4), discovery: make(chan struct{}, 4)}
}
func (c *reviews) clear() { c.mu.Lock(); defer c.mu.Unlock(); clear(c.entries); c.generation++ }
func (c *reviews) get(k reviewKey, now time.Time) (bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[k]
	return v.allowed, ok && now.Before(v.expires)
}
func (c *reviews) put(k reviewKey, allowed bool, now time.Time, generation uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation != generation {
		return
	}
	if len(c.entries) >= 1024 {
		for key, v := range c.entries {
			if !now.Before(v.expires) {
				delete(c.entries, key)
			}
		}
	}
	if len(c.entries) >= 1024 {
		clear(c.entries)
	}
	c.entries[k] = decision{allowed, now.Add(45 * time.Second)}
}
func (s *Server) permissions(cache *reviews) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		w.Header().Set("Cache-Control", "private, no-store")
		action, ns, name := r.PathValue("action"), r.PathValue("ns"), r.URL.Query().Get("name")
		a, ok := actions[action]
		if !ok || (a.verb != "create" && !kube.Name(name)) {
			return kube.E(400, "Choose a supported action and supply the target name for named operations")
		}
		if a.verb == "create" {
			name = ""
		}
		respond := func(state, reason string) error {
			output(w, 200, client.PermissionDecision{Allowed: state == "allowed", State: state, Reason: reason})
			return nil
		}
		if reason := s.permissionScope(r, a); reason != "" {
			return respond("scope", reason)
		}
		if !s.Modules.Enabled(a.module) {
			return respond("module", "The "+a.module+" module is disabled.")
		}
		clients := kube.NewClients(s.Cluster.Base, c)
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		for _, attr := range reviewAttributes(action, a, ns, name) {
			key := s.reviewKey(r, attr)
			allowed, err := cache.check(ctx, key, r.URL.Query().Get("refresh") == "1", clients)
			if err != nil {
				return respond("unknown", "Kubernetes could not verify this permission.")
			}
			if !allowed {
				resource := attr.Resource
				if attr.Group != "" {
					resource += "." + attr.Group
				}
				if attr.Subresource != "" {
					resource += "/" + attr.Subresource
				}
				scope := "in " + ns
				if attr.Namespace == "" {
					scope = "across namespaces"
				}
				return respond("denied", fmt.Sprintf("Kubernetes denies %s on %s %s.", attr.Verb, resource, scope))
			}
		}
		return respond("allowed", "")
	}
}

func reviewAttributes(action string, a permissionAction, ns, name string) []auth.ResourceAttributes {
	resource, sub, _ := strings.Cut(a.resource, "/")
	version := "v1"
	switch a.group {
	case "snapshot.kubevirt.io", "pool.kubevirt.io", "clone.kubevirt.io", "cdi.kubevirt.io":
		version = "v1beta1"
	}
	attrs := []auth.ResourceAttributes{{Namespace: ns, Group: a.group, Version: version, Resource: resource, Subresource: sub, Verb: a.verb, Name: name}}
	if action == "bridgeDelete" {
		for _, list := range bridgeLists {
			parts := strings.Split(list.path, "/")
			group := ""
			if parts[1] == "apis" {
				group = parts[2]
			}
			attrs = append(attrs, auth.ResourceAttributes{Group: group, Version: parts[len(parts)-2], Resource: parts[len(parts)-1], Verb: "list"})
		}
	}
	return attrs
}

func (cache *reviews) check(ctx context.Context, k reviewKey, refresh bool, clients *kube.Clients) (bool, error) {
	if refresh {
		cache.mu.Lock()
		delete(cache.entries, k)
		cache.generation++
		cache.mu.Unlock()
	} else if allowed, ok := cache.get(k, time.Now()); ok {
		return allowed, nil
	}
	select {
	case cache.slots <- struct{}{}:
		defer func() { <-cache.slots }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	if !refresh {
		if allowed, ok := cache.get(k, time.Now()); ok {
			return allowed, nil
		}
	}
	cache.mu.Lock()
	generation := cache.generation
	cache.mu.Unlock()
	allowed, err := clients.Review(ctx, k.attributes)
	if err == nil {
		cache.put(k, allowed, time.Now(), generation)
	}
	return allowed, err
}
