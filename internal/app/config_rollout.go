package app

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

const (
	configRolloutPrefix  = "config-rollout/"
	configRolloutLimit   = 128
	configRolloutTargets = 8
)

var configRolloutStale = kube.E(409, "The reviewed configuration or Deployment changed. Refresh the consumers and review again.")

type configRolloutRecord struct {
	Scope    applicationScope
	Request  client.ConfigRolloutReviewRequest
	Steps    []configRolloutStepRecord
	ReviewID string
	Confirm  string
	Created  time.Time
	Expires  time.Time
	Started  bool
}

type configRolloutStepRecord struct {
	client.ConfigRolloutStep
	Marker      string
	SpecDigest  string
	Generation  int64
	SubmittedAt time.Time
}

func (rec configRolloutRecord) output(review bool) client.ConfigRollout {
	out := client.ConfigRollout{
		Reference: rec.Request.Reference, RequestId: rec.Request.RequestId,
		Steps: make([]client.ConfigRolloutStep, 0, len(rec.Steps)),
	}
	verified, progress, failed, pending := 0, 0, 0, 0
	for _, step := range rec.Steps {
		out.Steps = append(out.Steps, step.ConfigRolloutStep)
		switch step.State {
		case "verified":
			verified++
		case "submitted":
			progress++
		case "pending":
			pending++
		default:
			failed++
		}
	}
	switch {
	case review:
		out.State = "review"
		out.ReviewId, out.Confirm = rec.ReviewID, rec.Confirm
		out.ExpiresAt = rec.Expires.Format(time.RFC3339Nano)
	case verified == len(rec.Steps):
		out.State = "verified"
	case progress != 0 && failed == 0 && pending == 0:
		out.State = "submitted"
	case failed == len(rec.Steps):
		out.State = "blocked"
	default:
		out.State = "partial"
	}
	return out
}

func configRolloutID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && id == strings.ToLower(id)
}

func (s *Server) configCanWrite(r *http.Request) bool {
	return !reservedNamespace(r.PathValue("ns")) && s.rolloutCanWrite(r) && os.Getenv("CLUSTERDESK_CONFIG_ROLLOUTS") == "true" && s.Desk != nil && s.Desk.db != nil && s.Desk.path != ""
}

func (s *Server) configScope(r *http.Request, k *kube.Clients) (applicationScope, error) {
	ns := r.PathValue("ns")
	if _, err := s.operationsAccess(r, ns); err != nil {
		return applicationScope{}, err
	}
	if s.Desk == nil || s.Desk.db == nil || s.Desk.path == "" {
		return applicationScope{}, kube.E(503, "Persistent application storage is required for restart receipts.")
	}
	c, err := k.CoreV1()
	if err != nil {
		return applicationScope{}, kube.E(503, "Could not verify namespace identity.")
	}
	namespace, err := c.Namespaces().Get(r.Context(), ns, meta.GetOptions{})
	if err != nil {
		return applicationScope{}, rolloutReadError(err, "Could not verify namespace identity.")
	}
	if namespace.Name != ns || namespace.UID == "" || namespace.DeletionTimestamp != nil || namespace.Status.Phase != "Active" {
		return applicationScope{}, kube.E(409, "Choose an active namespace.")
	}
	return applicationScope{Cluster: s.Cluster.Base, Namespace: ns, NamespaceUID: string(namespace.UID), Actor: s.principal(r).actor, Mode: s.Mode}, nil
}

func configRolloutKey(scope applicationScope, id string) string {
	return configRolloutPrefix + setupDigest(scope) + "/" + id
}

func loadConfigRollout(db state.Store, scope applicationScope, id string) (configRolloutRecord, error) {
	var rec configRolloutRecord
	err := db.View(func(tx state.Tx) error {
		if json.Unmarshal(tx.Get(state.Meta, configRolloutKey(scope, id)), &rec) != nil ||
			rec.Scope != scope || rec.Request.RequestId != id {
			return kube.E(404, "No restart receipt is available for this request and account.")
		}
		return nil
	})
	return rec, configStoreError(err)
}

func configStoreError(err error) error {
	if err != nil {
		return storeError(err)
	}
	return nil
}

func configRolloutTerminal(rec configRolloutRecord, now time.Time) bool {
	if !rec.Started {
		return !now.Before(rec.Expires)
	}
	return slices.IndexFunc(rec.Steps, func(s configRolloutStepRecord) bool {
		return s.State != "verified" && s.State != "blocked" && !(s.State == "pending" && !now.Before(rec.Expires))
	}) == -1
}

// Reconcile only when the journal has no free slot. The restart lock spans
// both transactions. Never read a different actor's workloads, hold the DB
// lock during network I/O, or evict a receipt with an unknown outcome.
func reconcileConfigCapacity(ctx context.Context, k *kube.Clients, db state.Store, scope applicationScope) error {
	now := time.Now()
	var candidates []configRolloutRecord
	count, terminal := 0, false
	err := db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, configRolloutPrefix, func(_ string, b []byte) error {
			count++
			var rec configRolloutRecord
			if json.Unmarshal(b, &rec) != nil {
				return nil
			}
			if configRolloutTerminal(rec, now) {
				terminal = true
			}
			if rec.Started && rec.Scope == scope {
				candidates = append(candidates, rec)
			}
			return nil
		})
	})
	if err != nil {
		return configStoreError(err)
	}
	if count < configRolloutLimit || terminal {
		return nil
	}
	slices.SortFunc(candidates, func(a, b configRolloutRecord) int { return a.Created.Compare(b.Created) })
	budget := configRolloutTargets
	for _, rec := range candidates {
		for i, step := range rec.Steps {
			if step.State != "submitted" && step.State != "unknown" {
				continue
			}
			if budget == 0 {
				break
			}
			budget--
			rec.Steps[i].observe(ctx, k, &rec)
		}
		if configRolloutTerminal(rec, now) {
			return saveConfigRollout(db, &rec)
		}
		if budget == 0 {
			break
		}
	}
	return nil
}

func createConfigRollout(db state.Store, rec configRolloutRecord) error {
	err := db.Update(func(tx state.Tx) error {
		key := configRolloutKey(rec.Scope, rec.Request.RequestId)
		if tx.Get(state.Meta, key) != nil {
			return kube.E(409, "Restart request ID already used. Open the existing receipt.")
		}
		count, oldest := 0, time.Time{}
		var remove string
		now := time.Now()
		if err := tx.EachPrefix(state.Meta, configRolloutPrefix, func(k string, v []byte) error {
			count++
			var old configRolloutRecord
			if json.Unmarshal(v, &old) == nil && configRolloutTerminal(old, now) && (remove == "" || old.Created.Before(oldest)) {
				remove, oldest = k, old.Created
			}
			return nil
		}); err != nil {
			return err
		}
		if count >= configRolloutLimit {
			if remove == "" {
				return kube.E(409, "The restart journal is full. Check pending restarts before opening another review.")
			}
			if err := tx.Delete(state.Meta, remove); err != nil {
				return err
			}
		}
		return putRecord(tx, state.Meta, key, rec)
	})
	return configStoreError(err)
}

func saveConfigRollout(db state.Store, rec *configRolloutRecord) error {
	return configStoreError(db.Update(func(tx state.Tx) error {
		return putRecord(tx, state.Meta, configRolloutKey(rec.Scope, rec.Request.RequestId), rec)
	}))
}

func configRestartAllowed(d *apps.Deployment) string {
	switch {
	case len(d.OwnerReferences) != 0 || externallyManaged(d.ObjectMeta) || k3sManaged(d.ObjectMeta):
		return "This workload is managed through its parent or external source."
	case d.Spec.Paused:
		return "Resume the Deployment before reviewing a restart."
	case d.Spec.Strategy.Type != "" && d.Spec.Strategy.Type != apps.RollingUpdateDeploymentStrategyType:
		return "This Deployment requires a rolling update strategy for this operation."
	case configDeploymentReplicas(d) <= 0:
		return "No replicas are scheduled to restart."
	}
	return ""
}

func configRestartAnnotation(ref client.ConfigReference) string {
	return "clusterdesk.local/config-restart-" + setupDigest([]string{ref.Kind, ref.Name})[:16]
}

func configRestartVersion(ref client.ConfigReference) string {
	return setupDigest([]string{ref.Kind, ref.Name, ref.UID, ref.ResourceVersion})
}

func configRestartSubmitted(d *apps.Deployment, ref client.ConfigReference) bool {
	marker := d.Spec.Template.Annotations[configRestartAnnotation(ref)]
	return strings.HasPrefix(marker, configRestartVersion(ref)+"/")
}

func configDeploymentReady(d *apps.Deployment) bool {
	replicas := int32(configDeploymentReplicas(d))
	return replicas > 0 && d.Generation > 0 && d.Status.ObservedGeneration >= d.Generation &&
		d.Status.UpdatedReplicas == replicas && d.Status.ReadyReplicas == replicas &&
		d.Status.AvailableReplicas == replicas && d.Status.Replicas == replicas
}

func sameConfigRevision(a, b client.ConfigReference) bool {
	return a.State == "present" && b.State == "present" && a.Kind == b.Kind && a.Name == b.Name &&
		a.ResourceVersion == b.ResourceVersion && a.UID == b.UID
}

func (v configRolloutStepRecord) prepare(ctx context.Context, k *kube.Clients, rec *configRolloutRecord) (rolloutRequest, rolloutPlan, error) {
	a, err := k.AppsV1()
	if err != nil {
		return rolloutRequest{}, rolloutPlan{}, rolloutReadError(err, "Deployment interface unavailable.")
	}
	q := rolloutRequest{kind: rolloutKinds[0], ns: rec.Scope.Namespace, name: v.Target.Name, apps: a, clients: k}
	canPatch, err := q.mayPatch(ctx)
	if err != nil || !canPatch {
		return q, rolloutPlan{}, kube.E(403, "Kubernetes did not authorize this Deployment restart.")
	}
	got, err := q.fetch(ctx, q.kind, q.name)
	if err != nil {
		return q, rolloutPlan{}, err
	}
	if string(got.GetUID()) != v.Target.UID || got.GetResourceVersion() != v.Target.ResourceVersion {
		return q, rolloutPlan{}, configRolloutStale
	}
	var d apps.Deployment
	if runtime.DefaultUnstructuredConverter.FromUnstructured(got.Object, &d) != nil {
		return q, rolloutPlan{}, kube.E(502, "Kubernetes returned an invalid Deployment.")
	}
	if reason := configRestartAllowed(&d); reason != "" {
		return q, rolloutPlan{}, kube.E(409, reason)
	}
	ref := rec.Request.Reference
	if configUseState(configUses(collectConfigRefs(d.Spec.Template.Spec), ref)) != "restart" {
		return q, rolloutPlan{}, kube.E(409, "The Deployment has no configuration reference that requires restart.")
	}
	if configRestartSubmitted(&d, ref) {
		return q, rolloutPlan{}, kube.E(409, "A restart was already submitted for this revision. Check the Deployment status.")
	}
	plan := rolloutPlan{target: got, want: got.DeepCopy(), operations: []rolloutPatch{
		{"test", "/metadata/uid", got.GetUID()},
		{"test", "/metadata/resourceVersion", got.GetResourceVersion()},
	}}
	if err := plan.planRestart(rec.Created.Format(time.RFC3339Nano)); err != nil {
		return q, rolloutPlan{}, err
	}
	key := configRestartAnnotation(ref)
	plan.add("/spec/template/metadata/annotations/"+strings.ReplaceAll(key, "/", "~1"), v.Marker)
	if err := u.SetNestedField(plan.want.Object, v.Marker, "spec", "template", "metadata", "annotations", key); err != nil {
		return q, rolloutPlan{}, kube.E(409, "Invalid Pod template metadata.")
	}
	return q, plan, nil
}

func (s *Server) reviewConfigRollout(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.configCanWrite(r) {
		return kube.E(403, "Enable configuration restarts with persistent storage and administrator access.")
	}
	if !s.configRestartLock.TryLock() {
		return kube.E(409, "Another configuration restart is in progress.")
	}
	defer s.configRestartLock.Unlock()
	var in client.ConfigRolloutReviewRequest
	if err := decodeLimit(w, r, &in, 12<<10); err != nil {
		return err
	}
	ref := in.Reference
	if !configRolloutID(in.RequestId) || len(in.Targets) == 0 || len(in.Targets) > configRolloutTargets ||
		configKindResource(ref.Kind) == "" || !kube.Name(ref.Name) || ref.UID == "" || ref.ResourceVersion == "" {
		return kube.E(400, "Select the configuration revision and up to eight Deployment consumers.")
	}
	k := kube.NewClients(s.Cluster.Base, h)
	scope, err := s.configScope(r, k)
	if err != nil {
		return err
	}
	current := readConfigReference(r.Context(), k, scope.Namespace, ref.Kind, ref.Name)
	if !sameConfigRevision(ref, current) {
		return configRolloutStale
	}
	in.Reference = current
	// Store only live metadata and a bounded plan. Caller-supplied descriptions
	// or values are never carried into a receipt or its audit entries.
	rec := configRolloutRecord{Scope: scope, Request: in, ReviewID: deskID() + deskID(), Created: time.Now().UTC(), Confirm: scope.Namespace}
	rec.Expires = rec.Created.Add(storageReviewLife)
	if len(in.Targets) == 1 {
		rec.Confirm = in.Targets[0].Name
	}
	seen := map[string]bool{}
	for _, t := range in.Targets {
		if !kube.Name(t.Name) || t.UID == "" || len(t.UID) > 128 || t.ResourceVersion == "" || len(t.ResourceVersion) > 128 || seen[t.Name] {
			return kube.E(400, "Choose distinct Deployment targets and include each live identity.")
		}
		seen[t.Name] = true
		step := configRolloutStepRecord{
			ConfigRolloutStep: client.ConfigRolloutStep{Target: t, State: "pending"},
			Marker:            configRestartVersion(current) + "/" + rec.ReviewID[:32],
		}
		q, p, err := step.prepare(r.Context(), k, &rec)
		if err != nil {
			return err
		}
		if err := q.execute(r.Context(), p, true); err != nil {
			return err
		}
		step.SpecDigest = setupDigest(p.want.Object["spec"])
		step.Generation = p.target.GetGeneration()
		rec.Steps = append(rec.Steps, step)
	}
	if err := reconcileConfigCapacity(r.Context(), k, s.Desk.db, scope); err != nil {
		return err
	}
	if err := createConfigRollout(s.Desk.db, rec); err != nil {
		return err
	}
	created(w, current.Name)
	output(w, 200, rec.output(true))
	return nil
}

func (v *configRolloutStepRecord) observe(ctx context.Context, k *kube.Clients, rec *configRolloutRecord) {
	if v.State == "pending" || v.State == "blocked" {
		return
	}
	a, err := k.AppsV1()
	if err != nil {
		v.State, v.Message = "unknown", "Could not verify restart status."
		return
	}
	q := rolloutRequest{kind: rolloutKinds[0], ns: rec.Scope.Namespace, name: v.Target.Name, apps: a, clients: k}
	obj, err := q.fetch(ctx, q.kind, q.name)
	if err != nil {
		v.State, v.Message = "unknown", "Could not verify restart status."
		return
	}
	if string(obj.GetUID()) != v.Target.UID {
		v.State, v.Message = "blocked", "The reviewed Deployment was replaced."
		return
	}
	if obj.GetResourceVersion() == v.Target.ResourceVersion && v.State == "unknown" {
		// Retrying the exact guarded patch can succeed at most once.
		v.State, v.Message = "pending", "The reviewed Deployment is unchanged."
		return
	}
	marker, _, _ := u.NestedString(obj.Object, "spec", "template", "metadata", "annotations", configRestartAnnotation(rec.Request.Reference))
	if marker != v.Marker || setupDigest(obj.Object["spec"]) != v.SpecDigest || obj.GetGeneration() <= v.Generation {
		v.State, v.Message = "blocked", "The Deployment no longer matches the reviewed restart."
		return
	}
	var d apps.Deployment
	if runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &d) == nil && configDeploymentReady(&d) {
		v.State, v.Message = "verified", "The Deployment reports all updated replicas available."
		return
	}
	v.State, v.Message = "submitted", "Waiting for the Deployment to report updated replicas available."
}

func (s *Server) applyConfigRollout(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.configCanWrite(r) {
		return kube.E(403, "Configuration restart writes are unavailable.")
	}
	if !s.configRestartLock.TryLock() {
		return kube.E(409, "Another restart is in progress. Check the receipt first.")
	}
	defer s.configRestartLock.Unlock()
	var in client.ConfigRolloutApplyRequest
	if err := decodeLimit(w, r, &in, 2048); err != nil {
		return err
	}
	if !configRolloutID(in.RequestId) {
		return kube.E(400, "Choose a valid restart request ID.")
	}
	k := kube.NewClients(s.Cluster.Base, h)
	scope, err := s.configScope(r, k)
	if err != nil {
		return err
	}
	db := s.Desk.db
	rec, err := loadConfigRollout(db, scope, in.RequestId)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(rec.ReviewID), []byte(in.ReviewId)) != 1 || in.Confirm != rec.Confirm {
		return kube.E(409, "Confirm the exact reviewed target.")
	}
	ctx := r.Context()
	for i := range rec.Steps {
		if rec.Steps[i].State != "verified" {
			rec.Steps[i].observe(ctx, k, &rec)
		}
	}
	var pending bool
	for _, s := range rec.Steps {
		pending = pending || s.State == "pending"
	}
	if !pending {
		if err := saveConfigRollout(db, &rec); err != nil {
			return err
		}
		output(w, 200, rec.output(false))
		return nil
	}
	if !time.Now().Before(rec.Expires) {
		return kube.E(409, "The restart review expired. Review the remaining consumers again.")
	}
	ref := rec.Request.Reference
	if !sameConfigRevision(ref, readConfigReference(ctx, k, scope.Namespace, ref.Kind, ref.Name)) {
		return configRolloutStale
	}
	rec.Started = true
	for i := range rec.Steps {
		step := &rec.Steps[i]
		if step.State == "blocked" || step.State == "unknown" {
			break
		}
		if step.State != "pending" {
			continue
		}
		q, plan, err := step.prepare(ctx, k, &rec)
		if err == nil {
			err = q.execute(ctx, plan, true)
		}
		if err != nil {
			step.Message = "Could not admit this restart. Check permission, ownership and revision."
			if errors.Is(err, configRolloutStale) {
				step.State = "blocked"
			}
			break
		}
		if !time.Now().Before(rec.Expires) || !sameConfigRevision(ref, readConfigReference(ctx, k, scope.Namespace, ref.Kind, ref.Name)) {
			step.State, step.Message = "blocked", "Configuration changed or review expired. Review the remaining consumers again."
			break
		}
		// Persist the uncertain step before sending its guarded patch. Only a
		// fresh exact match or a still-current version can resolve the ambiguity.
		step.State, step.Message, step.SubmittedAt = "unknown", "Verify this restart before resubmitting.", time.Now().UTC()
		if err := saveConfigRollout(db, &rec); err != nil {
			return err
		}
		if err := q.execute(ctx, plan, false); err != nil {
			step.observe(ctx, k, &rec)
			break
		}
		step.State, step.Message = "submitted", "Waiting for the Deployment to report updated replicas available."
	}
	if err := saveConfigRollout(db, &rec); err != nil {
		return err
	}
	created(w, rec.Request.Reference.Name)
	output(w, 200, rec.output(false))
	return nil
}

func (s *Server) configRollout(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("requestId")
	if !configRolloutID(id) {
		return kube.E(400, "Choose a valid restart request ID.")
	}
	k := kube.NewClients(s.Cluster.Base, h)
	scope, err := s.configScope(r, k)
	if err != nil {
		return err
	}
	rec, err := loadConfigRollout(s.Desk.db, scope, id)
	if err != nil {
		return err
	}
	// Only update the durable observation if no apply can be in flight.
	if s.configRestartLock.TryLock() {
		defer s.configRestartLock.Unlock()
		rec, err = loadConfigRollout(s.Desk.db, scope, id)
		if err != nil {
			return err
		}
		before := setupDigest(rec.Steps)
		for i := range rec.Steps {
			rec.Steps[i].observe(r.Context(), k, &rec)
		}
		if before != setupDigest(rec.Steps) {
			if err := saveConfigRollout(s.Desk.db, &rec); err != nil {
				return err
			}
		}
	}
	output(w, 200, rec.output(false))
	return nil
}

type configRestartObservation struct {
	ConfigKind, ConfigName, ConfigUID, ConfigResourceVersion, State string
	At                                                              time.Time
}

func (s *Server) configRestartObservations(r *http.Request, ns, namespaceUID, uid string) []configRestartObservation {
	if s.Desk == nil || s.Desk.db == nil || namespaceUID == "" || uid == "" {
		return nil
	}
	scope := applicationScope{Cluster: s.Cluster.Base, Namespace: ns, NamespaceUID: namespaceUID, Actor: s.principal(r).actor, Mode: s.Mode}
	var rows []configRestartObservation
	err := s.Desk.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, configRolloutPrefix+setupDigest(scope)+"/", func(_ string, b []byte) error {
			var rec configRolloutRecord
			if json.Unmarshal(b, &rec) != nil || rec.Scope != scope || !rec.Started {
				return nil
			}
			ref := rec.Request.Reference
			for _, step := range rec.Steps {
				if step.Target.UID == uid && !step.SubmittedAt.IsZero() {
					rows = append(rows, configRestartObservation{ref.Kind, ref.Name, ref.UID, ref.ResourceVersion, step.State, step.SubmittedAt})
				}
			}
			return nil
		})
	})
	if err != nil {
		return nil
	}
	return rows
}
