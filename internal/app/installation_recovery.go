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

// There can be only one outstanding standalone release. Never look past a
// newer terminal outcome to attribute a release to an older attempt.
func (a *Activity) interruptedInstallation() *ActivityEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	var pending *ActivityEntry
	visit := func(e ActivityEntry) bool {
		action, known := eventOperation(e.Action)
		if e.Namespace != "cert-manager" || e.Resource != "cert-manager" || !known {
			return true
		}
		if e.Actor != "" && len(e.RequestID) == 32 && (e.Action == marketplaceEvent(action, "started") && e.Status == 202 ||
			e.Action == marketplaceEvent(action, "unknown") && e.Status == 502) {
			pending = &e
		}
		return false
	}
	if a.db == nil {
		for _, e := range a.items {
			if !visit(e) {
				break
			}
		}
	} else if err := a.db.View(func(tx state.Tx) error {
		tx.Newest(state.Activity, func(_ string, b []byte) bool {
			var e ActivityEntry
			return json.Unmarshal(b, &e) == nil && visit(e)
		})
		return nil
	}); err != nil {
		return nil
	}
	return pending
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
