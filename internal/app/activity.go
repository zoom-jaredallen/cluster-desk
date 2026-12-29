package app

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

const activityLimit = 500

type ActivityEntry struct {
	CertificateUID string                        `json:"certificateUID,omitempty"`
	Extension      *client.ExtensionReviewRecord `json:"extension,omitempty"`
	Time           time.Time                     `json:"time"`
	Actor          string                        `json:"actor"`
	Namespace      string                        `json:"namespace"`
	Resource       string                        `json:"resource"`
	Action         string                        `json:"action"`
	Status         int                           `json:"status"`
	RequestID      string                        `json:"requestId"`
}
type Activity struct {
	db             state.Store
	pending        map[string]ActivityEntry
	installerEvent *ActivityEntry // last local transition in retry order
	mu             sync.Mutex
	path           string
	items          []ActivityEntry
	pruned         int // legacy file cursor offset
	dirty          bool
	checked        time.Time
}

func OpenActivity(path string) (*Activity, error) {
	a := &Activity{path: path}
	if path == "" {
		return a, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return a, a.save()
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &a.items); err != nil {
		return nil, err
	}
	if len(a.items) > activityLimit {
		a.items = a.items[:activityLimit]
	}
	return a, nil
}
func (a *Activity) save() error {
	if a.db != nil {
		err := a.db.Update(func(t state.Tx) error {
			for k, v := range a.pending {
				if err := putRecord(t, state.Activity, k, v); err != nil {
					return err
				}
			}
			if a.installerEvent != nil {
				return putRecord(t, state.Meta, localInstallerKey, a.installerEvent)
			}
			return nil
		})
		if err == nil {
			a.installerEvent = nil
			a.pending = nil
		}
		return err
	}
	if a.path == "" {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(a.path), ".activity-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(a.items)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), a.path)
}

func (a *Activity) recordExportStart(entry ActivityEntry, durable bool) error {
	if err := a.record(entry); err != nil || !durable {
		return err
	}
	if a.path == "" {
		return errors.New("persistent Activity required")
	}
	// Persist the rename as well as the file before acknowledging an audit start.
	dir, err := os.Open(filepath.Dir(a.path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func (a *Activity) record(e ActivityEntry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	// A start is an admission decision. If the transaction fails, the caller
	// rejects the operation and never dispatches it. Do not retry that start
	// with a later audit flush, or discard older buffered observations.
	start := installerStart(e)
	previous, items, pruned := a.installerEvent, a.items, a.pruned
	var key string
	if a.db != nil {
		if a.pending == nil {
			a.pending = map[string]ActivityEntry{}
		}
		if len(a.pending) >= activityLimit {
			err := errors.New("activity retry buffer full")
			log.Printf("activity persistence failed: %v", err)
			// Preserve independent audit output for observed operations. A
			// rejected installer start has not been dispatched.
			if !start {
				logActivity(e)
			}
			return err
		}
		key = activityKey(e, deskID())
		a.pending[key] = e
		if installerTransition(e) {
			a.installerEvent = &e
		}
	} else {
		if start {
			a.items = slices.Clip(a.items) // keep the previous history intact until rename
		}
		a.items = slices.Insert(a.items, 0, e)
		if len(a.items) > activityLimit {
			a.pruned++
			a.items = a.items[:activityLimit]
		}
	}
	err := a.save()
	a.dirty = err != nil
	if err != nil {
		log.Printf("activity persistence failed: %v", err)
		if start {
			delete(a.pending, key)
			a.installerEvent, a.items, a.pruned = previous, items, pruned
			return err
		}
	}
	logActivity(e)
	return err
}

func logActivity(e ActivityEntry) {
	b, _ := json.Marshal(e)
	log.Printf("activity %s", b)
}

// Capture the HTTP decision, including protocol upgrades. Store the registered
// route, resource identifiers and verified extension projections. Never record bodies, URLs or headers.
type activityWriter struct {
	certificateUID string
	extension      *client.ExtensionReviewRecord
	http.ResponseWriter
	status           int
	resource         string
	scope            string
	action           string
	exportDetail     string
	storageOperation string
	setupOutcome     string
	operation        string
}

func (w *activityWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *activityWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *activityWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.ResponseWriter.Write(b)
}
func (w *activityWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, b, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.status = http.StatusSwitchingProtocols
	}
	return c, b, err
}
func created(w http.ResponseWriter, name string) {
	if recorder, ok := w.(*activityWriter); ok {
		recorder.resource = name
	}
}

// A setup can finish partially with HTTP 200. Keep the HTTP request ID
// intact and correlate the bounded outcome with the server-issued receipt.
func (w *activityWriter) recordSetup(out client.NamespaceSetupResult) {
	switch out.State {
	case "verified", "created", "incomplete", "unconfirmed", "restored", "drift", "blocked":
	default:
		return
	}
	result := out.State
	if out.State == "created" {
		result += "/Namespace"
	} else {
		for _, step := range out.Steps {
			if slices.Contains([]string{"Namespace", policyQuota, policyRange, "Registry"}, step.Kind) &&
				slices.Contains([]string{"blocked", "drift", "unconfirmed"}, step.State) {
				result += "/" + step.Kind
				break
			}
		}
	}
	if _, err := hex.DecodeString(out.RequestId); err == nil && len(out.RequestId) == 32 {
		result += " " + out.RequestId
	}
	w.setupOutcome = result
}

func (s *Server) audit(w *activityWriter, r *http.Request, pattern string) {
	code := w.status
	if code == 0 {
		code = 200
		if r.Context().Err() != nil {
			code = 499
		}
	}
	ns, name := r.PathValue("ns"), r.PathValue("name")
	if name == "" {
		name = w.resource
	}
	silence := strings.HasPrefix(pattern, "POST "+alertBase+"/silences/")
	if silence || strings.HasPrefix(pattern, "POST /api/v1/namespace-setups/") || pattern == "POST /api/v1/pki/issuer-credentials" || pattern == "POST /api/v1/security-groups" && w.action == "rollout" {
		ns = w.scope
	}
	if pattern == "POST /api/v1/namespace-setups/apply" && w.setupOutcome != "" {
		pattern += "/" + w.setupOutcome
	}
	if (pattern == "POST /api/v1/desk/appearance/review" || pattern == "PUT /api/v1/desk/appearance") && w.action != "" {
		pattern += " " + w.action
	}
	if pattern == "POST /api/v1/desk/workspaces" && w.action != "" {
		pattern += "/" + w.action
	}
	if strings.Contains(pattern, "/autoscalers/") && slices.Contains([]string{"create", "edit", "remove"}, w.operation) {
		pattern += "/" + w.operation
	}
	if strings.Contains(pattern, "/image-deployments/") && slices.Contains([]string{"create", "resume", "withdraw", "delete"}, w.action) {
		pattern += "/" + w.action
	}
	dns := strings.HasPrefix(pattern, "POST /api/v1/dns/") || pattern == "POST "+dnsMarketPath
	if dns {
		ns = w.scope
		if w.action != "" {
			pattern += "/" + w.action
		}
	}
	if !kube.Label(ns) {
		ns = ""
	}
	if !dns && !validRouteName(pattern, name) {
		name = ""
	}
	if (strings.Contains(pattern, "/ingresses") || strings.Contains(pattern, "/certificates") || strings.Contains(pattern, "/storage/")) && slices.Contains([]string{"review", "apply"}, w.action) {
		if pattern == "POST /api/v1/storage/longhorn-ops/{collection}" && w.storageOperation != "" {
			pattern += "/" + w.storageOperation
		} else if strings.Contains(pattern, "/storage/") && slices.Contains([]string{"create", "grow", "delete", "retain", "snapshot", "backup", "restore"}, w.storageOperation) {
			pattern += "/" + w.storageOperation
		}
		pattern += "/" + w.action
	}
	if strings.Contains(pattern, "/pki/") && slices.Contains([]string{"review", "apply"}, w.action) {
		if slices.Contains([]string{"create", "edit", "delete", "renew", "rotate", "approve", "deny", "submit", "clone", "retire"}, w.operation) {
			pattern += "/" + w.operation
		}
		pattern += "/" + w.action
	}
	if strings.Contains(pattern, "/export/") && w.exportDetail != "" {
		pattern += " " + w.exportDetail
	}
	if pattern == "POST /api/v1/git/connection" && w.action == "seal" {
		pattern += "/seal"
	}
	if pattern == catalogGitRoute && slices.Contains([]string{"upgrade", "rollback"}, w.operation) && slices.Contains([]string{"review", "commit"}, w.action) {
		pattern += "/" + w.operation + "/" + w.action
	}
	if strings.HasSuffix(pattern, "/git-change") && slices.Contains([]string{"start", "stop", "delete"}, w.operation) && slices.Contains([]string{"review", "commit"}, w.action) {
		pattern += "/" + w.operation + "/" + w.action
	}
	if pattern == deliveryReconcileRoute {
		if k, ok := deliveryKindFor(r.PathValue("kind")); ok {
			pattern = strings.Replace(pattern, "{kind}", k.name, 1)
		}
	}
	if strings.Contains(pattern, "/delivery/") && w.operation == "reconcile" && slices.Contains([]string{"review", "apply"}, w.action) {
		pattern += "/" + w.action
	}
	if silence {
		if slices.Contains([]string{"accepted", "uncertain", "not-submitted"}, w.action) {
			pattern += "/" + w.action
		}
	} else if strings.Contains(pattern, "/operations/") && slices.Contains([]string{"review", "apply"}, w.action) {
		if slices.Contains([]string{"cordon", "uncordon", "restart", "rollback", "resourcequota-create", "resourcequota-update", "resourcequota-delete", "limitrange-create", "limitrange-update", "limitrange-delete"}, w.operation) {
			pattern += "/" + w.operation
		}
		pattern += "/" + w.action
	}
	if strings.Contains(pattern, "/load-balancers") && w.action != "" {
		if w.action == "review Service" {
			pattern += "/review"
		} else {
			pattern += "/apply"
		}
	}
	if pattern == "POST /api/v1/security-groups" && w.action != "" {
		pattern += "/" + w.action
	}
	if _, ok := workloadTypes[r.PathValue("kind")]; ok && strings.Contains(pattern, "/workloads/") {
		pattern = strings.Replace(pattern, "{kind}", r.PathValue("kind"), 1)
		if action := w.action; action != "" {
			pattern += "/" + action
		}
	}
	if strings.Contains(pattern, "/management/") || strings.HasSuffix(pattern, "/managed-namespaces") {
		if _, ok := managedKinds[r.PathValue("kind")]; ok {
			pattern = strings.Replace(pattern, "{kind}", r.PathValue("kind"), 1)
		}
		if slices.Contains([]string{"create", "update", "delete", "suspend", "resume", "reconcile", "rollback"}, w.action) {
			pattern += "/" + w.action
		}
	}
	s.Activity.record(ActivityEntry{
		Time: time.Now().UTC(), Actor: s.principal(r).actor, Namespace: ns, Resource: name,
		CertificateUID: w.certificateUID, Action: pattern, Status: code, RequestID: w.Header().Get("X-Request-ID"), Extension: w.extension,
	})
}
