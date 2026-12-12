package app

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const installationPath = "/api/v1/catalog/cert-manager/installation"

// The wire request contains only observed identities and pinned release
// inputs, never an executable, credential, chart URL or publisher payload.
type installTarget struct {
	Action         string `json:"action,omitempty"`
	Marker         string `json:"marker,omitempty"`
	MarkerRevision string `json:"markerRevision,omitempty"`
	HelmRevision   string `json:"helmRevision,omitempty"`
	SourceVersion  string `json:"sourceVersion,omitempty"`
	Operation      string `json:"operation"`
	Cluster        string `json:"cluster"`
	Namespace      string `json:"namespace"`
	Revision       string `json:"revision"`
	Version        string `json:"version"`
	Digest         string `json:"digest"`
	Values         string `json:"values"`
	Deadline       int64  `json:"deadline"`
}

type installGrant struct {
	actor  principal
	target installTarget
	plan   [32]byte
}

// A completed result belongs to one marker snapshot. Never attach a
// previous operation's success to a new owner or modified release.
type installObservation struct {
	marker, resourceVersion, namespace, revision, version, operation, state string
}

func observation(p catalog.Plan) installObservation {
	return installObservation{p.StandaloneMarkerUID, p.MarkerRevision, p.NamespaceUID, p.Revision, p.StandaloneVersion, p.Operation, p.State}
}

// One active install per process. The independent worker serializes actual
// Helm operations, including across restarts. The marker is authoritative.
type Installer struct {
	ctx      context.Context
	socket   string
	mu       sync.Mutex
	grants   map[string]installGrant
	owner    principal
	observed installObservation
	last     client.PackageInstallation
	workers  sync.WaitGroup
	pending  *ActivityEntry
	wake     chan struct{}
}

func NewInstaller(ctx context.Context, socket string) *Installer {
	return &Installer{ctx: ctx, socket: socket, grants: make(map[string]installGrant), wake: make(chan struct{}, 1)}
}
func (i *Installer) Wait() { i.workers.Wait() }

func (s *Server) canInstall(r *http.Request) bool {
	return s.Installer != nil && s.Modules != nil && s.Modules.Enabled("certificates") &&
		s.writable(r) && (s.Mode == "local" || s.allNamespaceAdmin(r)) && s.Sessions.Token(r) == ""
}

func (s *Server) target(ctx context.Context, c *http.Client, p catalog.Plan) (installTarget, error) {
	t := installTarget{Version: p.Version, Digest: p.Digest, Values: p.ValuesHash}
	for _, name := range []string{"kube-system", "cert-manager"} {
		var ns struct {
			Metadata struct{ Name, UID, ResourceVersion, DeletionTimestamp string }
		}
		err := kube.JSON(ctx, c, "GET", s.Cluster.Base+"/api/v1/namespaces/"+name, "", nil, &ns)
		var status *kube.Error
		if name == "cert-manager" && errors.As(err, &status) && status.Code == 404 {
			continue
		}
		if err != nil {
			return t, err
		}
		m := ns.Metadata
		if m.Name != name || m.UID == "" || m.DeletionTimestamp != "" || name == "cert-manager" && m.ResourceVersion == "" {
			return t, kube.E(409, "Cannot verify installation namespace identity.")
		}
		if name == "kube-system" {
			t.Cluster = m.UID
		} else {
			t.Namespace, t.Revision = m.UID, m.ResourceVersion
		}
	}
	return t, nil
}

func planDigest(p catalog.Plan) [32]byte {
	data, _ := json.Marshal(p)
	return sha256.Sum256(data)
}

func installerSocket(path string) bool {
	socket, err := os.Lstat(path)
	return err == nil && socket.Mode()&os.ModeSocket != 0 && socket.Mode().Perm()&0077 == 0
}

func maintenanceEligible(p catalog.Plan) bool {
	revision, err := strconv.ParseUint(p.Revision, 10, 32)
	return err == nil && revision > 0 && strconv.FormatUint(revision, 10) == p.Revision &&
		p.State == "installed" && p.StandaloneMarkerUID != "" && p.MarkerRevision != "" && p.NamespaceUID != "" &&
		((p.Change == "rollback" && p.StandaloneVersion == "v1.21.3") || (p.Change == "upgrade" && p.StandaloneVersion == "v1.21.2"))
}

// No client supplied revision or version reaches the worker. Removal and version
// changes share the same dependency, Flux exclusion and ownership gates.
func reviewAllowed(p catalog.Plan, action string) bool {
	if action == "" {
		return p.State == "standalone-review" && p.StandaloneMarkerUID == ""
	}
	return maintenanceEligible(p) && (action == p.Change || action == "remove")
}

func (t *installTarget) bind(p catalog.Plan, action string) bool {
	if action == "" {
		return true
	}
	t.Action, t.Marker, t.MarkerRevision, t.HelmRevision, t.SourceVersion = action, p.StandaloneMarkerUID, p.MarkerRevision, p.Revision, p.StandaloneVersion
	return t.Namespace != "" && t.Namespace == p.NamespaceUID
}

func (s *Server) installReview(r *http.Request, c *http.Client, p catalog.Plan) *client.PackageInstallation {
	i := s.Installer
	actor := s.principal(r)
	action := r.URL.Query().Get("action")
	s.reconcileInstallation(r.Context(), c, p)
	i.mu.Lock()
	last, owner, known := i.last, i.owner, i.observed
	i.mu.Unlock()
	if last.State == "running" {
		if owner == actor {
			return &last
		}
		return &client.PackageInstallation{State: "unavailable", Message: "Another administrator is changing cert-manager."}
	}
	if action == "" && owner == actor && last.Id != "" && p.StandaloneMarkerUID != "" {
		if p.State == "failed" && last.State == "failed" && known == observation(p) {
			return &last
		}
		if p.State == "installed" && last.State == "ready" && known == observation(p) {
			if t, err := s.target(r.Context(), c, p); err == nil && t.Cluster == last.ClusterUID && t.Namespace != "" && t.Namespace == p.NamespaceUID {
				last.State, last.Message = verifyAPIs(r.Context(), c, s.Cluster.Base)
				return &last
			}
		} else if p.State == "failed" || p.State == "installing" {
			return &client.PackageInstallation{State: "unknown", Message: "The last attempt left a release marker. Inspect the release with the standalone administrator tool before recovery."}
		}
	}
	if !reviewAllowed(p, action) {
		return nil
	}
	if !installerSocket(i.socket) {
		return &client.PackageInstallation{State: "unavailable", Message: "The private installer is unavailable. Check its socket and permissions."}
	}
	t, err := s.target(r.Context(), c, p)
	if err != nil || !t.bind(p, action) {
		return &client.PackageInstallation{State: "unavailable", Message: "Cannot verify the kube-system and cert-manager namespaces. Check access and refresh."}
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	now := time.Now()
	for key, grant := range i.grants {
		if grant.target.Deadline <= now.Unix() {
			delete(i.grants, key)
		}
	}
	if i.last.State == "running" || len(i.grants) >= 32 {
		return &client.PackageInstallation{State: "unavailable", Message: "Installer busy. Refresh the review shortly."}
	}
	token := deskID()
	expiry := now.UTC().Add(5 * time.Minute)
	t.Deadline = expiry.Unix()
	i.grants[token] = installGrant{actor, t, planDigest(p)}
	message := "Install into the existing cert-manager namespace."
	if t.Namespace == "" {
		message = "Create the cert-manager namespace and install the controller."
	}
	switch action {
	case "upgrade":
		message = "Upgrade cert-manager from v1.21.2 to v1.21.3 using the verified chart and values."
	case "rollback":
		message = "Reapply cert-manager v1.21.2 in place of v1.21.3. This does not restore data."
	case "remove":
		message = "Remove cert-manager controllers and webhooks. Retain the namespace, CRDs, issued Secrets and Helm history. Certificate renewals will stop."
	}
	return &client.PackageInstallation{Action: action, State: "review", Review: token, ClusterUID: t.Cluster, ExpiresAt: expiry.Format(time.RFC3339), Message: message}
}

func (s *Server) installation(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	if !s.canInstall(r) {
		return kube.E(403, "The installer requires an authorized cluster administrator.")
	}
	i, actor := s.Installer, s.principal(r)
	if r.Method == "GET" {
		i.mu.Lock()
		last, owner := i.last, i.owner
		i.mu.Unlock()
		if owner != actor || last.Id == "" {
			return kube.E(404, "Refresh the live package plan to check the release.")
		}
		output(w, 200, last)
		return nil
	}
	if a, ok := w.(*activityWriter); ok {
		a.resource = "cert-manager"
	}
	var in client.PackageInstallRequest
	if err := decode(w, r, &in); err != nil {
		return err
	}
	confirmation := "cert-manager"
	switch in.Action {
	case "", "upgrade", "rollback":
	case "remove":
		confirmation = "remove cert-manager"
	default:
		return kube.E(400, "Unknown controller action.")
	}
	if in.ConfirmName != confirmation || !in.ApproveClusterScope {
		return kube.E(400, "Confirm cert-manager and its cluster-wide changes.")
	}
	stale := kube.E(409, "Installation review expired or changed. Review the live plan again.")
	i.mu.Lock()
	g, ok := i.grants[in.Review]
	previous := i.last.Id
	if ok && g.actor == actor {
		delete(i.grants, in.Review)
	}
	i.mu.Unlock()
	if !ok || g.actor != actor || in.Action != g.target.Action || g.target.Deadline <= time.Now().Unix() {
		return stale
	}
	p, err := catalog.Preview(r.Context(), c, s.Cluster.Base, "cert-manager")
	if err != nil {
		return err
	}
	if !reviewAllowed(p, in.Action) || planDigest(p) != g.plan {
		return stale
	}
	t, err := s.target(r.Context(), c, p)
	if err != nil {
		return err
	}
	t.Deadline = g.target.Deadline
	if !t.bind(p, in.Action) || t != g.target || t.Deadline <= time.Now().Unix() || r.Context().Err() != nil {
		return stale
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.last.Id != previous || i.last.State == "running" || i.ctx.Err() != nil {
		return kube.E(409, "Installer busy. Refresh to check progress.")
	}
	job := client.PackageInstallation{Action: in.Action, Id: deskID(), ClusterUID: t.Cluster, State: "running", Message: "Connecting to the private installer…"}
	t.Operation = installationRef(job.Id, actor.actor, s.Mode, t)
	entry := ActivityEntry{Time: time.Now().UTC(), Actor: actor.actor, Resource: "cert-manager", Namespace: "cert-manager", Action: marketplaceEvent(t.Action, "started"), RequestID: job.Id, Status: 202}
	if err := s.Activity.record(entry); err != nil {
		return kube.E(503, "Could not record installation. No request was sent.")
	}
	clear(i.grants)
	i.pending = nil
	i.owner, i.last = actor, job
	i.workers.Go(func() {
		ctx, cancel := context.WithTimeout(i.ctx, 18*time.Minute)
		defer cancel()
		state, message := i.execute(ctx, t, func(text string) {
			i.mu.Lock()
			i.last.Message = text
			i.mu.Unlock()
		})
		var result installObservation
		if state == "ready" {
			verify, cancelVerify := context.WithTimeout(ctx, 30*time.Second)
			defer cancelVerify()
			observed, err := catalog.Preview(verify, c, s.Cluster.Base, "cert-manager")
			if err != nil || !terminalOutcome(t, observed) {
				state, message = "unknown", "Helm completed, but the release marker could not be verified. Review the live release."
			} else {
				result = observation(observed)
				state, message = verifyOutcome(verify, c, s.Cluster.Base, t.Action)
			}
		}
		entry.Time = time.Now().UTC()
		entry.Action = marketplaceEvent(t.Action, state)
		entry.Status = 502
		if state == "ready" {
			entry.Status = 200
		}
		if err := s.Activity.record(entry); err != nil {
			message += " Activity could not be saved."
		}
		i.mu.Lock()
		i.last.State, i.last.Message = state, message
		i.observed = result
		if state == "unknown" {
			i.pending = &entry
			select {
			case i.wake <- struct{}{}:
			default:
			}
		}
		i.mu.Unlock()
	})
	output(w, 202, job)
	return nil
}

func terminalOutcome(t installTarget, p catalog.Plan) bool {
	if p.StandaloneMarkerUID == "" || p.Operation != t.Operation || p.Revision == "" {
		return false
	}
	if t.Action == "" {
		return p.State == "installed" && p.StandaloneVersion == t.Version
	}
	if p.StandaloneMarkerUID != t.Marker || p.NamespaceUID != t.Namespace {
		return false
	}
	if t.Action == "remove" {
		return p.State == "retained" && p.Revision == t.HelmRevision && p.StandaloneVersion == t.SourceVersion
	}
	revision, err := strconv.ParseUint(t.HelmRevision, 10, 32)
	return err == nil && p.State == "installed" && p.Revision == strconv.FormatUint(revision+1, 10) &&
		((t.Action == "upgrade" && p.StandaloneVersion == "v1.21.3") || (t.Action == "rollback" && p.StandaloneVersion == "v1.21.2"))
}

func verifyOutcome(ctx context.Context, c *http.Client, base, action string) (string, string) {
	if action == "remove" {
		return "ready", "Controller removed. The namespace, CRDs and Helm history were retained."
	}
	return verifyAPIs(ctx, c, base)
}

func verifyAPIs(ctx context.Context, c *http.Client, base string) (string, string) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	clients := kube.NewClients(base, c)
	for plural, kind := range map[string]string{"certificates": "Certificate", "issuers": "Issuer"} {
		if clients.CheckList(ctx, schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: plural}, kind) != nil {
			return "unknown", "Helm completed, but API discovery is incomplete. Refresh the plan before retrying."
		}
	}
	return "ready", "Controller and webhook verified. The certificate APIs are available."
}

func (i *Installer) execute(ctx context.Context, t installTarget, progress func(string)) (string, string) {
	d := net.Dialer{Timeout: 3 * time.Second}
	conn, err := d.DialContext(ctx, "unix", i.socket)
	if err != nil {
		return "failed", "Installer unavailable. Check the private socket, then review again."
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	if json.NewEncoder(conn).Encode(t) == nil {
		lines := bufio.NewScanner(conn)
		lines.Buffer(make([]byte, 128), 128)
		for lines.Scan() {
			switch lines.Text() {
			case "checking":
				progress("Checking cluster identity, release ownership and signatures…")
			case "applying":
				switch t.Action {
				case "remove":
					progress("Removing the controller and retaining resource definitions…")
				case "rollback", "upgrade":
					progress("Applying the reviewed controller version…")
				default:
					progress("Installing the pinned Helm chart…")
				}
			case "verifying":
				if t.Action == "remove" {
					progress("Checking retained definitions and Helm history…")
				} else {
					progress("Checking the rollout and webhook…")
				}
			case "ready":
				return "ready", ""
			case "removal-disabled":
				return "failed", "Removal is disabled. Start the private installer with --approve-controller-removal to allow reviewed removals."
			case "rejected":
				return "failed", "Installer rejected the target or prerequisites. Check the cluster, bundle and release owner."
			case "failed":
				return "failed", "Controller operation did not complete. Check Helm history and the release marker before retrying."
			default:
				return "unknown", "Unexpected installer response. Check the live release."
			}
		}
	}
	return "unknown", "Installer connection lost. Check the release marker and Helm history before retrying."
}
