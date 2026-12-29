// Package app exposes the application operations to same-origin browsers and API clients.
package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/accounts"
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
	"sync/atomic"
	"time"

	"clusterdesk.local/clusterdesk/api"
	"clusterdesk.local/clusterdesk/internal/auth"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/console"
	"clusterdesk.local/clusterdesk/internal/inventory"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/internal/storage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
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
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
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
	mux := http.NewServeMux()
	s.registerWatch(mux)
	mux.HandleFunc("GET /api/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(api.OpenAPI)
	})
	slot := make(chan struct{}, 1)
	consoles := console.New(s.Cluster)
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
	type action = func(http.ResponseWriter, *http.Request, *http.Client) error
	allowedMethods := map[string][]string{}
	var generation atomic.Uint64
	var namespaceChecks activeReads[applicationScope]
	registerFor := func(required ...string) func(string, bool, action) {
		return func(pattern string, write bool, a action) {
			method, path, _ := strings.Cut(pattern, " ")
			allowedMethods[path] = append(allowedMethods[path], method)
			mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
				// ServeMux also matches HEAD to GET. A shared handler may select
				// its write branch for any non-GET request, so require the exact
				// method whose access policy was registered.
				if r.Method != method {
					w.Header().Set("Allow", strings.Join(allowedMethods[path], ", "))
					fail(w, kube.E(http.StatusMethodNotAllowed, "Unsupported API method"))
					return
				}
				if strings.HasPrefix(path, "/api/v1/federation/") && s.fleetAudience(r) == "" {
					fail(w, kube.E(403, "Peer authentication required."))
					return
				}
				token := s.Sessions.Token(r)
				if !s.authenticated(token) {
					fail(w, kube.E(401, "Authenticate with a Kubernetes bearer token or sign in"))
					return
				}
				for _, feature := range required {
					if !s.Modules.Enabled(feature) {
						fail(w, kube.E(404, "Feature disabled"))
						return
					}
				}
				if write {
					if s.Desk != nil && s.Desk.updates != nil && !strings.HasPrefix(path, "/api/v1/desk/updates") {
						guard := &s.Desk.updates.writes
						if !guard.TryRLock() {
							fail(w, kube.E(409, "Cluster Desk is restarting. Try again after the upgrade."))
							return
						}
						defer guard.RUnlock()
					}
					defer generation.Add(1)
					recorder := &activityWriter{ResponseWriter: w}
					defer s.audit(recorder, r, pattern)
					w = recorder
				}
				if write && !s.permitWrite(r, pattern) {
					fail(w, kube.E(403, "This operation is not permitted for the current role or namespace"))
					return
				}
				for _, key := range []string{"ns", "name"} {
					if val := r.PathValue(key); val != "" && ((key == "ns" && !kube.Label(val)) || (key == "name" && !validRouteName(pattern, val))) {
						fail(w, kube.E(400, "Invalid resource path"))
						return
					}
				}
				ctx := r.Context()
				switch pattern {
				case "GET /api/v1/launcher", "GET /api/v1/management/app-installs", "GET " + installationBase:
					key := s.readKey(r, token, "")
					key.generation = generation.Load()
					ctx = context.WithValue(ctx, namespaceCheckKey{}, namespaceCheck{&namespaceChecks, key})
				case "GET /api/v1/inventory", "GET /api/v1/modules/{module}":
					// Bind the key to the exact credential used for the client, even
					// if the session expires while this request is in progress.
					key := s.readKey(r, token, r.URL.Query().Get("section"))
					key.generation = generation.Load()
					ctx = context.WithValue(ctx, inventoryScopeKey{}, key)
				}
				// Longhorn bounds review separately from a confirmed transfer.
				if pattern != lhChangeRoute && !strings.HasSuffix(pattern, "/content") && !strings.HasSuffix(pattern, "/stream") && !strings.HasSuffix(pattern, "/logs") {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
					defer cancel()
				}
				if err := a(w, r.WithContext(ctx), s.Cluster.Client(token)); err != nil {
					var denied *kube.Error
					if errors.As(err, &denied) && denied.Code == http.StatusForbidden {
						reviews.clear()
					}
					if errors.Is(err, context.Canceled) {
						return
					}
					fail(w, err)
				}
			})
		}
	}
	register := registerFor()
	s.registerDesk(register)
	register("GET /api/v1/desk/workspace-updates", false, s.workspaceUpdates)
	register("GET /api/v1/desk/workspaces", false, s.listWorkspaces)
	register("POST /api/v1/desk/workspaces", true, s.changeWorkspace)
	mux.HandleFunc("GET /workspace-assets/{package}/{asset}", s.workspaceAsset)
	register("GET /api/v1/namespaces/{ns}/permissions/{action}", false, s.permissions(reviews))
	register("GET /api/v1/activity", false, s.activityReport)
	vmRoute := registerFor("vms")
	// Service and HTTP routing remain available in a container-only profile.
	// Proxy viewers retain their original projected certificate inventory.
	networkFeature := "vms"
	if !s.Modules.Enabled(networkFeature) {
		networkFeature = "workloads"
	}
	consoleRoutes := func(feature string) func(string, bool, action) {
		route := registerFor(feature)
		return func(pattern string, write bool, handle action) {
			route(pattern, write, func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
				if s.Mode == "proxy-viewer" {
					return kube.E(403, "This workspace is unavailable in the proxy viewer.")
				}
				return handle(w, r, h)
			})
		}
	}
	storageFeature := "disks"
	if !s.Modules.Enabled(storageFeature) {
		storageFeature = "workloads"
	}
	s.registerDrift(consoleRoutes("gitops"))
	s.registerDelivery(consoleRoutes("gitops"))
	operations := consoleRoutes("workloads")
	s.registerFleet(operations)
	s.registerPromotions(operations)
	s.registerLogbook(operations)
	s.registerResourceHistory(operations)
	s.registerDiagnostics(operations)
	s.registerCapacity(operations)
	s.registerHorizontalScaling(operations)
	proposals := registerFor("workloads", "gitops")
	const proposalRoot = "/api/v1/namespaces/{ns}/workload-proposals/"
	proposals("POST "+proposalRoot+"review", true, s.reviewWorkloadProposal)
	proposals("POST "+proposalRoot+"apply", true, s.applyWorkloadProposal)
	proposals("GET "+proposalRoot+"{requestId}", false, s.getWorkloadProposal)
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
	storageRoute := consoleRoutes(storageFeature)
	s.registerStorage(storageRoute)
	s.registerStorageRecovery(storageRoute)
	s.registerStorageProvider(storageRoute)
	networkRoute := consoleRoutes(networkFeature)
	s.registerDNS(networkRoute)
	s.registerIngresses(networkRoute)
	s.registerCertificates(consoleRoutes("certificates"))
	networkRoute("GET /api/v1/namespaces/{ns}/load-balancer-targets", false, s.lbTargets)
	networkRoute("POST /api/v1/namespaces/{ns}/load-balancers", true, s.lbChange)
	networkRoute("PATCH /api/v1/namespaces/{ns}/load-balancers/{name}", true, s.lbChange)
	networkRoute("DELETE /api/v1/namespaces/{ns}/load-balancers/{name}", true, s.lbChange)
	networkRoute("GET /api/v1/load-balancers", false, s.loadBalancers)
	networkRoute("GET /api/v1/namespaces/{ns}/load-balancers/{name}", false, s.loadBalancers)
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
	diskRoute := registerFor("disks")
	vmDiskRoute := registerFor("vms", "disks")
	register("GET /api/v1/extensions", false, s.extensions)
	register(extensionReviewRoute, true, s.reviewExtension(reviews))
	register("GET /api/v1/infrastructure/{package}/review", false, s.infrastructureReview)
	register("GET /api/v1/infrastructure", false, s.infrastructure)
	applications := s.Modules.ApplicationDiscovery()
	registerFor("workloads")(planRoute, false, s.applicationPlan(applications))
	(&installationEngine{server: s, resolver: applications}).register(registerFor("workloads"))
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
	vmDiskRoute("GET /api/v1/namespaces/{ns}/instance-types", false, s.instanceTypes)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/runtime", false, s.vmRuntime)
	vmRoute("DELETE /api/v1/namespaces/{ns}/vms/{name}/migration", true, s.cancelMigration)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/migrate", true, s.vmRuntime)
	vmDiskRoute("POST /api/v1/namespaces/{ns}/vms/{name}/hotplug", true, s.vmRuntime)
	vmRoute("GET /api/v1/security-groups", false, s.securityGroups)
	vmRoute("POST /api/v1/security-groups", true, s.securityGroups)
	vmRoute("GET /api/v1/ssh-keys", false, s.sshLibrary)
	vmRoute("POST /api/v1/namespaces/{ns}/ssh-keys", true, s.sshLibrary)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/ssh-access", false, s.sshAccess)
	vmRoute("PATCH /api/v1/namespaces/{ns}/vms/{name}/ssh-access", true, s.sshAccess)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/guest", false, s.vmGuest)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/template-yaml", false, s.templateYAML)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/template-yaml", true, s.templateYAML)
	vmRoute("PATCH /api/v1/namespaces/{ns}/vms/{name}/template-yaml", true, s.templateYAML)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/recovery", false, s.vmRecovery)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/recovery/{snapshot}/disks", false, s.recoveryDisks)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/recovery", true, s.vmRecovery)
	vmRoute("POST /api/v1/namespaces/{ns}/bridge-networks/manifest", true, s.bridgeManifest)
	vmRoute("GET /api/v1/firmware-storage", false, s.firmwareStorage)
	vmRoute("GET /api/v1/bridge-networks", false, s.bridgeNetworks)
	for _, method := range []string{"GET", "POST", "DELETE"} {
		vmRoute(method+" /api/v1/namespaces/{ns}/bridge-networks", method != "GET", s.bridgeNetworks)
	}
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/services", false, s.vmServices)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/services", true, s.vmServices)
	vmRoute("DELETE /api/v1/namespaces/{ns}/vms/{name}/services", true, s.vmServices)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/networks", false, s.vmNetworks)
	vmRoute("PATCH /api/v1/namespaces/{ns}/vms/{name}/networks", true, s.vmNetworks)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/settings", false, s.vmSettings)
	vmRoute("PATCH /api/v1/namespaces/{ns}/vms/{name}/settings", true, s.vmSettings)
	for _, op := range []string{"start", "stop"} {
		vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/"+op, true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
			core, err := kube.Core(s.Cluster.Base, c)
			if err != nil {
				return err
			}
			vms := core.VirtualMachines(r.PathValue("ns"))
			name := r.PathValue("name")
			expected := r.Header.Get("X-ClusterDesk-VM-UID")
			current, err := vms.Get(r.Context(), name, metav1.GetOptions{})
			if err != nil {
				return kube.SDKError(err)
			}
			if expected != "" && string(current.UID) != expected {
				return kube.E(409, "VM was replaced. Reopen it before changing power.")
			}
			if fluxOwner(current.Labels) != "" {
				return kube.E(409, "Flux manages this VM. Review its run strategy in Git.")
			}
			revision := r.Header.Get("X-ClusterDesk-VM-Version")
			if op == "stop" && (current.Status.PrintableStatus == "Provisioning" || current.Status.PrintableStatus == "ErrorUnschedulable" || revision != "") {
				a := &adminReview{}
				q := &a.q
				q.base, q.ns, q.name, q.uid, q.http, q.core = s.Cluster.Base, r.PathValue("ns"), name, expected, c, core
				if err := a.read(r.Context()); err != nil {
					return err
				}
				if !provisioningStop(a, revision, r.Header.Get("X-ClusterDesk-Instance-UID"), r.Header.Get("X-ClusterDesk-Instance-Version")) {
					return kube.E(409, "Review the current pending instance before stopping it.")
				}
			}
			if op == "start" {
				err = vms.Start(r.Context(), name, &virt.StartOptions{})
			} else {
				err = vms.Stop(r.Context(), name, &virt.StopOptions{})
			}
			if err != nil {
				return kube.SDKError(err)
			}
			w.WriteHeader(202)
			return nil
		})
	}
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/consoles/{consoleMode}/tickets", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		ticket, err := consoles.Issue(r, s.Sessions.Token(r), r.PathValue("ns"), r.PathValue("name"), r.PathValue("consoleMode"))
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		output(w, 201, ticket)
		return nil
	})
	stream := func(service *console.Service, pod bool) func(http.ResponseWriter, *http.Request, *http.Client) error {
		return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
			expected := strings.TrimRight(s.PublicURL, "/")
			if expected == "" {
				scheme := "http"
				if r.TLS != nil {
					scheme = "https"
				}
				expected = scheme + "://" + r.Host
			}
			if r.Header.Get("Origin") != expected {
				return kube.E(403, "Console origin denied")
			}
			if s.Mode == "cluster" && r.Header.Get("Authorization") == "" {
				token := s.Sessions.Token(r)
				ctx, cancel := context.WithCancel(r.Context())
				defer cancel()
				originalRequest := r
				go func() {
					tick := time.NewTicker(time.Second)
					defer tick.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-tick.C:
							if s.Sessions.Token(originalRequest) != token {
								cancel()
								return
							}
						}
					}
				}()
				r = r.WithContext(ctx)
			}
			mode := r.PathValue("consoleMode")
			if pod {
				mode = "pod/" + r.URL.Query().Get("container")
			}
			service.Serve(w, r, s.Sessions.Token(r), r.PathValue("ns"), r.PathValue("name"), mode, r.URL.Query().Get("ticket"))
			return nil
		}
	}
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/consoles/{consoleMode}/stream", true, stream(consoles, false))
	work := registerFor("workloads")
	operations("GET /api/v1/launcher", false, s.launcher)
	for _, path := range []string{"/api/v1/namespaces/{ns}/management/{kind}", "/api/v1/managed-namespaces"} {
		work("GET "+path, false, s.platform)
		work("POST "+path, true, s.platform)
	}
	terminals := console.New(s.Cluster)
	work("POST /api/v1/namespaces/{ns}/pods/{name}/terminal/tickets", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in client.PodTerminalRequest
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if s.Mode == "local" {
			return kube.E(403, "The local kubectl proxy blocks Pod exec. Use an in-cluster installation.")
		}
		key, err := terminals.IssuePod(r, s.Sessions.Token(r), r.PathValue("ns"), r.PathValue("name"), in.UID, in.Container)
		if err != nil {
			return err
		}
		output(w, 201, client.PodTerminalTicket{Ticket: key})
		return nil
	})
	work("GET /api/v1/namespaces/{ns}/pods/{name}/terminal/stream", true, stream(terminals, true))
	work("GET /api/v1/workload-placement/nodes/{name}", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		result, err := storage.ReviewWorkloadNode(r.Context(), c, s.Cluster.Base, r.PathValue("name"))
		if err == nil {
			output(w, 200, result)
		}
		return err
	})
	const workloads = "/api/v1/namespaces/{ns}/workloads/{kind}"
	work("GET "+workloads, false, s.workloads)
	work("POST "+workloads, true, s.workloads)
	work("GET "+workloads+"/{name}", false, s.workloads)
	work("POST "+workloads+"/{name}/actions", true, s.workloads)
	work("GET /api/v1/namespaces/{ns}/pods/{name}/logs", false, s.podLogs(make(chan struct{}, 8)))
	register("GET /api/v1/capabilities", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		output(w, 200, map[string]any{"modules": s.Modules.Names(), "features": s.Modules.Features(), "writable": s.writable(r), "uploadConfigured": s.Proxy != nil})
		return nil
	})
	vmRoute("GET /api/v1/namespaces/{ns}/vms", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		result, err := inventory.VMPage(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.URL.Query())
		if err == nil {
			s.Gateways.apply(result.Items)
			output(w, 200, result)
		}
		return err
	})
	diskRoute("GET /api/v1/namespaces/{ns}/disks", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		result, err := inventory.DiskPage(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.URL.Query())
		if err == nil {
			output(w, 200, result)
		}
		return err
	})
	scrapes := make(chan struct{}, 2)
	register("GET /api/v1/metrics", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		select {
		case scrapes <- struct{}{}:
			defer func() { <-scrapes }()
		default:
			return kube.E(429, "Another inventory scrape is running")
		}
		data, err := inventory.ReadMetrics(r.Context(), c, s.Cluster.Base, r.URL.Query().Get("namespace"), s.Modules.Enabled)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, err = io.WriteString(w, inventory.Metrics(data))
		return err
	})
	reads := newInventoryReads()
	var moduleReads activeReads[modules.Result]
	workloadSlots := make(chan struct{}, 2)
	register("GET /api/v1/inventory", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		key := r.Context().Value(inventoryScopeKey{}).(readScope)
		snapshot, err := reads.load(r.Context(), key, func(ctx context.Context) (inventory.Snapshot, error) {
			data, err := inventory.ReadSection(ctx, c, s.Cluster.Base, key.namespace, s.Modules.Enabled, key.section)
			if err == nil {
				s.Gateways.apply(data.VMs)
			}
			return data, err
		})
		if err == nil {
			output(w, 200, snapshot)
		}
		return err
	})
	register("GET /api/v1/modules/{module}/capabilities", false, s.moduleCapabilities(reviews))
	register("GET /api/v1/modules/{module}", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		module := r.PathValue("module")
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			return kube.E(400, "Invalid module query")
		}
		kind := query.Get("kind")
		if kind != "" && module != "workloads" {
			return kube.E(400, "Kind filter requires workloads")
		}
		key := r.Context().Value(inventoryScopeKey{}).(readScope)
		key.section = r.URL.RequestURI()
		restricted := module == "workloads" && key.namespace == "" && s.Mode == "managed" && !s.allNamespaceAdmin(r)
		page, cursor := query.Get("page"), query.Get("cursor")
		if query.Has("name") {
			if module != "certificates" || len(query["name"]) != 1 || len(query["namespace"]) != 1 ||
				query.Has("kind") || query.Has("page") || query.Has("cursor") || !kube.Label(key.namespace) || !kube.Name(query.Get("name")) {
				return kube.E(400, "Select one certificate by namespace and name")
			}
			if s.Mode == "managed" && (s.Managed == nil || !s.managesNamespace(r, key.namespace)) {
				return kube.E(403, "This namespace is outside the managed scope")
			}
		}
		if !restricted && (page != "" && page != "viewer" || cursor != "" && page == "") {
			return kube.E(400, "Invalid viewer page request")
		}
		result, err := moduleReads.load(r.Context(), key, func(ctx context.Context) (modules.Result, error) {
			if query.Has("name") {
				return s.Modules.ReadCertificate(ctx, c, s.Cluster.Base, key.namespace, query.Get("name"))
			}
			if restricted {
				return s.readManagedWorkloads(ctx, c, kind, workloadSlots)
			}
			if page == "viewer" {
				return s.Modules.ReadPage(ctx, c, s.Cluster.Base, key.namespace, module, cursor)
			}
			return s.Modules.ReadKind(ctx, c, s.Cluster.Base, key.namespace, module, kind)
		})
		if err == nil {
			output(w, 200, result)
		}
		return err
	})
	diskRoute("GET /api/v1/placement/nodes/{name}", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		result, err := storage.ReviewNode(r.Context(), c, s.Cluster.Base, r.PathValue("name"))
		if err == nil {
			output(w, 200, result)
		}
		return err
	})
	diskRoute("POST /api/v1/namespaces/{ns}/uploads/{name}/bind", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in storage.BindRequest
		if err := decode(w, r, &in); err != nil {
			return err
		}
		result, err := storage.BindUpload(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), in)
		if err == nil {
			output(w, http.StatusAccepted, result)
		}
		return err
	})
	vmDiskRoute("GET /api/v1/namespaces/{ns}/disks/{name}/boot-placement", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		p, err := storage.DiskPlacement(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"))
		if err != nil {
			return err
		}
		output(w, 200, p)
		return nil
	})
	vmDiskRoute("POST /api/v1/namespaces/{ns}/vms", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in storage.VMCreate
		if err := decode(w, r, &in); err != nil {
			return err
		}
		ns := r.PathValue("ns")
		uid, err := storage.CreateVMWithUID(r.Context(), c, s.Cluster.Base, ns, in)
		if err != nil {
			return err
		}
		created(w, in.Name)
		output(w, 201, map[string]string{"name": in.Name, "namespace": ns, "uid": uid})
		return nil
	})
	diskRoute("POST /api/v1/namespaces/{ns}/uploads", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in storage.Create
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if s.Proxy == nil {
			return kube.E(503, "CDI upload proxy is not configured")
		}
		ns := r.PathValue("ns")
		uid, err := storage.Start(r.Context(), c, s.Cluster.Base, ns, in)
		if err != nil {
			return err
		}
		created(w, in.Name)
		output(w, 201, map[string]string{"name": in.Name, "namespace": ns, "uid": uid})
		return nil
	})
	diskRoute("GET /api/v1/namespaces/{ns}/uploads/{name}", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		s, err := storage.State(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"))
		if err == nil {
			output(w, 200, s)
		}
		return err
	})
	diskRoute("DELETE /api/v1/namespaces/{ns}/uploads/{name}", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			return kube.E(409, "Wait for the active transfer to finish")
		}
		if err := storage.Discard(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), r.Header.Get("X-ClusterDesk-Disk-UID")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
		return nil
	})
	diskRoute("POST /api/v1/namespaces/{ns}/uploads/{name}/content", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			return kube.E(429, "Another transfer is active")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Hour)
		defer cancel()
		proxy := s.Proxy
		if s.SignerNamespace != "" {
			var err error
			proxy, err = proxy.WithSigner(ctx, c, s.Cluster.Base, s.SignerNamespace)
			if err != nil {
				return err
			}
			defer proxy.Client.CloseIdleConnections()
		}
		if err := proxy.Stream(ctx, c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), r.Header.Get("X-ClusterDesk-Disk-UID"), r.Body, r.ContentLength); err != nil {
			return err
		}
		output(w, 202, map[string]string{"status": "Accepted"})
		return nil
	})
	diskRoute("GET /api/v1/storage-classes", false, s.storageClasses)
	diskRoute("POST /api/v1/namespaces/{ns}/imports", true, s.importDisk)
	diskRoute("GET /api/v1/namespaces/{ns}/disks/{name}/management", false, s.manageDisk)
	diskRoute("PATCH /api/v1/namespaces/{ns}/disks/{name}/management", true, s.manageDisk)
	diskRoute("DELETE /api/v1/namespaces/{ns}/disks/{name}/management", true, s.manageDisk)
	diskRoute("POST /api/v1/namespaces/{ns}/disks/{name}/copies", true, s.manageDisk)
	diskRoute("POST /api/v1/namespaces/{ns}/disks", true, s.createBlank)
	vmDiskRoute("POST /api/v1/namespaces/{ns}/vms/{name}/detachments", true, s.detachDisk)
	vmDiskRoute("POST /api/v1/namespaces/{ns}/vms/{name}/attachments", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in storage.Attachment
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if err := storage.Attach(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), in); err != nil {
			return err
		}
		w.WriteHeader(204)
		return nil
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, kube.E(404, "Unknown API operation")) })
	if s.Desk != nil {
		mux.HandleFunc("GET /branding/{digest}", s.brandAsset)
	}
	if s.Files != nil {
		mux.Handle("/", assets(s.Files, s.Desk))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		if s.Mode == "proxy-viewer" && !probe {
			// Only the authenticating ingress may reach this listener. It replaces
			// the identity header and strips Basic credentials before forwarding.
			users := r.Header.Values("X-ClusterDesk-User")
			if s.ViewerUser == "" || len(users) != 1 || users[0] != s.ViewerUser || len(r.Header.Values("Authorization")) != 0 {
				fail(w, kube.E(401, "Authenticated proxy identity required"))
				return
			}
			if s.Writes || s.Sessions != nil || s.PublicURL != "https://"+r.Host || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
				fail(w, kube.E(403, "Read-only proxy access required"))
				return
			}
		}
		if s.Mode == "local" && !localHost(r.Host) {
			fail(w, kube.E(403, "Local mode requires a loopback Host"))
			return
		}
		safeNavigation := r.Method == http.MethodGet && (r.URL.Path == "/auth/callback" || (r.URL.Path == "/" && r.Header.Get("Sec-Fetch-Mode") == "navigate"))
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" && !safeNavigation {
			fail(w, kube.E(403, "Cross-site request denied"))
			return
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
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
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
