package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
)

// Managed trusts only the explicitly pinned ingress client, which authenticates
// the browser, replaces the username header and removes Basic credentials.
type Managed struct {
	peerFile   string
	roles      map[string]string
	namespaces []string
	allAdmins  bool
}
type principal struct{ actor, role string }
type principalKey struct{}

func NewManaged(peerFile, roles, namespaces string) (*Managed, error) {
	m := &Managed{peerFile: peerFile, allAdmins: os.Getenv("CLUSTERDESK_ALL_NAMESPACE_ADMINS") == "true"}
	if peerFile == "" || json.Unmarshal([]byte(roles), &m.roles) != nil || len(m.roles) == 0 ||
		json.Unmarshal([]byte(namespaces), &m.namespaces) != nil || m.namespaces == nil || (!m.allAdmins && len(m.namespaces) == 0) {
		return nil, errors.New("managed mode requires a pinned ingress client certificate, roles and namespaces")
	}
	for name, role := range m.roles {
		if !kube.Label(name) || !slices.Contains([]string{"viewer", "operator", "administrator"}, role) {
			return nil, errors.New("invalid managed username or role")
		}
	}
	for _, ns := range m.namespaces {
		if !kube.Label(ns) {
			return nil, errors.New("invalid managed namespace")
		}
	}
	return m, nil
}

// NewManagedAccounts serves managed mode with built-in accounts. Browsers
// sign in to Cluster Desk directly, so no ingress identity is trusted.
func NewManagedAccounts(namespaces string) (*Managed, error) {
	m := &Managed{allAdmins: os.Getenv("CLUSTERDESK_ALL_NAMESPACE_ADMINS") == "true"}
	if json.Unmarshal([]byte(namespaces), &m.namespaces) != nil || m.namespaces == nil || (!m.allAdmins && len(m.namespaces) == 0) {
		return nil, errors.New("built-in accounts require a write namespace list or cluster-wide administrators")
	}
	for _, ns := range m.namespaces {
		if !kube.Label(ns) {
			return nil, errors.New("invalid managed namespace")
		}
	}
	return m, nil
}

func (m *Managed) identify(r *http.Request) (principal, bool) {
	users := r.Header.Values("X-ClusterDesk-User")
	if m == nil || len(users) != 1 || len(r.Header.Values("Authorization")) != 0 || r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return principal{}, false
	}
	role, ok := m.roles[users[0]]
	if !ok {
		return principal{}, false
	}
	// The TLS handshake proves possession. Pin the exact leaf, re-reading the
	// public certificate on each request so a rotated leaf stops matching.
	raw, err := os.ReadFile(m.peerFile)
	if err != nil {
		return principal{}, false
	}
	block, _ := pem.Decode(raw)
	leaf := r.TLS.PeerCertificates[0]
	now := time.Now()
	if block == nil || block.Type != "CERTIFICATE" || !bytes.Equal(block.Bytes, leaf.Raw) || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return principal{}, false
	}
	return principal{users[0], role}, true
}

func (s *Server) principal(r *http.Request) principal {
	if p, ok := r.Context().Value(principalKey{}).(principal); ok {
		return p
	}
	switch s.Mode {
	case "local":
		return principal{actor: "local"}
	case "proxy-viewer":
		return principal{actor: s.ViewerUser, role: "viewer"}
	}
	// Only a short opaque attribution is retained for caller-token sessions.
	sum := sha256.Sum256([]byte(s.Sessions.Token(r)))
	return principal{actor: fmt.Sprintf("caller-%x", sum[:12])}
}
func (s *Server) managedRequest(w http.ResponseWriter, r *http.Request) *http.Request {
	p, ok := s.Managed.identify(r)
	if !ok || s.Sessions != nil {
		fail(w, kube.E(401, "Authenticated ingress required"))
		return nil
	}
	if strings.TrimSuffix(s.PublicURL, "/") != "https://"+r.Host {
		fail(w, kube.E(403, "Unexpected origin"))
		return nil
	}
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, p))
}
func (s *Server) writable(r *http.Request) bool {
	if !s.Writes || s.Mode == "proxy-viewer" {
		return false
	}
	if s.Mode != "managed" {
		return true
	}
	role := s.principal(r).role
	return role == "administrator" || role == "operator" && s.Managed != nil && len(s.Managed.namespaces) > 0
}

// The cluster-wide exception belongs only to the administrator role.
func (s *Server) allNamespaceAdmin(r *http.Request) bool {
	return s.Mode == "managed" && s.Managed != nil && s.Managed.allAdmins && s.principal(r).role == "administrator"
}
func (s *Server) managesNamespace(r *http.Request, ns string) bool {
	return kube.Label(ns) && (s.allNamespaceAdmin(r) || slices.Contains(s.Managed.namespaces, ns))
}

// PV and class changes are cluster-scoped. Never infer that authority
// from permission to write one or more namespaces.
func (s *Server) storageClusterAdmin(r *http.Request) bool {
	return s.writable(r) && os.Getenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN") == "true" && (s.Mode != "managed" || s.allNamespaceAdmin(r))
}
func (s *Server) nodeMaintenance(r *http.Request) bool {
	return s.writable(r) && os.Getenv("CLUSTERDESK_NODE_MAINTENANCE") == "true" && (s.Mode != "managed" || s.allNamespaceAdmin(r))
}
func (s *Server) sharedObservability(r *http.Request) bool {
	return s.Mode == "local" || s.allNamespaceAdmin(r)
}
func (s *Server) fluxReconcile(r *http.Request) bool {
	return s.writable(r) && os.Getenv("CLUSTERDESK_FLUX_RECONCILE") == "true" && (s.Mode != "managed" || s.principal(r).role == "administrator")
}
func (s *Server) permitWrite(r *http.Request, pattern string) bool {
	// Namespace setup validates the body target and creation grant in the handler.
	if strings.HasPrefix(pattern, "POST /api/v1/namespace-setups/") {
		return s.writable(r) && (s.Mode != "managed" || s.principal(r).role == "administrator")
	}
	if pattern == "POST "+installationPath {
		return s.canInstall(r)
	}
	if pattern == catalogGitRoute {
		return s.canCatalogGit(r)
	}
	if strings.HasPrefix(pattern, "POST /api/v1/namespaces/{ns}/workload-proposals/") {
		return s.gitAdmin(r)
	}
	if strings.HasPrefix(pattern, "POST /api/v1/namespaces/{ns}/autoscalers/") {
		return s.writable(r) && (s.Mode != "managed" || s.principal(r).role == "administrator" && s.managesNamespace(r, r.PathValue("ns")))
	}
	if pattern == "POST /api/v1/git/connection" || pattern == "POST /api/v1/namespaces/{ns}/vms/{name}/git-change" {
		return s.gitAdmin(r)
	}
	if pattern == "PUT /api/v1/desk/profile" {
		return s.Desk != nil && (s.Mode == "local" || s.Mode == "managed")
	}
	if pattern == "POST /api/v1/desk/tasks" {
		return s.canQueue(r)
	}
	if strings.Contains(pattern, " /api/v1/desk/") {
		return s.deskAdmin(r)
	}
	if pattern == "POST /api/v1/dns/review" {
		return s.dnsAdmin(r)
	}
	if !s.writable(r) {
		return false
	}
	if strings.HasPrefix(pattern, "POST "+templateBase+"/") {
		return s.Mode == "managed" && s.principal(r).role == "administrator"
	}
	if strings.HasPrefix(pattern, "POST /api/v1/namespaces/{ns}/image-deployments/") {
		return s.Mode != "managed" || s.principal(r).role == "administrator" && s.managesNamespace(r, r.PathValue("ns"))
	}
	if strings.HasPrefix(pattern, "POST /api/v1/dns/") || pattern == "POST "+dnsMarketPath {
		return s.dnsAdmin(r)
	}
	if strings.HasPrefix(pattern, "POST /api/v1/pki/") {
		return s.Mode != "managed" || s.allNamespaceAdmin(r)
	}
	if strings.HasPrefix(pattern, "POST /api/v1/namespaces/{ns}/pki/") {
		return s.Mode != "managed" || s.principal(r).role == "administrator" && s.managesNamespace(r, r.PathValue("ns"))
	}
	if pattern == extensionReviewRoute {
		return s.canReviewExtensions(r)
	}
	if strings.HasPrefix(pattern, "POST /api/v1/namespaces/{ns}/delivery/") {
		return s.fluxReconcile(r) && (s.Mode != "managed" || s.managesNamespace(r, r.PathValue("ns")))
	}
	if pattern == "POST "+alertBase+"/silences/review" || pattern == "POST "+alertBase+"/silences/apply" || pattern == "POST "+alertBase+"/silences/receipt" {
		return s.sharedObservability(r) && os.Getenv("CLUSTERDESK_ALERT_SILENCES") == "true"
	}
	// These optional permissions never follow from generic workload access.
	if strings.HasPrefix(pattern, "POST /api/v1/operations/evacuations/") {
		return s.nodeMaintenance(r) && os.Getenv("CLUSTERDESK_EVACUATIONS") == "true"
	}
	if pattern == "POST /api/v1/namespaces/{ns}/promotions/apply" {
		return os.Getenv("CLUSTERDESK_PROMOTIONS") == "true" && (s.Mode == "local" || s.Mode == "managed" && s.principal(r).role == "administrator" && s.managesNamespace(r, r.PathValue("ns")))
	}
	if strings.HasPrefix(pattern, "POST /api/v1/namespaces/{ns}/image-updates/") {
		return os.Getenv("CLUSTERDESK_IMAGE_UPDATES") == "true" &&
			(s.Mode != "managed" || s.principal(r).role == "administrator" && s.managesNamespace(r, r.PathValue("ns")))
	}
	if strings.HasPrefix(pattern, "POST /api/v1/namespaces/{ns}/stacks/") {
		return os.Getenv("CLUSTERDESK_APPLICATION_STACKS") == "true" &&
			(s.Mode != "managed" || s.principal(r).role == "administrator" && s.managesNamespace(r, r.PathValue("ns")))
	}
	if strings.HasPrefix(pattern, "POST /api/v1/namespaces/{ns}/protection/") {
		return os.Getenv("CLUSTERDESK_WORKLOAD_PROTECTION") == "true" &&
			(s.Mode != "managed" || s.principal(r).role == "administrator" && s.managesNamespace(r, r.PathValue("ns")))
	}
	if strings.HasPrefix(pattern, "POST /api/v1/namespaces/{ns}/operations/resource-advice/") {
		return s.sharedObservability(r) && os.Getenv("CLUSTERDESK_RESOURCE_ADVICE") == "true"
	}
	if strings.HasPrefix(pattern, "POST /api/v1/operations/") {
		return pattern == "POST /api/v1/operations/node-scheduling" && s.nodeMaintenance(r)
	}
	if strings.HasPrefix(pattern, "POST /api/v1/storage/") {
		return s.storageClusterAdmin(r)
	}
	if s.Mode != "managed" {
		return true
	}
	if strings.Contains(pattern, "/{ns}/operations/") || strings.Contains(pattern, "/{ns}/storage/") {
		return s.principal(r).role == "administrator" && s.managesNamespace(r, r.PathValue("ns"))
	}
	if pattern == "POST /api/v1/security-groups" {
		return s.principal(r).role == "administrator"
	}
	if strings.HasSuffix(pattern, "/managed-namespaces") {
		return s.principal(r).role == "administrator" && os.Getenv("CLUSTERDESK_NAMESPACE_ADMIN") == "true"
	}
	if !s.managesNamespace(r, r.PathValue("ns")) {
		return false
	}
	if s.principal(r).role == "administrator" {
		return true
	}
	if strings.HasSuffix(pattern, "/ssh-access") || strings.HasSuffix(pattern, "/ssh-keys") || strings.Contains(pattern, "/{ns}/management/") || strings.Contains(pattern, "/{ns}/workloads/") || strings.Contains(pattern, "/terminal/") || r.Method == http.MethodDelete || strings.Contains(pattern, "/{ns}/pools") || strings.Contains(pattern, "/{ns}/load-balancers") || strings.Contains(pattern, "/{ns}/certificates") || strings.Contains(pattern, "/{ns}/ingresses") {
		return false
	}
	for _, suffix := range []string{"/bridge-networks/manifest", "/bridge-networks", "/services", "/administration", "/template-yaml", "/recovery/{snapshot}", "/imports", "/disks/{name}/management"} {
		if strings.HasSuffix(pattern, suffix) {
			return false
		}
	}
	return true
}
func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	login := ""
	if s.Sessions != nil {
		login = "/auth/login"
	}
	authenticated := s.authenticated(s.Sessions.Token(r))
	v := map[string]any{"mode": s.Mode, "authenticated": authenticated, "writable": s.writable(r), "loginURL": login, "uploadConfigured": s.Proxy != nil, "dnsAdmin": s.dnsAdmin(r), "dnsReader": s.dnsReader(r), "storageClusterAdmin": s.storageClusterAdmin(r), "fluxReconcile": s.fluxReconcile(r), "nodeMaintenance": s.nodeMaintenance(r), "dedicatedArm64": storage.DedicatedARM()}
	if authenticated && s.Modules.ApplicationCatalogMounted() {
		v["applicationCatalog"] = true
	}
	if s.ClusterName != "" && authenticated {
		v["clusterName"] = s.ClusterName
	}
	if s.Mode == "managed" || s.Mode == "proxy-viewer" {
		p := s.principal(r)
		v["role"], v["username"], v["writeNamespaces"] = p.role, p.actor, []string{}
		if s.writable(r) && s.allNamespaceAdmin(r) {
			delete(v, "writeNamespaces")
			v["allNamespaceAdmin"] = true
		} else if s.writable(r) {
			v["writeNamespaces"] = s.Managed.namespaces
		}
	}
	if s.accountsEnabled() {
		s.accountSession(r, v)
	}
	if v["authenticated"] == true && s.fleetFile() != "" && s.Mode != "proxy-viewer" {
		if local, err := s.fleetLocal(); err == nil {
			v["installationId"] = local.ID
		}
	}
	if s.Desk != nil && v["authenticated"] == true {
		if a, err := s.Desk.appearance(); err == nil {
			v["appearanceRevision"] = a.Revision
		}
	}
	if s.Desk != nil && (s.Mode == "local" || s.Mode == "managed") && v["authenticated"] == true {
		v["preferences"] = true
		v["profileID"] = s.profileKey(r)
		v["persistentState"] = s.Desk.path != ""
		v["applicationAdmin"] = s.deskAdmin(r)
		if s.Desk.updates != nil && s.deskAdmin(r) {
			v["consoleUpdates"] = true
		}
		v["backgroundPower"] = s.canQueue(r)
	}
	output(w, 200, v)
}
