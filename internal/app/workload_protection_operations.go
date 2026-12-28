package app

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

const protectionPrefix = "workload-protection/v1/"
const protectionLimit = 256
const protectionRecoveryReserve = 24
const protectionHistoryAge = 30 * 24 * time.Hour
const protectionEvidenceAge = 7 * 24 * time.Hour

var protectionLock sync.Mutex
var protectionSchedules = map[string]time.Duration{"0 */6 * * *": 6 * time.Hour, "0 2 * * *": 24 * time.Hour, "0 2 * * 0": 7 * 24 * time.Hour}

type protectionRequest struct {
	Action               string `json:"action"`
	Name                 string `json:"name"`
	UID                  string `json:"uid"`
	RequestID            string `json:"requestId"`
	Repository           string `json:"repository,omitempty"`
	Schedule             string `json:"schedule,omitempty"`
	Point                string `json:"point,omitempty"`
	DestinationNamespace string `json:"destinationNamespace,omitempty"`
	DestinationName      string `json:"destinationName,omitempty"`
	StorageClass         string `json:"storageClass,omitempty"`
}
type protectionConfirmation struct {
	RequestID string `json:"requestId"`
	ReviewID  string `json:"reviewId"`
	Confirm   string `json:"confirm"`
}
type protectionItem struct {
	ID                   string     `json:"id"`
	Action               string     `json:"action"`
	State                string     `json:"state"`
	Detail               string     `json:"detail"`
	CreatedAt            time.Time  `json:"createdAt"`
	CompletedAt          *time.Time `json:"completedAt,omitempty"`
	Snapshot             string     `json:"snapshot,omitempty"`
	Checksum             string     `json:"checksum,omitempty"`
	DestinationNamespace string     `json:"destinationNamespace,omitempty"`
	DestinationName      string     `json:"destinationName,omitempty"`
	Claim                string     `json:"claim,omitempty"`
	SourceClaim          string     `json:"sourceClaim,omitempty"`
	StartupEligible      bool       `json:"startupEligible,omitempty"`
}
type protectionReview struct {
	Operation protectionItem `json:"operation"`
	ReviewID  string         `json:"reviewId"`
	Confirm   string         `json:"confirm"`
	ExpiresAt time.Time      `json:"expiresAt"`
	Changes   []string       `json:"changes"`
	Recovery  string         `json:"recovery"`
}
type protectionPolicy struct {
	State     string     `json:"state"`
	Schedule  string     `json:"schedule,omitempty"`
	LastRunAt *time.Time `json:"lastRunAt,omitempty"`
	Detail    string     `json:"detail"`
}
type protectionReport struct {
	Workload        *protectionRef   `json:"workload,omitempty"`
	Workloads       []protectionRef  `json:"workloads"`
	State           string           `json:"state"`
	ObservedAt      time.Time        `json:"observedAt"`
	Consistency     string           `json:"consistency,omitempty"`
	Covered         []protectionRef  `json:"covered"`
	Excluded        []protectionRef  `json:"excluded"`
	Warnings        []string         `json:"warnings"`
	BackupBlockers  []string         `json:"backupBlockers"`
	RestoreBlockers []string         `json:"restoreBlockers"`
	Writable        bool             `json:"writable"`
	Policy          protectionPolicy `json:"policy"`
	LatestBackup    *protectionItem  `json:"latestBackup,omitempty"`
	LatestTested    *protectionItem  `json:"latestTested,omitempty"`
	Operations      []protectionItem `json:"operations"`
}

type protectionRecord struct {
	Scope                                                                         applicationScope
	Request                                                                       protectionRequest
	Manifest                                                                      protectionManifest
	SourceGeneration                                                              int64
	ConfigRefs                                                                    []protectionRef
	Repository                                                                    protectionRef
	PlanDigest                                                                    string
	PointID, ReviewID, Confirm, DestinationUID, ClaimUID, TargetUID, TargetDigest string
	RehearsalPodUID                                                               string
	RestoredClaimOwner                                                            string
	ScheduleUID, ScheduleVersion, ScheduleOwner                                   string
	Created, Expires, Finished, PointAt                                           time.Time
	State, Detail                                                                 string
	Bytes                                                                         protectionBytes
}

func protectionScopeKey(scope applicationScope) string {
	return protectionPrefix + setupDigest([]string{scope.Cluster, scope.Namespace, scope.NamespaceUID}) + "/"
}
func protectionRecordKey(scope applicationScope, id string) string {
	return protectionScopeKey(scope) + id
}

func (rec protectionRecord) summary() protectionItem {
	v := protectionItem{ID: rec.Request.RequestID, Action: rec.Request.Action, State: rec.State, Detail: rec.Detail, CreatedAt: rec.Created, DestinationNamespace: rec.Request.DestinationNamespace, DestinationName: rec.Request.DestinationName}
	if rec.Request.Action == "restore" && rec.State == "complete" && rec.RehearsalPodUID == "" {
		v.State, v.Detail = "failed", "This rehearsal has no live Pod readiness receipt. Review a new rehearsal."
	}
	if v.State == "complete" && rec.Bytes.valid() {
		v.Snapshot, v.Checksum = rec.Bytes.Snapshot, rec.Bytes.Tree
	}
	if !rec.Finished.IsZero() {
		v.CompletedAt = &rec.Finished
	}
	if rec.ClaimUID != "" {
		v.Claim = rec.claimName()
	}
	if rec.Manifest.Claim != nil {
		v.SourceClaim = rec.Manifest.Claim.Name
	}
	v.StartupEligible = rec.Manifest.Pod != nil
	return v
}
func (rec protectionRecord) terminal() bool { return rec.State == "complete" || rec.State == "failed" }
func (rec *protectionRecord) finish(status, detail string) {
	rec.State, rec.Detail, rec.Finished = status, detail, protectionNow()
}

func protectionLoad(db state.Store, scope applicationScope, id string, own bool) (protectionRecord, error) {
	var rec protectionRecord
	if !configRolloutID(id) {
		return rec, kube.E(400, "Choose a valid protection operation ID.")
	}
	err := db.View(func(tx state.Tx) error {
		if json.Unmarshal(tx.Get(state.Meta, protectionRecordKey(scope, id)), &rec) != nil || rec.Request.RequestID != id || protectionScopeKey(rec.Scope) != protectionScopeKey(scope) || own && rec.Scope != scope {
			return kube.E(404, "No protection operation is available for this scope and account.")
		}
		return nil
	})
	return rec, configStoreError(err)
}

func protectionSave(db state.Store, rec protectionRecord, initial bool) error {
	return configStoreError(db.Update(func(tx state.Tx) error {
		key := protectionRecordKey(rec.Scope, rec.Request.RequestID)
		if initial {
			if tx.Get(state.Meta, key) != nil {
				return kube.E(409, "This request ID is in use. Check the original protection operation.")
			}
			if err := reserveProtectionReceipt(tx, rec, protectionNow()); err != nil {
				return err
			}
		}
		return putRecord(tx, state.Meta, key, rec)
	}))
}

// Keep every in-flight row, schedule owner and latest successful receipt of
// each type. A kept receipt retains its point ancestry for restore and audit.
// Additional completed rows are journal history; dropping one leaves the
// actual repository snapshot and any destination resources untouched.
func reserveProtectionReceipt(tx state.Tx, in protectionRecord, now time.Time) error {
	rows := map[string]protectionRecord{}
	latest := map[string]string{}
	keep := map[string]bool{}
	remove := []string{}
	retainPoint := func(rec protectionRecord) {
		if rec.PointID != "" {
			keep[protectionRecordKey(rec.Scope, rec.PointID)] = true
		}
	}
	if err := tx.EachPrefix(state.Meta, protectionPrefix, func(key string, b []byte) error {
		var rec protectionRecord
		if err := json.Unmarshal(b, &rec); err != nil {
			rows[key] = rec
			keep[key] = true
			return nil
		}
		if rec.State == "review" && !now.Before(rec.Expires) {
			remove = append(remove, key)
			return nil
		}
		rows[key] = rec
		retain := !rec.terminal() || rec.Request.Action == "schedule" && rec.State == "complete" || rec.ClaimUID != "" && rec.State == "failed" && now.Sub(rec.Finished) < protectionHistoryAge
		if retain {
			keep[key] = true
			retainPoint(rec)
		}
		if rec.State != "complete" || !rec.Bytes.valid() {
			return nil
		}
		kind := rec.Request.Action
		if kind == "scheduled-backup" {
			kind = "backup"
		}
		if kind != "backup" && kind != "verify" && kind != "restore" {
			return nil
		}
		group := protectionScopeKey(rec.Scope) + rec.Manifest.Workload.UID + "/" + kind
		old := latest[group]
		if old == "" || rec.Created.After(rows[old].Created) || rec.Created.Equal(rows[old].Created) && key > old {
			latest[group] = key
		}
		return nil
	}); err != nil {
		return err
	}
	retainPoint(in)
	for _, key := range latest {
		keep[key] = true
	}
	// Each step in the ancestry is a successful immutable operation. A bounded
	// walk also handles malformed legacy cycles without freeing referenced rows.
	for key := range keep {
		for current := key; current != ""; {
			rec, ok := rows[current]
			if !ok || rec.PointID == "" {
				break
			}
			next := protectionRecordKey(rec.Scope, rec.PointID)
			if keep[next] {
				break
			}
			keep[next] = true
			current = next
		}
	}
	limit := protectionLimit - protectionRecoveryReserve
	if in.Request.Action == "suspend" || in.Request.Action == "verify" || in.Request.Action == "restore" {
		limit = protectionLimit
	}
	evictable := []string{}
	count := len(rows)
	for key, rec := range rows {
		if keep[key] || !rec.terminal() {
			continue
		}
		if now.Sub(rec.Finished) > protectionHistoryAge {
			remove = append(remove, key)
			count--
			continue
		}
		evictable = append(evictable, key)
	}
	slices.SortFunc(evictable, func(a, b string) int { return rows[a].Finished.Compare(rows[b].Finished) })
	for _, key := range evictable {
		if count < limit {
			break
		}
		remove = append(remove, key)
		count--
	}
	if count >= limit {
		return kube.E(409, "Recovery evidence reached this installation's journal capacity. Preserve the outstanding operations and recovery points.")
	}
	for _, key := range remove {
		if err := tx.Delete(state.Meta, key); err != nil {
			return err
		}
	}
	return nil
}

func protectionRecords(db state.Store, scope applicationScope, uid string) ([]protectionRecord, error) {
	rows := []protectionRecord{}
	err := db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, protectionScopeKey(scope), func(_ string, b []byte) error {
			var rec protectionRecord
			if json.Unmarshal(b, &rec) == nil && (uid == "" || rec.Manifest.Workload.UID == uid) && rec.State != "review" {
				rows = append(rows, rec)
			}
			return nil
		})
	})
	slices.SortFunc(rows, func(a, b protectionRecord) int { return b.Created.Compare(a.Created) })
	return rows, configStoreError(err)
}

func protectionClaimUID(c *protectionClaim) string {
	if c == nil {
		return ""
	}
	return c.UID
}

func (s *Server) verifiedProtection(namespaceUID, workloadUID, claimUID string, workloadGeneration int64) bool {
	if s.Desk == nil || s.Desk.db == nil || s.Cluster == nil || namespaceUID == "" || workloadUID == "" || claimUID == "" || workloadGeneration <= 0 {
		return false
	}
	now := protectionNow()
	found := false
	err := s.Desk.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, protectionPrefix, func(_ string, b []byte) error {
			var rec protectionRecord
			if json.Unmarshal(b, &rec) == nil && rec.Scope.Cluster == s.Cluster.Base && rec.Scope.NamespaceUID == namespaceUID && rec.Manifest.Workload.UID == workloadUID &&
				rec.Manifest.Claim != nil && rec.Manifest.Claim.UID == claimUID && rec.Request.Action == "restore" && rec.State == "complete" && rec.Bytes.valid() && rec.RehearsalPodUID != "" &&
				rec.SourceGeneration == workloadGeneration && !rec.PointAt.IsZero() && !rec.PointAt.After(rec.Finished) && now.Sub(rec.PointAt) <= protectionEvidenceAge &&
				!rec.Finished.After(now) && now.Sub(rec.Finished) <= protectionEvidenceAge {
				found = true
			}
			return nil
		})
	})
	return err == nil && found
}

func (rec protectionRecord) isBackupPoint() bool {
	return rec.State == "complete" && rec.Bytes.valid() && (rec.Request.Action == "backup" || rec.Request.Action == "scheduled-backup")
}

func (s *Server) workloadProtection(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	k := kube.NewClients(s.Cluster.Base, h)
	scope, err := s.protectionScope(r, k, r.PathValue("ns"))
	if err != nil {
		return err
	}
	name, uid := r.URL.Query().Get("name"), r.URL.Query().Get("uid")
	out := protectionReport{Workloads: []protectionRef{}, State: "unknown", ObservedAt: protectionNow(), Covered: []protectionRef{}, Excluded: []protectionRef{}, Warnings: []string{}, BackupBlockers: []string{}, RestoreBlockers: []string{}, Operations: []protectionItem{}, Writable: s.protectionCanWrite(r), Policy: protectionPolicy{State: "unknown", Detail: "Schedule status unavailable."}}
	if name == "" && uid == "" {
		a, err := k.AppsV1()
		if err != nil {
			return err
		}
		list, err := a.Deployments(scope.Namespace).List(r.Context(), meta.ListOptions{Limit: 100})
		if err != nil {
			return rolloutReadError(err, "Deployment directory unavailable.")
		}
		if list.Continue != "" {
			out.Warnings = append(out.Warnings, "Showing the first 100 Deployments. Open a Deployment for detailed coverage.")
		}
		for _, d := range list.Items {
			if rolloutIdentity(&d, scope.Namespace, "") && d.DeletionTimestamp == nil {
				out.Workloads = append(out.Workloads, protectionRef{Kind: "Deployment", Name: d.Name, UID: string(d.UID), Version: d.ResourceVersion, State: "unknown", Detail: "Open Recovery to check coverage for this Deployment."})
			}
		}
		// Absence is meaningful only with a complete namespace inventory.
		if out.Writable && list.Continue == "" {
			rows, err := protectionRecords(s.Desk.db, scope, "")
			if err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, d := range list.Items {
				seen[d.Name] = true
			}
			for _, rec := range rows {
				ref := rec.Manifest.Workload
				if rec.Scope != scope || !rec.isBackupPoint() || seen[ref.Name] {
					continue
				}
				ref.State, ref.Detail = "archived", "Deployment removed. Only private recovery is available."
				out.Workloads = append(out.Workloads, ref)
				seen[ref.Name] = true
			}
		}
		output(w, 200, out)
		return nil
	}
	plan, err := resolveProtection(r.Context(), k, scope, name, uid)
	if resourceMissing(err) && out.Writable {
		rows, loadErr := protectionRecords(s.Desk.db, scope, uid)
		if loadErr != nil {
			return loadErr
		}
		for _, rec := range rows {
			if rec.Scope != scope || rec.Manifest.Workload.Name != name {
				continue
			}
			if rec.DestinationUID != "" {
				if e := s.authorizeProtectionDestination(r, k, rec); e != nil {
					continue
				}
			}
			item := rec.summary()
			if rec.isBackupPoint() && out.LatestBackup == nil {
				ref := rec.Manifest.Workload
				ref.State = "archived"
				out.Workload = &ref
				out.Consistency = rec.Manifest.Consistency
				out.LatestBackup = &item
			}
			if len(out.Operations) < 24 {
				out.Operations = append(out.Operations, item)
			}
		}
		if out.LatestBackup != nil {
			out.BackupBlockers = append(out.BackupBlockers, "The original Deployment is gone. Verify a retained point in a separate namespace.")
			output(w, 200, out)
			return nil
		}
	}
	if err != nil {
		return err
	}
	out.Workload = &plan.Manifest.Workload
	out.State = plan.state()
	out.Consistency = plan.Manifest.Consistency
	out.Covered, out.Excluded, out.Warnings = plan.Covered, plan.Excluded, plan.Warnings
	out.BackupBlockers, out.RestoreBlockers = plan.BackupBlockers, plan.RestoreBlockers
	view := protectionRecord{Scope: scope, Manifest: plan.Manifest}
	cron, err := view.readCron(r.Context(), k)
	if protectionMissing(err) {
		out.Policy = protectionPolicy{State: "none", Detail: "No backup schedule is configured."}
	}
	if err == nil {
		if _, ownerErr := s.ownedProtectionSchedule(scope, cron); ownerErr == nil {
			out.Policy = protectionPolicyState(cron, out.ObservedAt)
		} else {
			out.Warnings = append(out.Warnings, "An existing CronJob occupies the schedule name. Its ownership cannot be confirmed.")
		}
	}
	if err != nil && !protectionMissing(err) {
		out.Warnings = append(out.Warnings, "The backup schedule cannot be read.")
	}
	currentBackup := false
	if s.Desk != nil && s.Desk.db != nil {
		if cron != nil && out.Policy.State != "unknown" && protectionLock.TryLock() {
			err := s.observeScheduled(r.Context(), k, scope, cron)
			protectionLock.Unlock()
			if err != nil {
				out.Warnings = append(out.Warnings, "Recent scheduled Jobs could not be recorded.")
			}
		}
		rows, err := protectionRecords(s.Desk.db, scope, uid)
		if err != nil {
			return err
		}
		for _, rec := range rows {
			if rec.DestinationUID != "" {
				if _, err := s.operationsAccess(r, rec.Request.DestinationNamespace); err != nil {
					continue
				}
			}
			item := rec.summary()
			if item.State == "complete" && rec.Bytes.valid() {
				switch rec.Request.Action {
				case "backup", "scheduled-backup":
					if rec.SourceGeneration == plan.Generation && protectionClaimUID(rec.Manifest.Claim) == protectionClaimUID(plan.Manifest.Claim) {
						currentBackup = true
					}
					if out.LatestBackup == nil || item.CompletedAt.After(*out.LatestBackup.CompletedAt) {
						out.LatestBackup = &item
					}
				case "restore":
					if out.LatestTested == nil || item.CompletedAt.After(*out.LatestTested.CompletedAt) {
						out.LatestTested = &item
					}
				}
			}
			if len(out.Operations) < 24 && (rec.terminal() || rec.Scope == scope) {
				out.Operations = append(out.Operations, item)
			}
		}
	}
	if currentBackup && out.State == "unprotected" {
		out.State = "protected"
	} else if out.LatestBackup != nil && !currentBackup {
		out.Warnings = append(out.Warnings, "Earlier recovery points are retained. The current Deployment revision or claim needs a new backup.")
	}
	output(w, 200, out)
	return nil
}

func (rec protectionRecord) readCron(ctx context.Context, k *kube.Clients) (*batch.CronJob, error) {
	b, err := k.BatchV1()
	if err != nil {
		return nil, err
	}
	return b.CronJobs(rec.Scope.Namespace).Get(ctx, rec.resourceName(), meta.GetOptions{})
}

func protectionPolicyState(cron *batch.CronJob, now time.Time) protectionPolicy {
	p := protectionPolicy{State: "active", Schedule: cron.Spec.Schedule, Detail: "UTC schedule. Repository retention stays with its owner."}
	last := cron.CreationTimestamp.Time
	if cron.Status.LastScheduleTime != nil {
		last = cron.Status.LastScheduleTime.Time
		p.LastRunAt = &last
	}
	switch {
	case ptr.Deref(cron.Spec.Suspend, false):
		p.State, p.Detail = "suspended", "Future Jobs are suspended. Existing Jobs and recovery points are retained."
	case protectionSchedules[cron.Spec.Schedule] != 0 && now.Sub(last) > protectionSchedules[cron.Spec.Schedule]+10*time.Minute:
		p.State, p.Detail = "missed", "The schedule missed an expected run. Check identity, ordering and controller health."
	}
	return p
}

// Recover a retained point after deletion of the source Deployment. Only a
// definite 404 qualifies. The original namespace, caller and the destination
// permissions must still be available. A new object at the name is a conflict.
func (s *Server) protectionActionPlan(ctx context.Context, k *kube.Clients, scope applicationScope, in protectionRequest) (protectionPlan, error) {
	p, err := resolveProtection(ctx, k, scope, in.Name, in.UID)
	if !resourceMissing(err) || (in.Action != "verify" && in.Action != "restore") || !configRolloutID(in.Point) {
		return p, err
	}
	point, loadErr := protectionLoad(s.Desk.db, scope, in.Point, true)
	if loadErr != nil {
		return protectionPlan{}, loadErr
	}
	if point.State != "complete" || !point.Bytes.valid() || point.Manifest.NamespaceUID != scope.NamespaceUID || point.Manifest.Workload.Name != in.Name || point.Manifest.Workload.UID != in.UID {
		return protectionPlan{}, err
	}
	// Bind absence into the plan digest so a change during review fails closed.
	return protectionPlan{Manifest: point.Manifest, Generation: point.SourceGeneration, Unknown: true, Warnings: []string{"The source Deployment is absent. Recovering the archived revision only."}}, nil
}

func (s *Server) reviewProtection(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.protectionCanWrite(r) {
		return kube.E(403, "Workload protection writes require an enabled installation, durable storage and administrative access.")
	}
	var in protectionRequest
	if err := decodeLimit(w, r, &in, 4096); err != nil {
		return err
	}
	if !configRolloutID(in.RequestID) || !slices.Contains([]string{"backup", "schedule", "suspend", "verify", "restore"}, in.Action) {
		return kube.E(400, "Choose a protection action and a unique request ID.")
	}
	k := kube.NewClients(s.Cluster.Base, h)
	scope, err := s.protectionScope(r, k, r.PathValue("ns"))
	if err != nil {
		return err
	}
	p, err := s.protectionActionPlan(r.Context(), k, scope, in)
	if err != nil {
		return err
	}
	now := protectionNow()
	rec := protectionRecord{Scope: scope, Request: in, Manifest: p.Manifest, SourceGeneration: p.Generation, PlanDigest: protectionPlanDigest(p), ReviewID: deskID() + deskID(), Confirm: in.Name, Created: now, Expires: now.Add(5 * time.Minute), State: "review"}
	for _, ref := range p.Covered {
		if ref.Kind == "ConfigMap" {
			rec.ConfigRefs = append(rec.ConfigRefs, ref)
		}
	}
	if (in.Action == "schedule" || in.Action == "backup") && !p.backupReady() {
		return kube.E(409, "The protection inventory has unresolved coverage or ownership blockers.")
	}
	changes, err := s.prepareProtection(r, h, k, &rec)
	if err != nil {
		return err
	}
	if p.Unknown && (in.Action == "restore" || in.Action == "verify") {
		changes = append(slices.Clone(p.Warnings), changes...)
	}
	if err := s.executeProtection(r.Context(), k, &rec, true); err != nil {
		return err
	}
	if err := protectionSave(s.Desk.db, rec, true); err != nil {
		return err
	}
	output(w, 200, protectionReview{Operation: rec.summary(), ReviewID: rec.ReviewID, Confirm: rec.Confirm, ExpiresAt: rec.Expires, Changes: changes, Recovery: "Keep the repository and recovery points. Inspect retained claims and Jobs before removing only rehearsal resources."})
	return nil
}

func (s *Server) prepareProtection(r *http.Request, h *http.Client, k *kube.Clients, rec *protectionRecord) ([]string, error) {
	ctx, in := r.Context(), rec.Request
	if len(in.Point) > 64 || len(in.Repository) > 63 || len(in.Schedule) > 24 {
		return nil, kube.E(400, "Check the repository, schedule and recovery point.")
	}
	switch in.Action {
	case "backup", "schedule", "suspend":
		if in.Point != "" || in.DestinationNamespace != "" || in.DestinationName != "" || in.StorageClass != "" || in.Action != "schedule" && in.Schedule != "" || in.Action == "suspend" && in.Repository != "" {
			return nil, kube.E(400, "Remove settings unrelated to this action.")
		}
		cron, err := rec.readCron(ctx, k)
		if err != nil && !protectionMissing(err) {
			return nil, protectionAPIError(err, "Protection CronJob")
		}
		if err == nil {
			old, err := s.ownedProtectionSchedule(rec.Scope, cron)
			if err != nil {
				return nil, err
			}
			rec.ScheduleUID, rec.ScheduleVersion, rec.ScheduleOwner = string(cron.UID), cron.ResourceVersion, old.ReviewID
			if in.Action == "schedule" {
				return nil, kube.E(409, "A schedule already uses this name. Suspend it and have its owner remove the CronJob before configuring a new one.")
			}
			if in.Action == "backup" && (!ptr.Deref(cron.Spec.Suspend, false) || len(cron.Status.Active) > 0) {
				return nil, kube.E(409, "Suspend the schedule and wait for its active Job before starting an on-demand backup.")
			}
		} else if in.Action == "suspend" {
			return nil, kube.E(409, "There is no owned schedule to suspend.")
		}
		if in.Action == "suspend" {
			return []string{"Suspend future Jobs for " + rec.Scope.Namespace + "/" + in.Name, "Keep any in-flight Job and all repository data."}, nil
		}
		rec.Repository, err = protectionRepo(r, h, s.Cluster.Base, rec.Scope.Namespace, in.Repository)
		if err != nil {
			return nil, err
		}
		if in.Action == "schedule" {
			if protectionSchedules[in.Schedule] == 0 {
				return nil, kube.E(400, "Choose a supported UTC schedule.")
			}
			return []string{"Create one CronJob with overlapping scheduled Jobs forbidden.", "Retain all repository recovery points. Repository deletion stays with its owner."}, nil
		}
		return []string{"Create one backup Job with a read-only source mount and the approved repository Secret.", "Archive a live copy. Verify a fresh restore before depending on it."}, nil
	case "verify", "restore":
		if in.Schedule != "" || !configRolloutID(in.Point) || !kube.Label(in.DestinationName) || len(in.DestinationName) > 43 || in.DestinationNamespace == rec.Scope.Namespace {
			return nil, kube.E(400, "Choose a recovery point and a new name in a separate rehearsal namespace.")
		}
		dest, err := s.protectionScope(r, k, in.DestinationNamespace)
		if err != nil {
			return nil, err
		}
		rec.DestinationUID = dest.NamespaceUID
		point, err := protectionLoad(s.Desk.db, rec.Scope, in.Point, false)
		if err != nil {
			return nil, err
		}
		if point.State != "complete" || !point.Bytes.valid() || point.Manifest.Workload.UID != in.UID {
			return nil, kube.E(409, "Choose a completed recovery point for this Deployment.")
		}
		rec.Bytes, rec.Manifest, rec.PointID, rec.SourceGeneration = point.Bytes, point.Manifest, in.Point, point.SourceGeneration
		rec.PointAt = point.PointAt
		switch in.Action {
		case "verify":
			if point.Request.Action != "backup" && point.Request.Action != "scheduled-backup" {
				return nil, kube.E(409, "Choose a completed backup to verify.")
			}
			rec.PointAt = point.Created
			if rec.Manifest.Claim != nil && !kube.Name(in.StorageClass) || rec.Manifest.Claim == nil && in.StorageClass != "" {
				return nil, kube.E(400, "Choose a storage class only for a backup that contains a claim.")
			}
			rec.Repository, err = protectionRepo(r, h, s.Cluster.Base, in.DestinationNamespace, in.Repository)
			if err != nil {
				return nil, err
			}
			rec.Confirm = rec.restoreSummary()
			return []string{"Restore the exact snapshot into fresh storage in " + rec.Confirm + " and verify the archived bytes.", "Keep the source Deployment and its claim in place. Application startup requires a separate review."}, nil
		default:
			if in.Repository != "" || in.StorageClass != "" || point.Request.Action != "verify" || point.DestinationUID != dest.NamespaceUID || point.Request.DestinationName != in.DestinationName || point.Request.DestinationNamespace != in.DestinationNamespace {
				return nil, kube.E(409, "Choose a verified fresh restore in this exact destination.")
			}
			if rec.Manifest.Pod == nil {
				return nil, kube.E(409, "The archived manifest does not meet the private startup profile.")
			}
			if err := rec.validateRestoredClaim(ctx, k, point); err != nil {
				return nil, err
			}
			rec.ClaimUID = point.ClaimUID
			rec.RestoredClaimOwner = point.ReviewID
			rec.Confirm = rec.restoreSummary()
			return []string{"Start one replica in " + rec.Confirm + " on the verified fresh claim.", "Apply a deny-all NetworkPolicy and observe the application's HTTP readiness endpoint. No Service is created."}, nil
		}
	}
	return nil, kube.E(400, "Invalid action.")
}

func (s *Server) ownedProtectionSchedule(scope applicationScope, cron *batch.CronJob) (protectionRecord, error) {
	if s.Desk == nil || s.Desk.db == nil {
		return protectionRecord{}, kube.E(409, "Schedule ownership is unconfirmed.")
	}
	rows, err := protectionRecords(s.Desk.db, scope, "")
	if err != nil {
		return protectionRecord{}, err
	}
	for _, x := range rows {
		if x.Request.Action == "schedule" && x.owns(cron, scope.Namespace, x.resourceName()) {
			return x, nil
		}
	}
	return protectionRecord{}, kube.E(409, "The CronJob does not belong to a recorded workload protection schedule.")
}

func (s *Server) executeProtection(ctx context.Context, k *kube.Clients, rec *protectionRecord, dry bool) error {
	switch rec.Request.Action {
	case "backup":
		return rec.createWorker(ctx, k, "backup", dry)
	case "verify":
		ns := rec.Request.DestinationNamespace
		c, err := k.CoreV1()
		if err != nil {
			return err
		}
		n, err := c.Namespaces().Get(ctx, ns, meta.GetOptions{})
		if err != nil {
			return protectionAPIError(err, "Rehearsal namespace")
		}
		if n.Name != ns || string(n.UID) != rec.DestinationUID || n.DeletionTimestamp != nil || n.Labels[protectionRehearsal] != "true" {
			return kube.E(409, "Choose a separate namespace approved for rehearsals.")
		}
		a, err := k.AppsV1()
		if err != nil {
			return err
		}
		if _, err := a.Deployments(ns).Get(ctx, rec.Request.DestinationName, meta.GetOptions{}); err == nil {
			return kube.E(409, "The rehearsal Deployment name is already occupied.")
		} else if !protectionMissing(err) {
			return protectionAPIError(err, "Rehearsal Deployment")
		}
		if err := rec.createClaim(ctx, k, dry); err != nil {
			return err
		}
		if !dry {
			if err := protectionSave(s.Desk.db, *rec, false); err != nil {
				return err
			}
		}
		return rec.createWorker(ctx, k, "verify", dry)
	case "restore":
		point, err := protectionLoad(s.Desk.db, rec.Scope, rec.PointID, false)
		if err != nil {
			return err
		}
		if err := rec.validateRestoredClaim(ctx, k, point); err != nil {
			return err
		}
		return rec.startPrivate(ctx, k, dry)
	case "schedule":
		c, err := k.CoreV1()
		if err != nil {
			return err
		}
		account, err := c.ServiceAccounts(rec.Scope.Namespace).Get(ctx, protectionReader, meta.GetOptions{})
		if err != nil {
			return protectionAPIError(err, "Schedule worker ServiceAccount")
		}
		if !rolloutIdentity(account, rec.Scope.Namespace, protectionReader) || account.DeletionTimestamp != nil {
			return kube.E(409, "The schedule worker ServiceAccount changed.")
		}
		b, err := k.BatchV1()
		if err != nil {
			return err
		}
		api := b.CronJobs(rec.Scope.Namespace)
		want := rec.cron()
		got, err := protectionCreate(want, *rec, dry, func() (*batch.CronJob, error) { return api.Get(ctx, want.Name, meta.GetOptions{}) }, func(v *batch.CronJob, o meta.CreateOptions) (*batch.CronJob, error) { return api.Create(ctx, v, o) })
		if err != nil {
			return err
		}
		if !sameProtectionWorker(want.Spec.JobTemplate.Spec.Template.Spec, got.Spec.JobTemplate.Spec.Template.Spec) || want.Spec.Schedule != got.Spec.Schedule || ptr.Deref(got.Spec.Suspend, true) || got.Spec.ConcurrencyPolicy != batch.ForbidConcurrent || ptr.Deref(got.Spec.TimeZone, "") != "Etc/UTC" {
			return kube.E(409, "CronJob admission changed the reviewed schedule or worker.")
		}
		return nil
	case "suspend":
		cron, err := rec.readCron(ctx, k)
		if err != nil {
			return protectionAPIError(err, "Protection schedule")
		}
		if !rolloutIdentity(cron, rec.Scope.Namespace, rec.resourceName()) || string(cron.UID) != rec.ScheduleUID || cron.ResourceVersion != rec.ScheduleVersion || cron.Annotations[protectionMarker] != rec.ScheduleOwner {
			return kube.E(409, "The protection schedule changed. Review the live schedule again.")
		}
		patch, _ := json.Marshal([]map[string]any{
			{"op": "test", "path": "/metadata/uid", "value": rec.ScheduleUID},
			{"op": "test", "path": "/metadata/resourceVersion", "value": rec.ScheduleVersion},
			{"op": "add", "path": "/spec/suspend", "value": true},
		})
		b, err := k.BatchV1()
		if err != nil {
			return err
		}
		options := meta.PatchOptions{FieldManager: protectionManager}
		if dry {
			options.DryRun = []string{meta.DryRunAll}
		}
		if _, err := b.CronJobs(rec.Scope.Namespace).Patch(ctx, cron.Name, types.JSONPatchType, patch, options); err != nil {
			return protectionAPIError(err, "Protection schedule")
		}
		return nil
	}
	return kube.E(400, "Invalid workload protection action.")
}

func (s *Server) applyProtection(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-ClusterDesk-Request") != "1" || !s.protectionCanWrite(r) {
		return kube.E(403, "Workload protection writes are unavailable.")
	}
	if !protectionLock.TryLock() {
		return kube.E(409, "Another protection operation is submitting. Check the original receipt before retrying.")
	}
	defer protectionLock.Unlock()
	var in protectionConfirmation
	if err := decodeLimit(w, r, &in, 2048); err != nil {
		return err
	}
	k := kube.NewClients(s.Cluster.Base, h)
	scope, err := s.protectionScope(r, k, r.PathValue("ns"))
	if err != nil {
		return err
	}
	rec, err := protectionLoad(s.Desk.db, scope, in.RequestID, true)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(in.ReviewID), []byte(rec.ReviewID)) != 1 || rec.Confirm != in.Confirm {
		return kube.E(409, "Confirm the exact reviewed protection target.")
	}
	if err := s.authorizeProtectionDestination(r, k, rec); err != nil {
		return err
	}
	if rec.State != "review" {
		rec.observeProtection(r.Context(), k)
		if rec.State != "submitting" {
			if err := protectionSave(s.Desk.db, rec, false); err != nil {
				return err
			}
			output(w, 200, rec.summary())
			return nil
		}
	}
	if !protectionNow().Before(rec.Expires) {
		return kube.E(409, "The protection review expired. Inspect any resources from the original request before opening another review.")
	}
	p, err := s.protectionActionPlan(r.Context(), k, scope, rec.Request)
	if err != nil {
		return err
	}
	if protectionPlanDigest(p) != rec.PlanDigest {
		return kube.E(409, "The source or a reviewed binding changed. Review the current inventory again.")
	}
	repoNS := scope.Namespace
	if rec.Request.Action == "verify" {
		repoNS = rec.Request.DestinationNamespace
	}
	if rec.Repository.Name != "" {
		repo, err := protectionRepo(r, h, s.Cluster.Base, repoNS, rec.Repository.Name)
		if err != nil {
			return err
		}
		if repo != rec.Repository {
			return kube.E(409, "The repository Secret changed. Review the current repository again.")
		}
	}
	if rec.Request.Action == "backup" || rec.Request.Action == "schedule" {
		if err := s.ensureProtectionIdle(r.Context(), k, rec); err != nil {
			return err
		}
	}
	if rec.State == "review" {
		if err := s.executeProtection(r.Context(), k, &rec, true); err != nil {
			return err
		}
	}
	rec.State, rec.Detail = "submitting", "Submission outcome is pending. Check this receipt before retrying."
	if err := protectionSave(s.Desk.db, rec, false); err != nil {
		return err
	}
	if err := s.executeProtection(r.Context(), k, &rec, false); err != nil {
		rec.observeProtection(r.Context(), k)
		if err := protectionSave(s.Desk.db, rec, false); err != nil {
			return err
		}
		return err
	}
	switch rec.Request.Action {
	case "schedule":
		rec.finish("complete", "Schedule created. Scheduled Jobs keep their recovery points in the repository.")
	case "suspend":
		rec.finish("complete", "Future runs suspended. Existing Jobs and repository data are retained.")
	case "restore":
		rec.State, rec.Detail = "running", "Waiting for the private Deployment to pass HTTP readiness."
	default:
		rec.State, rec.Detail = "running", "Waiting for the protection Job to report its result."
	}
	if err := protectionSave(s.Desk.db, rec, false); err != nil {
		return err
	}
	created(w, rec.Request.Name)
	output(w, 200, rec.summary())
	return nil
}

func (s *Server) ensureProtectionIdle(ctx context.Context, k *kube.Clients, rec protectionRecord) error {
	c, err := rec.readCron(ctx, k)
	if err == nil {
		if rec.Request.Action == "schedule" || !ptr.Deref(c.Spec.Suspend, false) || len(c.Status.Active) > 0 || string(c.UID) != rec.ScheduleUID || c.ResourceVersion != rec.ScheduleVersion {
			return kube.E(409, "A schedule changed or can still run for this source.")
		}
	} else if !protectionMissing(err) || rec.ScheduleUID != "" {
		return kube.E(409, "The reviewed schedule state cannot be confirmed.")
	}
	rows, err := protectionRecords(s.Desk.db, rec.Scope, rec.Request.UID)
	if err != nil {
		return err
	}
	for _, other := range rows {
		if other.Request.RequestID != rec.Request.RequestID && (other.Request.Action == "backup" || other.Request.Action == "schedule") && !other.terminal() {
			other.observeProtection(ctx, k)
			if err := protectionSave(s.Desk.db, other, false); err != nil {
				return err
			}
			if !other.terminal() {
				return kube.E(409, "Another backup submission is still active or unknown. Check its receipt.")
			}
		}
	}
	b, err := k.BatchV1()
	if err != nil {
		return err
	}
	jobs, err := b.Jobs(rec.Scope.Namespace).List(ctx, meta.ListOptions{LabelSelector: protectionLabel + "=" + rec.resourceName(), Limit: 100})
	if err != nil || jobs.Continue != "" {
		return kube.E(409, "Cannot confirm that no other backup worker is active.")
	}
	for _, job := range jobs.Items {
		if protectionJobState(job) == "running" {
			return kube.E(409, "A backup Job is still active or pending.")
		}
	}
	return nil
}

func (s *Server) authorizeProtectionDestination(r *http.Request, k *kube.Clients, rec protectionRecord) error {
	if rec.DestinationUID == "" {
		return nil
	}
	scope, err := s.protectionScope(r, k, rec.Request.DestinationNamespace)
	if err != nil {
		return err
	}
	if scope.NamespaceUID != rec.DestinationUID {
		return kube.E(409, "The reviewed rehearsal namespace was replaced.")
	}
	return nil
}

func (s *Server) protectionOperation(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	k := kube.NewClients(s.Cluster.Base, h)
	scope, err := s.protectionScope(r, k, r.PathValue("ns"))
	if err != nil {
		return err
	}
	if s.Desk == nil || s.Desk.db == nil {
		return kube.E(503, "The recovery journal is unavailable.")
	}
	rec, err := protectionLoad(s.Desk.db, scope, r.PathValue("id"), true)
	if err != nil {
		return err
	}
	if err := s.authorizeProtectionDestination(r, k, rec); err != nil {
		return err
	}
	if rec.State != "review" && !rec.terminal() && protectionLock.TryLock() {
		defer protectionLock.Unlock()
		rec, err = protectionLoad(s.Desk.db, scope, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		rec.observeProtection(r.Context(), k)
		if err := protectionSave(s.Desk.db, rec, false); err != nil {
			return err
		}
	}
	output(w, 200, rec.summary())
	return nil
}

func protectionJobState(job batch.Job) string {
	for _, c := range job.Status.Conditions {
		if c.Status == core.ConditionTrue {
			if c.Type == batch.JobFailed {
				return "failed"
			}
			if c.Type == batch.JobComplete {
				return "complete"
			}
		}
	}
	return "running"
}

func protectionJobReceipt(ctx context.Context, k *kube.Clients, job batch.Job) (protectionBytes, bool) {
	c, err := k.CoreV1()
	if err != nil {
		return protectionBytes{}, false
	}
	pods, err := c.Pods(job.Namespace).List(ctx, meta.ListOptions{LabelSelector: batch.ControllerUidLabel + "=" + string(job.UID), Limit: 8})
	if err != nil || pods.Continue != "" {
		return protectionBytes{}, false
	}
	var out protectionBytes
	count := 0
	for _, p := range pods.Items {
		owner := meta.GetControllerOf(&p)
		if !rolloutIdentity(&p, job.Namespace, "") || owner == nil || owner.APIVersion != "batch/v1" || owner.Kind != "Job" || owner.Name != job.Name || owner.UID != job.UID || p.Status.Phase != core.PodSucceeded {
			continue
		}
		for _, cs := range p.Status.ContainerStatuses {
			if term := cs.State.Terminated; cs.Name == "protection" && term != nil && term.ExitCode == 0 && len(term.Message) <= 256 {
				if json.Unmarshal([]byte(term.Message), &out) != nil || !out.valid() {
					return protectionBytes{}, false
				}
				count++
			}
		}
	}
	return out, count == 1
}

func (rec *protectionRecord) observeProtection(ctx context.Context, k *kube.Clients) {
	if rec.terminal() || rec.State == "review" {
		return
	}
	switch rec.Request.Action {
	case "schedule", "suspend":
		cron, err := rec.readCron(ctx, k)
		if err != nil {
			return
		}
		if rec.Request.Action == "schedule" && rec.owns(cron, rec.Scope.Namespace, rec.resourceName()) && sameProtectionWorker(rec.cron().Spec.JobTemplate.Spec.Template.Spec, cron.Spec.JobTemplate.Spec.Template.Spec) {
			rec.finish("complete", "Schedule is recorded.")
		}
		if rec.Request.Action == "suspend" && string(cron.UID) == rec.ScheduleUID && cron.Annotations[protectionMarker] == rec.ScheduleOwner && ptr.Deref(cron.Spec.Suspend, false) {
			rec.finish("complete", "Future scheduled runs are suspended.")
		}
	case "restore":
		rec.observePrivate(ctx, k)
	default:
		action := rec.Request.Action
		want := rec.job(action)
		b, err := k.BatchV1()
		if err != nil {
			return
		}
		job, err := b.Jobs(want.Namespace).Get(ctx, want.Name, meta.GetOptions{})
		if err != nil {
			if protectionMissing(err) && (rec.State == "running" || !protectionNow().Before(rec.Expires)) {
				rec.finish("failed", "No active Job or byte receipt is available. Check retained repository points and claims before retrying.")
			}
			return
		}
		if !rec.owns(job, want.Namespace, want.Name) || !sameProtectionWorker(want.Spec.Template.Spec, job.Spec.Template.Spec) {
			rec.finish("failed", "The Job identity or worker profile changed.")
			return
		}
		switch protectionJobState(*job) {
		case "failed":
			rec.finish("failed", "The protection Job failed. Inspect Pod events, repository access and storage. Existing recovery points and fresh claims are retained.")
		case "complete":
			receipt, ok := protectionJobReceipt(ctx, k, *job)
			if !ok {
				rec.State, rec.Detail = "running", "The Job completed, but its byte receipt cannot yet be confirmed."
				return
			}
			if action == "verify" && (receipt != rec.Bytes || rec.validateRestoredClaim(ctx, k, *rec) != nil) {
				rec.finish("failed", "The restored bytes or fresh claim no longer match the reviewed recovery point.")
				return
			}
			rec.Bytes = receipt
			if action == "verify" {
				rec.finish("complete", "Archived bytes verified on fresh storage. Application startup has a separate review.")
			} else {
				rec.finish("complete", "Off-cluster snapshot recorded. Restore it to fresh storage to check its bytes.")
			}
		default:
			rec.State, rec.Detail = "running", "Waiting for the protection Job to report its result."
		}
	}
}

func (rec *protectionRecord) observePrivate(ctx context.Context, k *kube.Clients) {
	_, want, _ := rec.destinationObjects()
	if want == nil {
		return
	}
	a, err := k.AppsV1()
	if err != nil {
		return
	}
	d, err := a.Deployments(want.Namespace).Get(ctx, want.Name, meta.GetOptions{})
	if err != nil {
		return
	}
	if !rec.owns(d, want.Namespace, want.Name) || !protectionPrivateMatches(want, d) || rec.TargetUID != "" && string(d.UID) != rec.TargetUID || rec.TargetDigest != "" && setupDigest(d.Spec) != rec.TargetDigest {
		rec.finish("failed", "The private Deployment identity or execution profile changed.")
		return
	}
	rec.TargetUID, rec.TargetDigest = string(d.UID), setupDigest(d.Spec)
	verified := *rec
	verified.ReviewID = rec.RestoredClaimOwner
	if err := rec.validateRestoredClaim(ctx, k, verified); err != nil {
		rec.finish("failed", "The verified fresh claim changed after startup.")
		return
	}
	labels := d.Spec.Template.Labels
	var podUID, readyDetail string
	if configDeploymentReady(d) {
		status, detail, pod := observePrivatePod(ctx, k, d)
		switch status {
		case "failed":
			rec.finish(status, detail)
			return
		case "running":
			rec.State, rec.Detail = status, detail
			return
		}
		// A controller adds labels such as pod-template-hash. Isolation must be
		// evaluated against the live Pod labels, including those absent at review.
		labels, podUID, readyDetail = pod.Labels, string(pod.UID), detail
	}
	if err := rec.checkIsolation(ctx, k, d.Namespace, labels); err != nil {
		rec.Detail = "Application isolation cannot be confirmed. Check the rehearsal namespace before relying on this run."
		return
	}
	n, err := k.NetworkingV1()
	if err != nil {
		return
	}
	policy, err := n.NetworkPolicies(d.Namespace).Get(ctx, d.Name, meta.GetOptions{})
	_, _, wantPolicy := rec.destinationObjects()
	if err != nil || !rec.owns(policy, d.Namespace, d.Name) || setupDigest(policy.Spec) != setupDigest(wantPolicy.Spec) {
		rec.Detail = "The private NetworkPolicy cannot be confirmed."
		return
	}
	if podUID != "" {
		rec.RehearsalPodUID = podUID
		rec.finish("complete", readyDetail)
		return
	}
	if d.Status.ObservedGeneration >= d.Generation {
		for _, condition := range d.Status.Conditions {
			if condition.Type == "Progressing" && condition.Status == core.ConditionFalse && condition.Reason == "ProgressDeadlineExceeded" {
				rec.finish("failed", "Archive integrity passed. The private application failed its readiness deadline.")
				return
			}
		}
	}
	rec.State, rec.Detail = "running", "The archive passed byte verification. Waiting for the private application to serve its HTTP readiness endpoint."
}

func (s *Server) observeScheduled(ctx context.Context, k *kube.Clients, scope applicationScope, cron *batch.CronJob) error {
	origin, err := s.ownedProtectionSchedule(scope, cron)
	if err != nil {
		return err
	}
	b, err := k.BatchV1()
	if err != nil {
		return err
	}
	list, err := b.Jobs(scope.Namespace).List(ctx, meta.ListOptions{LabelSelector: protectionLabel + "=" + origin.resourceName(), Limit: 100})
	if err != nil {
		return err
	}
	if list.Continue != "" {
		return kube.E(409, "Recent scheduled Jobs exceeded the observation page.")
	}
	for _, job := range list.Items {
		owner := meta.GetControllerOf(&job)
		if !rolloutIdentity(&job, scope.Namespace, "") || job.UID == "" || owner == nil || owner.UID != cron.UID || owner.Name != cron.Name || owner.Kind != "CronJob" || owner.APIVersion != "batch/v1" ||
			job.Annotations[protectionMarker] != origin.ReviewID || !sameProtectionWorker(origin.job("backup").Spec.Template.Spec, job.Spec.Template.Spec) || protectionJobState(job) != "complete" {
			continue
		}
		id := setupDigest([]string{string(cron.UID), string(job.UID)})[:32]
		seen := false
		if err := s.Desk.db.View(func(tx state.Tx) error { seen = tx.Get(state.Meta, protectionRecordKey(scope, id)) != nil; return nil }); err != nil {
			return err
		}
		if seen {
			continue
		}
		bytes, ok := protectionJobReceipt(ctx, k, job)
		if !ok {
			continue
		}
		rec := origin
		rec.Request.RequestID = id
		rec.Request.Action = "scheduled-backup"
		rec.Bytes = bytes
		rec.Created = job.CreationTimestamp.Time
		rec.finish("complete", "Scheduled off-cluster snapshot recorded.")
		if job.Status.CompletionTime != nil {
			rec.Finished = job.Status.CompletionTime.Time
		}
		if err := protectionSave(s.Desk.db, rec, true); err != nil {
			return err
		}
	}
	return nil
}
