// Package app exposes the application operations to same-origin browsers and API clients.
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"clusterdesk.local/clusterdesk/api"
	"clusterdesk.local/clusterdesk/internal/accounts"
	"clusterdesk.local/clusterdesk/internal/auth"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/console"
	"clusterdesk.local/clusterdesk/internal/inventory"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/internal/storage"
)

type Server struct {
	federation                  federationRuntime
	configRestartLock           sync.Mutex
	RouteProbes                 []RouteProbe
	routeProbeIO                routeProbeIO
	CustomResources             []kube.CustomResourceRule
	NamespaceProfileDir         string
	ImageRegistryDir            string
	ApplicationRoutes           []ApplicationRoute
	dnsProviderTransport        http.RoundTripper
	ApplicationPolicyDir        string
	ApplicationQualificationKey string
	PreviewEquivalent           bool
	Installer                   *Installer
	Gateways                    Gateways
	identityFile                string // optional override for local probe tests
	SignerNamespace             string
	ClusterName                 string
	Cluster                     *kube.Connection
	Mode                        string
	ViewerUser                  string
	Managed                     *Managed
	Activity                    *Activity
	Desk                        *Desk
	Writes                      bool
	PublicURL                   string
	Sessions                    *auth.Sessions
	Accounts                    *accounts.Service
	Proxy                       *storage.Proxy
	Modules                     *modules.Registry
	Files                       fs.FS
}

func output(w http.ResponseWriter, status int, v any) {
	jsonFailures.send(w, status, v)
}
func fail(w http.ResponseWriter, err error) {
	code, msg := 502, "Cluster request failed"
	var k *kube.Error
	var i *inventory.APIError
	var m *modules.APIError
	var cat *catalog.APIError
	switch {
	case errors.As(err, &k):
		code, msg = k.Code, k.Message
	case errors.As(err, &cat):
		code, msg = cat.StatusCode, cat.Error()
	case errors.As(err, &m):
		code, msg = m.StatusCode, m.Message
	case errors.As(err, &i):
		code, msg = i.StatusCode, i.Message
	case errors.Is(err, context.DeadlineExceeded):
		code, msg = 504, "Cluster request timed out"
	}
	if code < 400 || code > 599 {
		code = 502
	}
	output(w, code, map[string]any{"message": msg, "code": code, "retryable": code == 429 || code >= 500, "requestId": w.Header().Get("X-Request-ID")})
}
func decode(w http.ResponseWriter, r *http.Request, out any) error {
	return decodeLimit(w, r, out, 64<<10)
}
func decodeLimit(w http.ResponseWriter, r *http.Request, out any, limit int64) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return kube.E(400, "Invalid request body")
	}
	if d.Decode(new(any)) != io.EOF {
		return kube.E(400, "Expected one JSON object")
	}
	return nil
}
func localHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "localhost" {
		return true
	}
	return net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}

// The proxy-viewer identity is checked by the outer handler before dispatch.
func (s *Server) authenticated(token string) bool {
	return s.Mode == "local" || s.Mode == "proxy-viewer" || s.Mode == "managed" || token != ""
}

func (s *Server) Handler() http.Handler {
	if s.Activity == nil {
		s.Activity = &Activity{}
	}
	reviews := newReviews()

	mux := &apiExecutor{ServeMux: http.NewServeMux(), server: s, reviews: reviews, allowedMethods: map[string][]string{}}
	s.registerRoutes(mux, reviews)
	return s.requestHandler(mux)
}

func (s *Server) registerRoutes(mux routeRegistry, reviews *reviews) {
	s.registerSessionRoutes(mux)
	register := existingRoutes(mux, false)
	vmRoute := existingRoutes(mux, false, "vms")
	diskRoute := existingRoutes(mux, false, "disks")
	vmDiskRoute := existingRoutes(mux, false, "vms", "disks")
	work := existingRoutes(mux, false, "workloads")
	operations := existingRoutes(mux, true, "workloads")

	s.registerConsoleServices(mux, register, reviews)
	s.registerDrift(existingRoutes(mux, true, "gitops"))
	s.registerDelivery(existingRoutes(mux, true, "gitops"))
	s.registerWorkloadOperations(mux, operations)
	s.registerInfrastructureRoutes(mux)
	s.registerGuestManagement(register, vmRoute)
	s.registerCatalogRoutes(register, work, reviews)

	s.registerVMRuntime(vmRoute, vmDiskRoute)
	s.registerSessions(vmRoute, work, operations)
	s.registerInventory(register, vmRoute, diskRoute, reviews)
	s.registerDiskTransfers(diskRoute, vmDiskRoute)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, kube.E(404, "Unknown API operation")) })
	if s.Desk != nil {
		mux.HandleFunc("GET /branding/{digest}", s.brandAsset)
	}
	if s.Files != nil {
		mux.Handle("/", assets(s.Files, s.Desk))
	}
}

func (s *Server) registerSessionRoutes(mux routeRegistry) {
	s.registerWatch(mux)
	mux.HandleFunc("GET /api/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		jsonFailures.writeBody(w, api.OpenAPI)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /readyz", s.readiness)
	mux.HandleFunc("GET /api/v1/session", s.session)
	if s.Sessions != nil {
		mux.HandleFunc("GET /auth/login", s.Sessions.Login)
		mux.HandleFunc("GET /auth/callback", s.Sessions.Callback)
		mux.HandleFunc("POST /auth/logout", s.Sessions.Logout)
	}
	if s.accountsEnabled() {
		s.registerAccounts(mux)
	}
}

func (s *Server) registerConsoleServices(mux routeRegistry, register registerAction, reviews *reviews) {
	s.registerDesk(register)
	register("GET /api/v1/desk/workspace-updates", false, s.workspaceUpdates)
	register("GET /api/v1/desk/workspaces", false, s.listWorkspaces)
	register("POST /api/v1/desk/workspaces", true, s.changeWorkspace)
	mux.HandleFunc("GET /workspace-assets/{package}/{asset}", s.workspaceAsset)
	register("GET /api/v1/namespaces/{ns}/permissions/{action}", false, s.permissions(reviews))
	register("GET /api/v1/activity", false, s.activityReport)
}

func (s *Server) registerWorkloadOperations(mux routeRegistry, operations registerAction) {
	s.registerFleet(operations)
	s.registerPromotions(operations)
	s.registerLogbook(operations)
	s.registerResourceHistory(operations)
	s.registerDiagnostics(operations)
	s.registerCapacity(operations)
	s.registerHorizontalScaling(operations)
	s.registerProposals(mux)
	s.registerImageRegistry(operations)
	s.registerImageDeployments(operations)
	s.registerImageUpdates(operations)
	s.registerApplicationStacks(operations)
	operations("GET /api/v1/namespaces/{ns}/workload-publishing/{name}", false, s.workloadPublishing)
	s.registerPrivateTemplates(operations)
	s.registerApplicationTrace(operations)
	s.registerConfigConsumers(operations)
	s.registerWorkloadProtection(operations)
	s.registerResourceAdvice(operations)
	s.registerEvacuations(operations)
	s.registerRouteDiagnosis(operations)
	s.registerWorkloadTimeline(operations, s.timelineConfigRestartHistory, s.timelineImageUpdateHistory)
	s.registerIncidentInbox(operations)
	s.registerAlertDelivery(operations)
	s.registerLimits(operations)
	s.registerNamespaceProfiles(operations)
	s.registerCustomResources(operations)
	s.registerRollouts(operations)
	operations("POST /api/v1/operations/node-scheduling", true, s.nodeScheduling)
}

func (s *Server) registerInfrastructureRoutes(mux routeRegistry) {
	// Service and HTTP routing remain available in a container-only profile.
	// Proxy viewers retain their original projected certificate inventory.
	networkFeature := "vms"
	if !s.Modules.Enabled(networkFeature) {
		networkFeature = "workloads"
	}
	storageFeature := "disks"
	if !s.Modules.Enabled(storageFeature) {
		storageFeature = "workloads"
	}
	storageRoute := existingRoutes(mux, true, storageFeature)
	s.registerStorage(storageRoute)
	s.registerStorageRecovery(storageRoute)
	s.registerStorageProvider(storageRoute)
	networkRoute := existingRoutes(mux, true, networkFeature)
	s.registerDNS(networkRoute)
	s.registerIngresses(networkRoute)
	s.registerCertificates(existingRoutes(mux, true, "certificates"))
	s.registerLoadBalancers(mux, networkFeature)
}

func (s *Server) registerGuestManagement(register, vmRoute registerAction) {
	s.registerAdministration(vmRoute)
	register("GET /api/v1/git/connection", false, s.gitConnection)
	register("POST /api/v1/git/connection", true, s.gitConnection)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/git-change", true, s.vmGit)
	for _, method := range []string{"GET", "POST", "DELETE"} {
		vmRoute(method+" /api/v1/namespaces/{ns}/vms/{name}/recovery/{snapshot}", method != "GET", s.snapshotReview)
	}
	vmRoute("GET /api/v1/namespaces/{ns}/pools", false, s.pools)
	vmRoute("GET /api/v1/namespaces/{ns}/pools/{name}/placement", false, s.poolPlacement)
	vmRoute("POST /api/v1/namespaces/{ns}/pools", true, s.pools)
	vmRoute("PATCH /api/v1/namespaces/{ns}/pools/{name}", true, s.pools)
	vmRoute("DELETE /api/v1/namespaces/{ns}/pools/{name}", true, s.pools)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/diagnostics", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		report, err := inventory.Diagnostics(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), r.URL.Query().Get("uid"), r.URL.Query().Get("eventRevision"))
		if err == nil {
			output(w, 200, report)
		}
		return err
	})
}

func (s *Server) registerCatalogRoutes(register, work registerAction, reviews *reviews) {
	register("GET /api/v1/extensions", false, s.extensions)
	register(extensionReviewRoute, true, s.reviewExtension(reviews))
	register("GET /api/v1/infrastructure/{package}/review", false, s.infrastructureReview)
	register("GET /api/v1/infrastructure", false, s.infrastructure)
	applications := s.Modules.ApplicationDiscovery()
	work(planRoute, false, s.applicationPlan(applications))
	(&installationEngine{server: s, resolver: applications}).register(work)
	register("GET /api/v1/marketplace/icons/{digest}", false, s.applicationIcon(applications))
	register("GET /api/v1/marketplace/applications", false, s.discoverApplications(applications, false))
	register("GET /api/v1/marketplace/applications/{publisher}/{repo}/{id}/versions/{version}", false, s.discoverApplications(applications, true))
	register("GET /api/v1/catalog/{package}/plan", false, s.catalogPlan)
	register(catalogGitRoute, true, s.catalogGit)
	register("GET "+installationPath, false, s.installation)
	register("POST "+installationPath, true, s.installation)
	register("GET /api/v1/catalog", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		result, err := catalog.Read(r.Context(), c, s.Cluster.Base)
		if err == nil {
			output(w, 200, result)
		}
		return err
	})
}

func responseHeaders(w http.ResponseWriter, r *http.Request) {
	var id [16]byte
	rand.Read(id[:])
	w.Header().Set("X-Request-ID", hex.EncodeToString(id[:]))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
	// Only the dedicated viewer may be embedded by the same-origin VM workspace.
	if r.URL.Path == "/console.html" {
		w.Header().Set("Content-Security-Policy", strings.Replace(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'", "frame-ancestors 'self'", 1))
	}
	if r.URL.Path == "/ssh-worker.js" {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'")
	}
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
		w.Header().Set("Cache-Control", "no-store")
	}
}

func (s *Server) requestHandler(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		responseHeaders(w, r)
		// Only authenticated, signed server-to-server reads can enter this branch.
		// Require canonical paths before ServeMux unescapes or cleans a path.
		if strings.HasPrefix(r.URL.Path, "/api/v1/federation/") {
			s.serveFederation(w, r, mux)
			return
		}
		probe := r.Method == http.MethodGet && (r.URL.Path == "/healthz" || r.URL.Path == "/readyz")
		if s.Mode == "managed" && !probe {
			if s.Accounts != nil {
				r = s.accountRequest(w, r)
			} else {
				r = s.managedRequest(w, r)
			}
			if r == nil {
				return
			}
			r = console.WithActor(r, s.principal(r).actor)
		}
		if s.Mode == "proxy-viewer" && !probe && !s.validViewerRequest(w, r) {
			return
		}
		if s.Mode == "local" && !localHost(r.Host) {
			fail(w, kube.E(403, "Local mode requires a loopback Host"))
			return
		}
		if !s.allowedOrigin(w, r) {
			return
		}
		// Account for admitted activity, including streams. Health and
		// rejected requests must not keep a quiet server awake.
		if idle, ok := r.Context().Value(idleKey{}).(*idleRelease); ok && !probe {
			idle.begin()
			defer idle.end(r.URL.Path == "/auth/password" || r.URL.Path == "/api/v1/modules/workloads")
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) validViewerRequest(w http.ResponseWriter, r *http.Request) bool {
	// Only the authenticating ingress may reach this listener. It replaces
	// the identity header and strips Basic credentials before forwarding.
	users := r.Header.Values("X-ClusterDesk-User")
	if s.ViewerUser == "" || len(users) != 1 || users[0] != s.ViewerUser || len(r.Header.Values("Authorization")) != 0 {
		fail(w, kube.E(401, "Authenticated proxy identity required"))
		return false
	}
	if s.Writes || s.Sessions != nil || s.PublicURL != "https://"+r.Host || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		fail(w, kube.E(403, "Read-only proxy access required"))
		return false
	}
	return true
}

func (s *Server) allowedOrigin(w http.ResponseWriter, r *http.Request) bool {
	safeNavigation := r.Method == http.MethodGet && (r.URL.Path == "/auth/callback" || (r.URL.Path == "/" && r.Header.Get("Sec-Fetch-Mode") == "navigate"))
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" && !safeNavigation {
		fail(w, kube.E(403, "Cross-site request denied"))
		return false
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		origin := r.Header.Get("Origin")
		expected := strings.TrimRight(s.PublicURL, "/")
		if expected == "" {
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			expected = scheme + "://" + r.Host
		}
		if origin != "" && origin != expected || r.Header.Get("X-ClusterDesk-Request") != "1" {
			fail(w, kube.E(403, "Origin or CSRF check failed"))
			return false
		}
	}
	return true
}

func ValidatePublic(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("public URL must be an HTTPS origin")
	}
	return nil
}

func validRouteName(pattern, name string) bool {
	if strings.Contains(pattern, "/delivery/") || strings.Contains(pattern, "/storage/") || strings.Contains(pattern, "/operations/") {
		return storageValidName(name)
	}
	return kube.Name(name)
}
