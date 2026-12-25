package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
)

// Local observation journal. Meta is deliberately excluded from imported Desk
// backups. Restoring an archive must never install work for another cluster.
// Nothing in this journal can be executed. Keep fingerprints, never request
// bodies, tokens, backup URLs, arbitrary labels or provider error messages.
const lhInterrupted = "Submission interrupted. Inspect the provider before retrying."
const lhMissingAck = "Acknowledgement unavailable. Inspect the provider and Activity before retrying."
const lhPrefix = "longhorn/tasks/"

type lhTask struct {
	Unconfirmed                                                                                      bool `json:"unconfirmed,omitempty"`
	Purge                                                                                            lhPurge
	ID, Scope, Actor, Namespace, Action, Title, Kind, Name, UID, Revision, Source, SourceUID, Intent string
	State, Reason, Flux, Release, Commit, Identity, Locator, Disk                                    string
	Expected                                                                                         map[string]string
	At, Checked                                                                                      time.Time
}

func lhDigest(v any) string { b, _ := json.Marshal(v); return deskDigest(b) }
func (s *Server) lhScope(actor, ns string) string {
	return lhDigest([]string{s.Mode, s.Cluster.Base, actor, ns})
}
func (t lhTask) key() string  { return lhPrefix + t.Scope + "/" + t.ID }
func (t lhTask) active() bool { return t.State == "Submitting" || t.State == "Pending" }

// The worker only needs open tasks. Rebuild derived keys once per worker
// startup so a downgrade or interrupted rollout cannot strand older tasks.
// Console update safety checks still inspect the authoritative records.
const lhPendingPrefix = "longhorn/pending/"

func storeLHTask(tx state.Tx, task lhTask) error {
	if err := putRecord(tx, state.Meta, task.key(), task); err != nil {
		return err
	}
	k := lhPendingPrefix + task.key()
	if task.active() {
		return tx.Put(state.Meta, k, []byte("1"))
	}
	return tx.Delete(state.Meta, k)
}

// Deadlines belong to the journal, not the current actor's permissions.
// Never infer completion or expire a task with an unknown submission time.
func (t *lhTask) expire(now time.Time) bool {
	if t.At.IsZero() {
		return false
	}
	submissionLimit := 15 * time.Minute
	if t.Action == "upload" || t.Action == "download" {
		submissionLimit = lhTransferTimeout
	}
	switch {
	case t.State == "Submitting" && now.Sub(t.At) >= submissionLimit:
		t.Unconfirmed, t.Reason = true, lhInterrupted
	case t.State == "Pending" && now.Sub(t.At) >= 24*time.Hour:
		t.Reason = "Observation window ended. Verify provider state manually."
	default:
		return false
	}
	t.State, t.Checked = "Unknown", now
	return true
}

func rebuildLHPending(tx state.Tx) error {
	pending, err := lhActiveRows(tx)
	if err != nil {
		return err
	}
	var old []string
	if err := tx.EachPrefix(state.Meta, lhPendingPrefix, func(k string, _ []byte) error {
		old = append(old, k)
		return nil
	}); err != nil {
		return err
	}
	for _, k := range old {
		if err := tx.Delete(state.Meta, k); err != nil {
			return err
		}
	}
	now := time.Now().UTC()
	for _, task := range pending {
		if task.expire(now) {
			if err := storeLHTask(tx, task); err != nil {
				return err
			}
			continue
		}
		if err := tx.Put(state.Meta, lhPendingPrefix+task.key(), []byte("1")); err != nil {
			return err
		}
	}
	return nil
}

func lhPendingRows(tx state.Tx) ([]lhTask, error) {
	var rows []lhTask
	err := tx.EachPrefix(state.Meta, lhPendingPrefix, func(k string, _ []byte) error {
		key := strings.TrimPrefix(k, lhPendingPrefix)
		var task lhTask
		if !strings.HasPrefix(key, lhPrefix) || json.Unmarshal(tx.Get(state.Meta, key), &task) != nil || task.key() != key || !task.active() {
			return fmt.Errorf("invalid pending Longhorn task")
		}
		rows = append(rows, task)
		return nil
	})
	return rows, err
}

func lhRows(tx state.Tx, scope string) ([]lhTask, error) {
	rows, err := lhScanRows(tx, scope, false)
	slices.SortFunc(rows, func(a, b lhTask) int { return b.At.Compare(a.At) })
	return rows, err
}

func lhActiveRows(tx state.Tx) ([]lhTask, error) {
	return lhScanRows(tx, "", true)
}

func lhScanRows(tx state.Tx, scope string, activeOnly bool) ([]lhTask, error) {
	var rows []lhTask
	err := visitLHTasks(tx, scope, func(t lhTask) error {
		if !activeOnly || t.active() {
			rows = append(rows, t)
		}
		return nil
	})
	return rows, err
}

func visitLHTasks(tx state.Tx, scope string, visit func(lhTask) error) error {
	return tx.EachPrefix(state.Meta, lhPrefix+scope, func(k string, b []byte) error {
		var t lhTask
		if json.Unmarshal(b, &t) != nil || t.key() != k {
			return fmt.Errorf("invalid Longhorn task record")
		}
		return visit(t)
	})
}

func (s *Server) lhBegin(r *http.Request, p *lhPlan, key string, in client.LonghornIntent, cmd client.LonghornCommand) (lhTask, error) {
	actor := s.principal(r).actor
	t := lhTask{ID: deskID(), Actor: actor, Scope: s.lhScope(actor, p.providerNamespace), Namespace: p.providerNamespace, Kind: key, Name: in.Name, UID: in.UID, Revision: in.Revision, Action: in.Action, Title: cmd.Title, Source: in.Name, SourceUID: in.UID, Intent: lhDigest([]any{key, in}), At: time.Now().UTC(), State: "Submitting", Reason: "Submission has not been acknowledged.", Expected: map[string]string{}, Flux: p.flux, Release: p.release, Identity: p.identity}
	if s.Desk == nil || s.Desk.path == "" {
		return t, kube.E(503, "Configure a persistent Cluster Desk database before changing Longhorn.")
	}
	dest := func(kind, name string) { t.Kind = kind; t.Name = name; t.UID = ""; t.Revision = "" }
	b := p.body
	switch in.Action {
	case "snapshotPurge":
		sample, err := t.purgeSample(p.longhornRequest)
		if err != nil {
			return t, storageError(err, "Could not verify the active engine before purge. Check engine access and volume attachment.")
		}
		if sample.running {
			return t, kube.E(409, "A purge is already in progress. Check engine progress.")
		}
		t.Purge = sample.lhPurge
	case "restore", "standby", "clone", "cloneSnapshot":
		dest("volumes", in.Values["name"])
		for _, k := range []string{"fromBackup", "dataSource"} {
			if v := b[k]; v != nil {
				t.Expected[k] = lhDigest(v)
			}
		}
	case "restoreSystem":
		dest("systemrestores", in.Values["name"])
	case "snapshotCRCreate":
		dest("snapshots", in.Values["name"])
	case "snapshotBackup":
		dest("backups", "")
		t.Locator = p.owner
	case "deploy":
		dest("engineimages", "")
		t.Locator = lhDigest(b["image"])
	case "backupBackingImageCreate":
		dest("backupbackingimages", "")
		t.Locator = in.Values["backupTargetName"]
	case "backupBackingImageRestore":
		dest("backingimages", p.owner)
	case "pvCreate":
		t.Locator = in.Values["pvName"]
	case "pvcCreate":
		t.Locator = in.Values["namespace"] + "/" + in.Values["pvcName"]
	case "attach":
		t.Locator = in.Values["hostId"]
	case "recurringJobAdd", "recurringJobDelete":
		t.Locator = "recurring-job.longhorn.io/" + in.Values["name"]
		if b["isGroup"] == true {
			t.Locator = "recurring-job-group.longhorn.io/" + in.Values["name"]
		}
	case "backupVolumeSync", "backupTargetSync":
		t.Locator = p.lastSync
	case "node", "disk", "addDisk", "removeDisk", "edit", "expand", "setting", "offlineReplicaRebuilding", "engineUpgrade", "backupTargetUpdate":
		if t.Disk = in.Values["disk"]; t.Disk != "" {
			b, _ = b["disks"].(map[string]any)[t.Disk].(map[string]any)
		}
		fallthrough
	default:
		if len(b) > 0 && (strings.HasPrefix(in.Action, "update") || p.apply != nil || in.Action == "expand" || in.Action == "setting" || in.Action == "offlineReplicaRebuilding" || in.Action == "engineUpgrade" || in.Action == "backupTargetUpdate") {
			for k, v := range b {
				if k == "name" {
					continue
				}
				if k == "replicaCount" {
					k = "numberOfReplicas"
				}
				if k == "size" || k == "snapshotMaxSize" || k == "replicaRebuildingBandwidthLimit" {
					q, _ := resource.ParseQuantity(fmt.Sprint(v))
					v = fmt.Sprint(q.Value())
				}
				t.Expected[k] = lhDigest(v)
			}
		}
	}
	err := s.Desk.db.Update(func(tx state.Tx) error {
		rows, e := lhRows(tx, t.Scope+"/")
		if e != nil {
			return e
		}
		retained := 0
		for _, old := range rows {
			if old.Intent == t.Intent && (old.active() || t.At.Sub(old.At) < storageReviewLife) {
				return kube.E(409, "This request was already submitted. Check Recent tasks before retrying.")
			}
			if !old.active() && retained >= 99 && t.At.Sub(old.At) > storageReviewLife {
				if e = tx.Delete(state.Meta, old.key()); e != nil {
					return e
				}
			} else {
				retained++
			}
		}
		if retained >= 512 {
			return kube.E(429, "Wait for pending Longhorn operations before submitting more.")
		}
		return storeLHTask(tx, t)
	})
	return t, err
}
func (s *Server) lhSave(t lhTask, previous lhTask) (lhTask, error) {
	winner := t
	err := s.Desk.db.Update(func(tx state.Tx) error {
		var old lhTask
		if json.Unmarshal(tx.Get(state.Meta, t.key()), &old) != nil || old.key() != t.key() {
			return fmt.Errorf("missing Longhorn task")
		}
		if old.State != previous.State || !old.Checked.Equal(previous.Checked) {
			winner = old
			return nil
		}
		return storeLHTask(tx, t)
	})
	return winner, err
}
func (s *Server) lhAck(t lhTask, name, commit string, err error) error {
	old := t
	if t.Action == "download" && err == http.ErrAbortHandler {
		t.State = "Failed"
		t.Reason = "Download interrupted. Discard the incomplete file and check the provider before retrying."
	} else if err != nil {
		t.State = "Unknown"
		t.Unconfirmed, t.Reason = true, lhMissingAck
	} else {
		t.State = "Pending"
		t.Reason = "Waiting for provider evidence."
		if t.Action == "generate" {
			t.Name = name
		}
		t.Commit = commit
		if t.Action == "download" {
			t.State = "Observed"
			t.Reason = "Transfer sent. Verify the downloaded file."
		}
	}
	if saved, e := s.lhSave(t, old); e != nil || saved.State != t.State {
		return kube.E(503, "Task receipt unavailable. Inspect Longhorn before retrying.")
	}
	return err
}

const lhUnavailable = "Unable to verify provider state. Check access and connectivity."

func (s *Server) lhHistory(r *http.Request, q longhornRequest, out *client.LonghornCollection) error {
	out.State = "available"
	if s.Desk == nil {
		return nil
	}
	scope := s.lhScope(s.principal(r).actor, q.providerNamespace)
	// Authorization has already run for each request. Followers wait only
	// for this scope, then read the committed journal under their own caller.
	done := make(chan struct{})
	flight, following := s.Desk.lhObserving.LoadOrStore(scope, done)
	if following {
		select {
		case <-r.Context().Done():
			return r.Context().Err()
		case <-flight.(chan struct{}):
		}
	} else {
		defer func() { s.Desk.lhObserving.Delete(scope); close(done) }()
	}
	var rows []lhTask
	if err := s.Desk.db.View(func(tx state.Tx) error { var e error; rows, e = lhRows(tx, scope+"/"); return e }); err != nil {
		return storeError(err)
	}
	budget := 8
	for _, t := range rows {
		// Back off failed reads while allowing immediate refresh after a provider change.
		retry := t.Reason != lhUnavailable || time.Since(t.Checked) >= 2*time.Second
		if !following && t.active() && budget > 0 && retry {
			budget--
			t = s.lhObserve(q, t)
		}
		name := t.Name
		if name == "" {
			name = t.Source
		}
		out.Items = append(out.Items, client.LonghornRecord{UID: t.ID, Name: name, Revision: t.Checked.Format(time.RFC3339Nano), Created: t.At.Format(time.RFC3339Nano), Fields: map[string]string{"title": t.Title, "action": t.Action, "state": t.State, "reason": t.Reason, "collection": t.Kind, "source": t.Source, "commit": t.Commit, "flux": t.Flux}})
	}
	return nil
}

// Observe with the operator's current role. No mutation, replay or retained
// credential is needed when the server or browser restarts.
func (s *Server) runLonghorn(ctx context.Context) {
	if s.Mode != "managed" && s.Mode != "local" {
		return
	}
	ticker := time.NewTimer(0)
	defer ticker.Stop()
	indexed := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ticker.Reset(15 * time.Second)
		}
		if !indexed {
			if err := s.Desk.db.Update(rebuildLHPending); err != nil {
				continue
			}
			indexed = true
		}
		var rows []lhTask
		if s.Desk.db.View(func(tx state.Tx) error { var e error; rows, e = lhPendingRows(tx); return e }) != nil {
			indexed = false
			continue
		}
		enabled := s.Cluster != nil && (s.Modules.Enabled("disks") || s.Modules.Enabled("workloads")) && os.Getenv("CLUSTERDESK_LONGHORN_MANAGER") == "true"
		for _, t := range rows {
			if ctx.Err() != nil {
				return
			}
			old := t
			if t.expire(time.Now().UTC()) {
				// Failed writes leave the pending marker in place for retry.
				_, _ = s.lhSave(t, old)
				continue
			}
			if !enabled || t.State != "Pending" || time.Since(t.Checked) < 10*time.Second || s.lhScope(t.Actor, t.Namespace) != t.Scope {
				continue
			}
			who := principal{actor: t.Actor}
			if s.Mode == "managed" {
				if s.Managed == nil {
					continue
				}
				who.role = s.Managed.roles[t.Actor]
				if s.Accounts != nil {
					who.role = s.Accounts.Role(t.Actor)
				}
			}
			c, cancel := context.WithTimeout(context.WithValue(ctx, principalKey{}, who), 10*time.Second)
			req, _ := http.NewRequestWithContext(c, "GET", "/api/v1/storage/longhorn-ops/tasks", nil)
			ns := os.Getenv("CLUSTERDESK_LONGHORN_NAMESPACE")
			if ns == "" {
				ns = "longhorn-system"
			}
			if ns == t.Namespace && s.sharedObservability(req) && s.storageClusterAdmin(req) {
				s.lhObserve(longhornRequest{ctx: c, c: kube.NewClients(s.Cluster.Base, s.Cluster.Client("")), providerNamespace: ns}, t)
			}
			cancel()
		}
	}
}
func (s *Server) lhObserve(q longhornRequest, t lhTask) lhTask {
	old := t
	now := time.Now().UTC()
	if !t.expire(now) {
		if t.State != "Pending" {
			return old
		}
		t.Checked = now
		t.State, t.Reason = t.inspect(q)
	}
	saved, err := s.lhSave(t, old)
	if err != nil {
		return old
	}
	return saved
}
func (t *lhTask) inspect(q longhornRequest) (string, string) {
	const waiting = "Waiting for the requested state."
	if t.Flux != "" && !t.fluxApplied(q) {
		return "Pending", "Waiting for Flux to report the reviewed Git revision."
	}
	res := longhornResource{t.Kind, lhCollections[t.Kind].kind}
	var obj *u.Unstructured
	if t.Name == "" {
		var matches []*u.Unstructured
		err := q.list(res, "", func(o *u.Unstructured) error {
			f := lhProject(t.Kind, o).Fields
			if t.Action == "deploy" && lhDigest(f["image"]) == t.Locator ||
				!o.GetCreationTimestamp().Time.Before(t.At.Truncate(time.Second)) && (t.Action == "snapshotBackup" && f["snapshotName"] == t.Source && f["volumeName"] == t.Locator || t.Action == "backupBackingImageCreate" && f["backingImage"] == t.Source && f["backupTargetName"] == t.Locator) {
				matches = append(matches, o)
			}
			return nil
		})
		if err != nil {
			return "Pending", lhUnavailable
		}
		if len(matches) > 1 {
			return "Unknown", "Multiple candidate resources. Inspect the provider."
		}
		if len(matches) == 0 {
			return "Pending", waiting
		}
		obj = matches[0]
		t.Name = obj.GetName()
	} else {
		api, e := q.resource(res, "get")
		if e != nil {
			return "Pending", lhUnavailable
		}
		obj, e = api.Get(q.ctx, t.Name, meta.GetOptions{})
		if kube.IsNotFound(e) {
			if t.Action == "delete" || t.Action == "replicaRemove" {
				return "Observed", "Resource no longer present."
			}
			return "Pending", waiting
		}
		if e != nil || !q.expected(obj, res) || obj.GetName() != t.Name {
			return "Pending", lhUnavailable
		}
	}
	if t.Flux != "" && t.Release == "" && lhFluxOwner(obj) != t.Flux {
		return "Unknown", "Flux ownership changed."
	}
	if t.UID != "" && t.UID != string(obj.GetUID()) {
		return "Replaced", "Resource identity changed. Inspect the replacement."
	}
	t.UID = string(obj.GetUID())
	if t.Action == "snapshotPurge" && obj.GetDeletionTimestamp() == nil {
		return t.inspectPurge(q)
	}
	if t.Action == "snapshotRevert" && obj.GetDeletionTimestamp() == nil {
		if gitFlag(obj.Object, "status", "children", "volume-head") && gitFlag(obj.Object, "status", "readyToUse") {
			return "Observed", "The volume head follows this snapshot. Verify the restored file before resuming writes."
		}
		return "Pending", "Waiting for the volume head to follow this snapshot."
	}
	if t.Action == "trimFilesystem" {
		return "Unknown", "The manager accepted the trim. Check filesystem usage in the workload."
	}
	if t.Revision == obj.GetResourceVersion() || obj.GetDeletionTimestamp() != nil {
		return "Pending", waiting
	}
	f := lhProject(t.Kind, obj).Fields
	if f["error"] != "" || slices.Contains([]string{"error", "failed", "faulted"}, strings.ToLower(f["state"])) || f["robustness"] == "faulted" && t.Action != "salvage" {
		return "Failed", "Longhorn reported an error. Inspect the resource and related events."
	}
	spec, _, _ := u.NestedMap(obj.Object, "spec")
	if t.Disk != "" {
		spec, _, _ = u.NestedMap(obj.Object, "spec", "disks", t.Disk)
	}
	if t.Action == "setting" {
		spec = obj.Object
	}
	for k, want := range t.Expected {
		v, ok := spec[k]
		// The manager accepts whole seconds as a string. Longhorn persists
		// a duration. Compare in the journal's original format, including
		// for requests recorded by earlier hosts.
		if t.Action == "backupTargetUpdate" && k == "pollInterval" {
			d, err := time.ParseDuration(fmt.Sprint(v))
			if err != nil || d%time.Second != 0 {
				return "Pending", waiting
			}
			v = strconv.FormatInt(int64(d/time.Second), 10)
		}
		if !ok || lhDigest(v) != want {
			return "Pending", waiting
		}
	}
	match := false
	switch t.Action {
	case "delete", "replicaRemove":
		return "Pending", "Waiting for removal."
	case "removeDisk":
		match = spec == nil
	case "standby":
		p := lhPlan{longhornRequest: q}
		if f["isStandby"] == "true" && p.synchronized(t.UID, t.Name, f["lastBackup"]) {
			return "Observed", "Active engine and replicas restored the latest known backup. Fence the original before activation."
		}
	case "restore":
		match = f["isStandby"] == "false" && f["restoreRequired"] == "false" && f["condition.Restore"] == "False" && (f["robustness"] == "healthy" || f["state"] == "detached")
		if match {
			return "Observed", "Provider state observed. Mount a separate claim and verify the original data marker."
		}
	case "clone", "cloneSnapshot":
		if f["cloneState"] == "failed" {
			return "Failed", "Clone failed. Inspect volume events."
		}
		match = f["cloneState"] == "completed"
	case "snapshotCRCreate":
		match = f["ownerUID"] == t.SourceUID && f["readyToUse"] == "true"
	case "snapshotBackup", "backupBackingImageCreate":
		match = f["state"] == "Completed"
	case "restoreSystem":
		match = f["systemBackup"] == t.Source && f["state"] == "Completed"
	case "activate":
		match = f["isStandby"] == "false" && f["Standby"] == "false" && f["restoreRequired"] == "false"
	case "expand", "cancelExpansion":
		match = f["expansionRequired"] == "false"
	case "setting":
		match = f["applied"] == "true"
	case "attach":
		match = f["state"] == "attached" && f["currentNodeID"] == t.Locator
	case "detach":
		match = f["state"] == "detached" && f["currentNodeID"] == ""
	case "updateReplicaCount":
		return t.inspectReplicaCount(q, obj)
	case "salvage":
		match = f["robustness"] == "healthy"
	case "pvCreate":
		match = f["pv"] == t.Locator
	case "pvcCreate":
		match = f["namespace"]+"/"+f["claim"] == t.Locator
	case "engineUpgrade":
		match = f["currentImage"] == f["image"]
	case "recurringJobAdd", "recurringJobDelete":
		match = (obj.GetLabels()[t.Locator] == "enabled") == (t.Action == "recurringJobAdd")
	case "backupTargetSync", "backupVolumeSync":
		match = f["lastSyncedAt"] != "" && f["lastSyncedAt"] != t.Locator
	case "generate":
		match = f["state"] == "ReadyForDownload"
	case "deploy":
		match = f["state"] == "deployed"
	case "upload", "backupBackingImageRestore":
		match = f["currentChecksum"] != "" && (f["checksum"] == "" || f["currentChecksum"] == f["checksum"])
	case "create":
		match = true
		switch t.Kind {
		case "systembackups":
			match = f["state"] == "Ready"
		case "backuptargets":
			match = f["available"] == "true"
		case "backingimages":
			match = f["currentChecksum"] != ""
		case "volumes":
			match = f["state"] == "detached" || f["state"] == "attached"
		}
	default:
		match = len(t.Expected) > 0
		if !match {
			return "Unknown", "Request accepted. Verify the outcome in the provider and workload."
		}
	}
	if match {
		return "Observed", "Requested provider state observed."
	}
	return "Pending", waiting
}

// A count change can be visible on the Volume long before Longhorn adds
// or retires copies. Require the same set on the active engine and in the
// replica inventory. Never use the configured count as evidence of health.
func (t *lhTask) inspectReplicaCount(q longhornRequest, volume *u.Unstructured) (string, string) {
	desired := longhornInt(volume.Object, "spec", "numberOfReplicas")
	if desired == nil || *desired < 1 || t.UID == "" || t.Expected["numberOfReplicas"] == "" {
		return "Pending", "Waiting for the requested replica count."
	}
	selector := labels.Set{longhornVolumeLabel: t.Name}.String()
	owned := func(kind string, item *u.Unstructured) bool {
		f := lhProject(kind, item).Fields
		return f["ownerUID"] == t.UID && f["ownerName"] == t.Name && f["volumeName"] == t.Name
	}
	running := map[string]bool{}
	total := 0
	err := q.list(longhornReplicas, selector, func(r *u.Unstructured) error {
		if !owned("replicas", r) {
			return nil
		}
		total++
		if r.GetDeletionTimestamp() == nil && gitFlag(r.Object, "spec", "active") &&
			longhornString(r.Object, "status", "currentState") == "running" &&
			longhornTime(longhornString(r.Object, "spec", "healthyAt")) != "" &&
			longhornString(r.Object, "spec", "failedAt") == "" {
			running[r.GetName()] = true
		}
		return nil
	})
	if err != nil {
		return "Pending", "Unable to verify the volume's replicas. Check access and connectivity."
	}
	if total != *desired || len(running) != *desired {
		return "Pending", fmt.Sprintf("Requested %d replicas. Found %d copies, %d healthy and running.", *desired, total, len(running))
	}
	engines := 0
	var modes map[string]string
	err = q.list(longhornResource{"engines", "Engine"}, selector, func(e *u.Unstructured) error {
		if !owned("engines", e) || !gitFlag(e.Object, "spec", "active") {
			return nil
		}
		engines++
		if e.GetDeletionTimestamp() == nil && longhornString(e.Object, "status", "currentState") == "running" {
			modes, _, _ = u.NestedStringMap(e.Object, "status", "replicaModeMap")
		}
		return nil
	})
	if err != nil || engines != 1 || len(modes) != *desired || longhornString(volume.Object, "status", "robustness") != "healthy" {
		return "Pending", "Waiting for a healthy volume and an active engine with the requested replica count."
	}
	for name := range running {
		if modes[name] != "RW" {
			return "Pending", "Waiting for all requested replicas to be read-write."
		}
	}
	return "Observed", "The active engine confirms the requested number of healthy read-write replicas."
}
