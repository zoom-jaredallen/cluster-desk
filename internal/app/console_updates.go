package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	su "clusterdesk.local/clusterdesk/internal/selfupdate"
	"clusterdesk.local/clusterdesk/internal/state"
	core "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
)

type consoleUpdates struct {
	last                             atomic.Pointer[su.Request]
	cache                            *su.Cache
	draft                            bool
	owner, release, namespace, image string
	store                            su.Store
	reviews                          applicationTickets
	writes                           sync.RWMutex
	wake                             chan struct{}
}

func (s *Server) ConfigureUpdates() error {
	endpoint := os.Getenv("CLUSTERDESK_UPDATE_URL")
	if endpoint == "" {
		return nil
	}
	src, err := su.NewSource(endpoint, os.Getenv("CLUSTERDESK_UPDATE_CHANNEL"), os.Getenv("CLUSTERDESK_UPDATE_KEY"))
	if err != nil {
		return err
	}
	u := &consoleUpdates{cache: &su.Cache{Source: src}, owner: os.Getenv("CLUSTERDESK_UPDATE_OWNER"), release: os.Getenv("CLUSTERDESK_HOST_ACCOUNT"), namespace: os.Getenv("CLUSTERDESK_HOST_NAMESPACE"), image: os.Getenv("CLUSTERDESK_UPDATE_IMAGE"), wake: make(chan struct{}, 1)}
	u.draft = u.owner == "flux" && os.Getenv("CLUSTERDESK_UPDATE_DRAFT") == "true"
	switch u.owner {
	case "helm", "flux", "external", "k3s":
	default:
		u.owner = "external"
	}
	key := "console-feed-" + src.Channel + "-" + deskDigest(src.Key)
	u.cache.Save = func(b []byte) error {
		return s.Desk.db.Update(func(tx state.Tx) error { return tx.Put(state.Meta, key, b) })
	}
	if err = s.Desk.db.View(func(tx state.Tx) error {
		if raw := tx.Get(state.Meta, key); len(raw) > 0 {
			return u.cache.Restore(append([]byte(nil), raw...))
		}
		return nil
	}); err != nil {
		return err
	}
	if os.Getenv("CLUSTERDESK_UPDATE_ENROLLED") == "true" {
		if s.Mode != "managed" || !s.Writes || u.owner != "helm" || !kube.Label(u.namespace) || !kube.Label(u.release) || s.Desk.path == "" {
			return errors.New("console updater requires a persistent managed Helm installation")
		}
		cfg, e := rest.InClusterConfig()
		if e != nil {
			return e
		}
		cfg.Timeout = 4 * time.Second
		c, e := core.NewForConfig(cfg)
		if e != nil {
			return e
		}
		u.store = su.Store{Client: c.ConfigMaps(u.namespace), Name: u.release + "-updates"}
	}
	s.Desk.updates = u
	return nil
}
func (u *consoleUpdates) view() client.ConsoleUpdate {
	out := client.ConsoleUpdate{Current: su.Current, State: "disabled", Owner: "external", Channel: "off"}
	if u == nil {
		return out
	}
	out.Owner = u.owner
	out.Channel = u.cache.Channel
	out.Release = u.release
	out.Namespace = u.namespace
	snap := u.cache.Snapshot()
	if !snap.Last.IsZero() {
		out.LastCheck = snap.Last.Format(time.RFC3339)
	}
	if snap.Stale {
		out.State = "unavailable"
		return out
	}
	out.State = "current"
	known := false
	for _, rel := range snap.Feed.Releases {
		if rel.Version == su.Current && !rel.Withdrawn && rel.Index == u.image {
			known = true
		}
	}
	t := snap.Feed.Next(su.Current)
	if t == nil {
		if !known {
			out.State = "unverified"
		}
		return out
	}
	out.Summary = t.Summary
	out.Target = t.Version
	out.Commit = t.Commit
	out.Digest = t.Index
	out.Chart = t.Chart
	out.State = "guided"
	switch {
	case !known:
		out.Reason = "The installed image does not match a verified release."
	case u.draft:
		out.State = "proposal"
		out.Reason = "Review the chart commit and image digest together. Flux deploys only after merge."
	case u.owner == "flux":
		out.Reason = "Update the chart commit and image digest together in Git."
	case u.owner != "helm":
		out.Reason = "Apply this release through the original installation method."
	case u.store.Client == nil:
		out.Reason = "Enable the independent updater for this Helm installation."
	case !t.Rollback || t.Protocol != su.Protocol:
		out.Reason = "This release requires a manual migration."
	default:
		out.State = "available"
	}
	return out
}
func planBinding(actor string, p su.Plan, rev int, offer client.ConsoleUpdate, receipts string) string {
	b, _ := json.Marshal([]any{actor, p, rev, offer.Target, offer.Chart, offer.Digest, receipts})
	return deskDigest(b)
}

// Review uncertain submissions without revealing another actor's resources.
// An expired observation already has a provider acknowledgement. Neither
// expiry nor an upgrade authorizes reissuing the original request.
func upgradeReceipts(tx state.Tx) (string, error) {
	var receipts []string
	err := visitLHTasks(tx, "", func(t lhTask) error {
		if t.active() {
			return errors.New("Longhorn operation in progress")
		}
		// Older records predate the explicit flag.
		if t.State == "Unknown" && (t.Unconfirmed || t.Reason == lhInterrupted || t.Reason == lhMissingAck) {
			receipts = append(receipts, lhDigest(t))
		}
		return nil
	})
	if err != nil || len(receipts) == 0 {
		return "", err
	}
	return lhDigest(receipts), nil
}

func (s *Server) consoleUpdate(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	u := s.Desk.updates
	ctx := r.Context()
	var review client.ConsoleReview
	var apply client.ConsoleApply
	path := r.URL.Path
	switch {
	case strings.HasSuffix(path, "/check"):
		if u != nil {
			_ = u.cache.Check(ctx)
		}
	case strings.HasSuffix(path, "/review"):
		if e := decodeLimit(w, r, &review, 1024); e != nil {
			return e
		}
	case strings.HasSuffix(path, "/apply"):
		if e := decodeLimit(w, r, &apply, 1024); e != nil {
			return e
		}
		if len(apply.IdempotencyKey) < 16 || len(apply.IdempotencyKey) > 80 || len(apply.ReviewId) != 64 {
			return kube.E(400, "Invalid upgrade confirmation.")
		}
	}
	out := u.view()
	if r.PathValue("id") == "" && (r.Method == "GET" || strings.HasSuffix(path, "/check")) {
		if u != nil && r.Method == "GET" {
			if req := u.last.Load(); req != nil {
				out.OperationId = req.ID
			}
		}
		output(w, 200, out)
		return nil
	}
	if u != nil && u.draft && r.Method == "POST" {
		return s.consoleProposal(w, r, u, out, review, apply)
	}
	if u == nil || u.store.Client == nil {
		return kube.E(409, "This installation is not enrolled for direct upgrades.")
	}
	rec, e := u.store.Read(ctx)
	if e != nil {
		return kube.E(503, "Cannot read the independent updater.")
	}
	req, st := rec.Request, rec.Status
	if id := r.PathValue("id"); id != "" {
		if req.ID != id {
			return kube.E(404, "Upgrade operation not found.")
		}
		out.OperationId = id
		out.Phase = "queued"
		out.Previous = req.Plan.Installed
		out.Target = req.Target
		out.Revision = strconv.Itoa(req.Plan.Revision)
		if st.ID == id {
			out.Phase = st.Phase
		}
		output(w, 200, out)
		return nil
	}
	actor := s.profileKey(r)
	id := deskDigest([]byte(actor + "|" + apply.ReviewId + "|" + apply.IdempotencyKey))
	if apply.ReviewId != "" && id == req.ID {
		out.OperationId = id
		out.Revision = strconv.Itoa(req.Plan.Revision)
		out.Target = req.Target
		output(w, 202, out)
		return nil
	}
	p := st.Plan
	if out.State != "available" || st.Active(req) || time.Since(st.Observed) > 2*time.Minute || p.Installed != su.Current || p.Release != u.release || p.Namespace != u.namespace || p.Identity == "" || p.NamespaceUID == "" || p.Revision < 1 {
		return kube.E(409, "Check the installation owner, updater health and current Helm revision before retrying.")
	}
	if _, e := s.Desk.key(); e != nil {
		return kube.E(409, "Configure an encrypted backup key in Backup & restore first.")
	}
	snap := u.cache.Snapshot()
	var receipts string
	if err := s.Desk.db.View(func(tx state.Tx) error {
		var err error
		receipts, err = upgradeReceipts(tx)
		return err
	}); err != nil {
		return kube.E(409, "Check Longhorn task status before reviewing the upgrade.")
	}
	if receipts != "" && strings.HasSuffix(path, "/review") {
		out.Reason = "Longhorn did not confirm a storage request. Check the provider before continuing. Choosing Upgrade acknowledges the uncertain outcome."
	}
	binding := planBinding(actor, p, snap.Feed.Revision, out, receipts)
	out.Revision = strconv.Itoa(p.Revision)
	if strings.HasSuffix(path, "/review") {
		if review.Target != out.Target {
			return kube.E(409, "Release changed. Review it again.")
		}
		out.ReviewId, e = u.reviews.issue(binding, time.Now())
		if e != nil {
			return e
		}
		output(w, 200, out)
		return nil
	}
	if !u.reviews.consume(apply.ReviewId, binding, time.Now()) {
		return kube.E(409, "Review expired or installation changed. Review again.")
	}
	rec.Request = su.Request{ID: id, Actor: actor, Binding: binding, Target: out.Target, Chart: out.Chart, Index: out.Digest, Plan: p, FeedRevision: snap.Feed.Revision, Expires: time.Now().Add(5 * time.Minute)}
	if e = u.store.Submit(ctx, rec); e != nil {
		return kube.E(409, "Could not confirm the upgrade. Check its status before retrying.")
	}
	select {
	case u.wake <- struct{}{}:
	default:
	}
	out.OperationId = id
	output(w, 202, out)
	return nil
}

// The request survives the HTTP session. Only acknowledge the exact preflight
// that was approved, after draining writes and sealing a fresh archive.
func (s *Server) followUpdate(ctx context.Context, u *consoleUpdates) {
	delay := time.Duration(0)
	locked := false
	// A failed acknowledgement can be retried while writes remain drained.
	// Reuse the sealed archive only for the exact request under this lock.
	var sealedFor su.Request
	var archive string
	unlock := func() {
		archive = ""
		sealedFor = su.Request{}
		if locked {
			s.Desk.backupMu.Unlock()
			u.writes.Unlock()
			locked = false
		}
	}
	defer unlock()
	for {
		select {
		case <-ctx.Done():
			return
		case <-u.wake:
		case <-time.After(delay):
		}
		r, e := u.store.Read(ctx)
		delay = time.Minute
		if e != nil {
			if locked {
				delay = 5 * time.Second
			}
			continue
		}
		req, st := r.Request, r.Status
		u.last.Store(&req)
		// A replacement must have opened the same persistent store before the
		// worker counts its ready Pod as a verified upgrade.
		if req.ID != "" && st.ID == req.ID && req.Running != su.Current &&
			((su.Current == req.Target && (st.Phase == "updating" || st.Phase == "verifying")) ||
				(su.Current == req.Plan.Installed && st.Phase == "rollback")) {
			delay = 4 * time.Second
			if s.Desk.db.Check() == nil && s.Desk.validUpgradeBackup(req.Backup) {
				r.Request.Running = su.Current
				_ = u.store.Submit(ctx, r)
			}
			continue
		}
		if !st.Active(req) || req.Plan.Installed != su.Current || st.Phase == "recovery" || (st.Phase == "backup" && time.Now().After(req.Expires)) {
			unlock()
			continue
		}
		delay = 4 * time.Second
		if st.ID != req.ID || st.Phase != "backup" || st.Plan != req.Plan || time.Now().After(req.Expires) || req.Backup != "" {
			continue
		}
		if !locked {
			if !u.writes.TryLock() {
				continue
			}
			if !s.Desk.backupMu.TryLock() {
				u.writes.Unlock()
				continue
			}
			locked = true
		}
		if archive != "" && sealedFor == req {
			if !s.Desk.validUpgradeBackup(archive) {
				r.Request.Backup = "failed"
				unlock()
			} else {
				r.Request.Backup = archive
			}
		} else if file, err := s.upgradeBackup(req); err != nil {
			r.Request.Backup = "failed"
			unlock()
		} else {
			sealedFor, archive = req, file.Name
			r.Request.Backup = archive
		}
		if e = u.store.Submit(ctx, r); e != nil {
			delay = 10 * time.Second
		}
	}
}

// Recheck the on-disk archive with the currently mounted key on acknowledgement
// retries and after a pod replacement. A filename alone cannot prove recovery.
func (d *Desk) validUpgradeBackup(name string) bool {
	if !backupName.MatchString(name) {
		return false
	}
	key, err := d.key()
	if err != nil {
		return false
	}
	path := filepath.Join(d.dir(), name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > state.MaxArchive {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, state.MaxArchive+1))
	if err != nil {
		return false
	}
	snap, err := state.Consume(data, key)
	return err == nil && validateArchive(snap) == nil
}

// Check other durable jobs after obtaining the write barrier.
func (s *Server) upgradeBackup(req su.Request) (client.DeskBackup, error) {
	busy := errors.New("another operation is running")
	if s.Installer != nil {
		s.Installer.mu.Lock()
		pending := s.Installer.pending != nil || s.Installer.last.State == "running"
		s.Installer.mu.Unlock()
		if pending {
			return client.DeskBackup{}, busy
		}
	}
	e := s.Desk.db.View(func(tx state.Tx) error {
		// The observer may not have started yet, or the module may be disabled.
		var marker ActivityEntry
		if json.Unmarshal(tx.Get(state.Meta, localInstallerKey), &marker) != nil || marker.Action != "" && !installerTerminal(marker) {
			return busy
		}
		if jobs, err := pendingTasks(tx); err != nil || len(jobs) > 0 {
			return busy
		}
		receipts, err := upgradeReceipts(tx)
		if err != nil {
			return busy
		}
		if receipts != "" || req.Binding != "" {
			offer := client.ConsoleUpdate{Target: req.Target, Chart: req.Chart, Digest: req.Index}
			if req.Binding != planBinding(req.Actor, req.Plan, req.FeedRevision, offer, receipts) {
				return busy
			}
		}
		return tx.EachPrefix(state.Meta, applicationPrefix, func(_ string, b []byte) error {
			var rec applicationRecord
			if json.Unmarshal(b, &rec) != nil {
				return busy
			}
			switch rec.Operation.State {
			case "reserved", "reconciling", "submitting", "unknown", "investigate":
				return busy
			}
			return nil
		})
	})
	if e != nil {
		return client.DeskBackup{}, e
	}
	return s.Desk.saveBackup(time.Now())
}
