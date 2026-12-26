package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/state"
)

// The worker sees an opaque correlation value, not the console actor or
// request ID. A history restored on another cluster cannot match the marker.
func installationRef(id, actor, mode string, t installTarget) string {
	identity := []string{"cert-manager", id, actor, mode, t.Cluster, t.Version, t.Digest, t.Values}
	if t.Action != "" {
		identity = append(identity, t.Action, t.Namespace, t.Marker, t.HelmRevision, t.SourceVersion)
	}
	b, _ := json.Marshal(identity)
	return deskDigest(b)
}

func marketplaceEvent(action, state string) string {
	if action == "" {
		action = "installation"
	}
	return "Marketplace " + action + " " + state
}

func eventOperation(event string) (string, bool) {
	for _, action := range []string{"", "upgrade", "rollback", "remove"} {
		if strings.HasPrefix(event, marketplaceEvent(action, "")) {
			return action, true
		}
	}
	return "", false
}

// Kept outside backups and retention. Record the latest transition with its
// audit entry, so a restored history cannot start or stop a local observer.
const localInstallerKey = "standalone-installer/v1"

func installerTransition(e ActivityEntry) bool {
	_, known := eventOperation(e.Action)
	return known && e.Namespace == "cert-manager" && e.Resource == "cert-manager"
}

func installerStart(e ActivityEntry) bool {
	return e.Status == http.StatusAccepted && installerTransition(e) && strings.HasSuffix(e.Action, " started")
}

func unresolvedInstaller(e ActivityEntry) bool {
	action, known := eventOperation(e.Action)
	return known && e.Actor != "" && len(e.RequestID) == 32 &&
		(e.Action == marketplaceEvent(action, "started") && e.Status == http.StatusAccepted ||
			e.Action == marketplaceEvent(action, "unknown") && e.Status == http.StatusBadGateway)
}

func installerTerminal(e ActivityEntry) bool {
	action, known := eventOperation(e.Action)
	if !known || e.Actor == "" || len(e.RequestID) != 32 {
		return false
	}
	switch strings.TrimPrefix(e.Action, marketplaceEvent(action, "")) {
	case "ready", "reconciled: ready":
		return e.Status == http.StatusOK
	case "failed", "reconciled: failed":
		return e.Status == http.StatusBadGateway
	}
	return false
}

func validInstallerEvent(e ActivityEntry) bool {
	return installerTransition(e) && (unresolvedInstaller(e) || installerTerminal(e))
}

// The recovery reader decodes struct fields case-insensitively. Require one
// canonical spelling so a second field cannot override the import marker.
func installerFields(raw []byte) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, state.ErrArchive
	}
	for key, value := range fields {
		if strings.EqualFold(key, "importedInstaller") && (key != "importedInstaller" || string(value) != "true") {
			return nil, state.ErrArchive
		}
	}
	return fields, nil
}

// Restoration preserves the original key for deduplication. Keep provenance
// with the row so pruning removes it too. ActivityEntry ignores the private
// flag on public reads. Never replace an existing local row with an import.
func restoreActivity(tx state.Tx, key string, raw []byte) error {
	if tx.Get(state.Activity, key) != nil {
		return nil
	}
	var e ActivityEntry
	if err := json.Unmarshal(raw, &e); err != nil {
		return err
	}
	if !installerTransition(e) {
		return tx.Put(state.Activity, key, raw)
	}
	fields, err := installerFields(raw)
	if err != nil {
		return err
	}
	fields["importedInstaller"] = json.RawMessage("true")
	return putRecord(tx, state.Activity, key, fields)
}

// Before RC92 older writers only appended Activity. On reopen check for a
// newer transition even when an existing local marker survived a downgrade.
// Embed the scan boundary in the marker so RC92 can still read its fields.
// Untagged evidence can resume observation only. Reconciliation still needs
// a live release marker matching the actor, request and cluster.
func migrateInstallerState(tx state.Tx) error {
	var last struct {
		ActivityEntry
		Through string `json:"scannedThrough,omitempty"`
	}
	raw := tx.Get(state.Meta, localInstallerKey)
	if raw != nil && (json.Unmarshal(raw, &last) != nil || last.Action != "" && !validInstallerEvent(last.ActivityEntry)) {
		return state.ErrArchive
	}
	var readErr error
	through := last.Through
	// A future-dated archive row must not move the cursor past subsequent
	// writes. Keep this bound separate from the event time of the marker.
	now := activityKey(ActivityEntry{Time: time.Now()}, "")
	// A later job can both start and finish before the next boot. Skip its
	// superseded start while searching for the original job's completion.
	type operation struct{ actor, id, action string }
	identity := func(e ActivityEntry) operation {
		action, _ := eventOperation(e.Action)
		return operation{e.Actor, e.RequestID, action}
	}
	completed := make(map[operation]bool)
	changed := false
	tx.Newest(state.Activity, func(key string, raw []byte) bool {
		if key <= last.Through {
			return false
		}
		var row struct {
			ActivityEntry
			Imported bool `json:"importedInstaller"`
		}
		if json.Unmarshal(raw, &row) != nil {
			readErr = state.ErrArchive
			return false
		}
		if row.Imported {
			return true
		}
		if through == last.Through && key <= now {
			through = key
		}
		e := row.ActivityEntry
		if !validInstallerEvent(e) {
			return true
		}
		if !e.Time.After(last.Time) {
			return false
		}
		// An unrelated completion cannot release an existing write barrier.
		if unresolvedInstaller(last.ActivityEntry) {
			id := identity(e)
			if completed[id] {
				return true
			}
			if installerTerminal(e) && id != identity(last.ActivityEntry) {
				completed[id] = true
				return true
			}
		}
		last.ActivityEntry = e
		changed = true
		return false
	})
	if readErr != nil {
		return readErr
	}
	if raw != nil && !changed && through == last.Through {
		return nil
	}
	last.Through = through
	return putRecord(tx, state.Meta, localInstallerKey, last)
}

func (a *Activity) interruptedInstallation() *ActivityEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	var last ActivityEntry
	if a.db == nil {
		for _, e := range a.items {
			if installerTransition(e) {
				last = e
				break
			}
		}
	} else if err := a.db.View(func(tx state.Tx) error {
		return json.Unmarshal(tx.Get(state.Meta, localInstallerKey), &last)
	}); err != nil {
		return nil
	}
	if unresolvedInstaller(last) {
		return &last
	}
	return nil
}

// Only an interrupted observation wakes this worker. No install request is
// ever retried. Once the original time budget passes, explicit plan refresh
// can still reconcile a late result.
func (s *Server) resumeInstallations(ctx context.Context) {
	i := s.Installer
	if i == nil || s.Activity == nil || !s.Writes || s.Modules == nil || !s.Modules.Enabled("certificates") ||
		!(s.Mode == "local" || s.Mode == "managed" && s.Managed != nil && s.Managed.allAdmins) {
		return
	}
	if e := s.Activity.interruptedInstallation(); e != nil {
		i.pending = e
		i.wake <- struct{}{}
	}
	s.Desk.workers.Go(func() {
		c := s.Cluster.Client("")
		for {
			select {
			case <-ctx.Done():
				return
			case <-i.wake:
			}
			for delay := 2 * time.Second; ; delay = min(2*delay, time.Minute) {
				i.mu.Lock()
				entry := i.pending
				i.mu.Unlock()
				if entry == nil || ctx.Err() != nil {
					break
				}
				check, cancel := context.WithTimeout(ctx, 30*time.Second)
				marker, err := catalog.StandaloneMarker(check, c, s.Cluster.Base)
				if err == nil && marker.Operation != "" {
					if p, err := catalog.Preview(check, c, s.Cluster.Base, "cert-manager"); err == nil {
						s.reconcileInstallation(check, c, p)
					}
				}
				cancel()
				i.mu.Lock()
				done := i.pending != entry
				i.mu.Unlock()
				if done || time.Since(entry.Time) > 18*time.Minute || marker.State == "blocked" || marker.StandaloneMarkerUID != "" && marker.State != "installing" && marker.Operation == "" {
					break
				}
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-i.wake:
					timer.Stop()
				case <-timer.C:
				}
			}
		}
	})
}

// Accept only a terminal state written by the worker for this exact install.
// Retain the interrupted event and append a single linked observation.
func (s *Server) reconcileInstallation(ctx context.Context, c *http.Client, p catalog.Plan) {
	if p.Operation == "" || p.StandaloneMarkerUID == "" || (p.State != "installed" && p.State != "failed" && p.State != "retained") {
		return
	}
	i := s.Installer
	i.mu.Lock()
	pending := i.pending
	i.mu.Unlock()
	if pending == nil {
		return
	}
	action, known := eventOperation(pending.Action)
	target, err := s.target(ctx, c, p)
	if !known || err != nil || target.Namespace == "" || target.Namespace != p.NamespaceUID {
		return
	}
	if action != "" {
		// Recreate the reviewed source identity from a terminal revision.
		target.bind(p, action)
		if action != "remove" {
			n, err := strconv.ParseUint(p.Revision, 10, 64)
			if err != nil || n < 2 {
				return
			}
			target.HelmRevision = strconv.FormatUint(n-1, 10)
			target.SourceVersion = "v1.21.2"
			if action == "rollback" {
				target.SourceVersion = "v1.21.3"
			}
		}
	} else if p.StandaloneVersion != target.Version {
		return
	}
	target.Operation = installationRef(pending.RequestID, pending.Actor, s.Mode, target)
	if p.Operation != target.Operation || (!(p.State == "failed" && action == "") && !terminalOutcome(target, p)) {
		return
	}
	job := client.PackageInstallation{Action: action, Id: pending.RequestID, ClusterUID: target.Cluster, State: "failed", Message: "The installer reported a failure. Inspect Helm history before retrying."}
	event := *pending
	event.Status = 502
	if p.State == "installed" || p.State == "retained" {
		revision, err := strconv.ParseUint(p.Revision, 10, 64)
		if err != nil || revision == 0 {
			return
		}
		job.State, job.Message = verifyOutcome(ctx, c, s.Cluster.Base, action)
		if job.State != "ready" {
			return
		}
		event.Status = 200
	}
	// API discovery may take time: reject concurrent replacement or revision drift.
	live, err := catalog.StandaloneMarker(ctx, c, s.Cluster.Base)
	if err != nil || observation(live) != observation(p) {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.pending != pending || ctx.Err() != nil {
		return
	}
	event.Time = time.Now().UTC()
	event.Action = marketplaceEvent(action, "reconciled: "+job.State)
	if err := s.Activity.record(event); err != nil {
		job.Message += " Activity could not be saved."
	}
	i.pending = nil
	i.owner = principal{actor: event.Actor}
	if s.Mode == "managed" {
		i.owner.role = "administrator"
	}
	i.last = job
	i.observed = observation(p)
}
