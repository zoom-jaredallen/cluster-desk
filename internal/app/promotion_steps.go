package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
)

const promotionJournal = "promotion/v1/"
const promotionHeads = "promotion-head/v1/"

type promotionRecord struct {
	ID, AuditID string
	Review      promotionReview
	ReverseOf   string
	ReversedBy  string
	Created     time.Time
	Attempted   bool
	Admitted    int64
	StackSynced bool
	Rejected    bool
	LastError   string
	Outcome     *promotionOutcome
}

type promotionObservation struct {
	Admitted  int64
	Retryable bool
	Release   bool
	Outcome   *promotionOutcome
}

type promotionOutcome struct {
	Phase, Message, ProposalURL string
	Checks                      []string
	ObservedAt                  time.Time
}

func promotionStoreError() error {
	return kube.E(503, "Promotion receipts are unavailable. Check persistent application state before retrying.")
}

func promotionConflict(message string) error {
	return kube.E(409, message)
}

func (q *promotionSession) recordKey(id string) string {
	return promotionJournal + q.scope + "/" + id
}

func (q *promotionSession) headKey(rec promotionRecord) string {
	t := rec.Review.Step
	return promotionHeads + sgDigest([]any{q.siteID, q.ns, q.updates.namespaceID, t.Item.Target.UID, t.Item.Target.Container, t.BeforeGeneration})
}

func (q *promotionSession) load(id string) (promotionRecord, error) {
	var rec promotionRecord
	if !kube.Label(id) {
		return rec, kube.E(400, "Choose a valid promotion receipt ID.")
	}
	if q.engine.db == nil {
		return rec, promotionStoreError()
	}
	if err := q.engine.db.View(func(tx state.Tx) error {
		raw := tx.Get(state.Meta, q.recordKey(id))
		if raw == nil {
			return nil
		}
		return json.Unmarshal(raw, &rec)
	}); err != nil {
		return rec, promotionStoreError()
	}
	if rec.ID != id || rec.Review.Scope != q.scope {
		return rec, kube.E(404, "Promotion receipt unavailable in this namespace and session.")
	}
	return rec, nil
}

// Reserve the reviewed generation before dispatching. The claim is shared
// across actors, even when their promotion journals are private.
func (q *promotionSession) reserve(rec promotionRecord, reclaim string) error {
	key := q.recordKey(rec.ID)
	head := q.headKey(rec)
	err := q.engine.db.Update(func(tx state.Tx) error {
		if tx.Get(state.Meta, key) != nil {
			return promotionConflict("This receipt ID already belongs to another promotion.")
		}
		old := string(tx.Get(state.Meta, head))
		if old != "" && old != reclaim {
			return promotionConflict("A promotion already owns the reviewed target generation. Check its receipt or apply after the live revision changes.")
		}
		if err := tx.Put(state.Meta, head, []byte(key)); err != nil {
			return err
		}
		return putRecord(tx, state.Meta, key, rec)
	})
	return promotionJournalError(err)
}

func promotionJournalError(err error) error {
	if err == nil {
		return nil
	}
	var upstream *kube.Error
	if errors.As(err, &upstream) {
		return err
	}
	return promotionStoreError()
}

func (q *promotionSession) save(rec *promotionRecord, obs promotionObservation) error {
	key := q.recordKey(rec.ID)
	var syncErr error
	err := q.engine.db.Update(func(tx state.Tx) error {
		if tx.Get(state.Meta, key) == nil {
			return promotionConflict("The promotion receipt disappeared. Check persistent state.")
		}
		if obs.Admitted > 0 && rec.Admitted == 0 {
			rec.Admitted = obs.Admitted
		}
		if rec.Admitted > 0 && rec.Review.Step.Stack != nil && !rec.StackSynced {
			syncErr = rec.Review.Step.syncStackImage(tx, true)
			if syncErr == nil {
				rec.StackSynced = true
			}
		}
		if obs.Outcome != nil {
			rec.Outcome = obs.Outcome
			if rec.Outcome.Phase == "verified" && rec.ReverseOf != "" {
				priorKey := q.recordKey(rec.ReverseOf)
				var prior promotionRecord
				if err := json.Unmarshal(tx.Get(state.Meta, priorKey), &prior); err != nil ||
					prior.Review.Scope != q.scope || prior.Review.Report.UID != rec.Review.Report.UID ||
					prior.Review.Report.Container != rec.Review.Report.Container {
					return promotionConflict("The reversal was verified, but the previous receipt could not be linked.")
				}
				prior.ReversedBy = rec.ID
				if err := putRecord(tx, state.Meta, priorKey, prior); err != nil {
					return err
				}
			}
		}
		if obs.Release && string(tx.Get(state.Meta, q.headKey(*rec))) == key {
			if err := tx.Delete(state.Meta, q.headKey(*rec)); err != nil {
				return err
			}
		}
		return putRecord(tx, state.Meta, key, rec)
	})
	if err != nil {
		return promotionJournalError(err)
	}
	if syncErr != nil {
		return promotionConflict("The image was admitted but the owning stack journal could not be reconciled. Check the promotion receipt and reconcile through the stack owner.")
	}
	return nil
}

func promotionRetryable(phase string, safe bool) bool {
	return phase == "unconfirmed" && safe
}

func (q *promotionSession) reviewed(in promotionInput) (promotionReview, error) {
	q.engine.mu.Lock()
	rev, ok := q.engine.reviews[in.ReviewID]
	q.engine.mu.Unlock()
	if !ok || rev.Scope != q.scope || rev.Intent != promotionIntent(in) || !time.Now().Before(rev.Expires) {
		return promotionReview{}, promotionConflict("The promotion review expired or the scope or intent changed. Review again.")
	}
	return rev, nil
}

func (q *promotionSession) apply(in promotionInput, auditID string) (promotionReport, error) {
	rec, err := q.load(in.RequestID)
	newRequest := false
	if err != nil {
		var upstream *kube.Error
		if !errors.As(err, &upstream) || upstream.Code != http.StatusNotFound {
			return promotionReport{}, err
		}
		rev, err := q.reviewed(in)
		if err != nil {
			return promotionReport{}, err
		}
		rec = promotionRecord{ID: in.RequestID, AuditID: auditID, Review: rev, ReverseOf: in.ReverseOf, Created: time.Now().UTC()}
		rec.Review.Step.Manager = "clusterdesk-promotion-" + sgDigest([]string{q.scope, rec.ID})[:24]
		newRequest = true
	} else {
		if rec.Review.Report.ReviewID != in.ReviewID || rec.Review.Intent != promotionIntent(in) {
			return promotionReport{}, promotionConflict("This receipt ID belongs to a different reviewed intent.")
		}
		out, observed := q.observe(rec)
		if !promotionRetryable(out.Phase, observed.Retryable) || !time.Now().Before(rec.Review.Expires) {
			return out, q.save(&rec, observed)
		}
	}
	dep, err := q.validateApply(in, rec)
	if err != nil {
		if newRequest {
			return promotionReport{}, err
		}
		out, obs := q.observe(rec)
		out.Blockers = append(out.Blockers, promotionError(err, "This attempt cannot be safely replayed. Review the current destination."))
		return out, q.save(&rec, obs)
	}
	reclaim := ""
	if newRequest {
		// If an expired conflicting attempt left the exact Kubernetes
		// revision unchanged, the precondition makes replacement safe.
		// For Git, a positive closed-PR observation is required.
		reclaim, err = q.reclaim(rec)
		if err != nil {
			return promotionReport{}, err
		}
	}
	rec.Attempted = true
	if newRequest {
		if err := q.reserve(rec, reclaim); err != nil {
			return promotionReport{}, err
		}
	} else if err := q.save(&rec, promotionObservation{}); err != nil {
		return promotionReport{}, err
	}
	if rec.Review.Step.Item.Owner == "flux" {
		err = q.createProposal(in, rec)
	} else {
		var admitted *apps.Deployment
		admitted, err = q.updates.patchImage(dep, &rec.Review.Step, false)
		if err == nil {
			rec.Admitted = admitted.Generation
		}
	}
	rec.LastError = ""
	if err != nil {
		rec.LastError = promotionError(err, "The destination did not acknowledge the submission. Reopen this receipt to reconcile.")
		var upstream *kube.Error
		if rec.Review.Step.Item.Owner == "standalone" && errors.As(err, &upstream) &&
			(upstream.Code == http.StatusForbidden || upstream.Code == http.StatusUnprocessableEntity || upstream.Code == http.StatusBadRequest) {
			rec.Rejected = true
		}
	}
	out, obs := q.observe(rec)
	if err := q.save(&rec, obs); err != nil {
		// The reserved receipt is already durable. Report the uncertainty
		// without inviting a new request ID or implying the write failed.
		out.Phase = "unconfirmed"
		out.CanReverse = false
		out.Blockers = append(out.Blockers, promotionError(err, "Receipt observation could not be stored."))
	}
	return out, nil
}

func (q *promotionSession) reclaim(next promotionRecord) (string, error) {
	var existing promotionRecord
	var key string
	if err := q.engine.db.View(func(tx state.Tx) error {
		key = string(tx.Get(state.Meta, q.headKey(next)))
		if key == "" {
			return nil
		}
		return json.Unmarshal(tx.Get(state.Meta, key), &existing)
	}); err != nil {
		return "", promotionStoreError()
	}
	if key == "" {
		return "", nil
	}
	// The head binds the same UID, container and generation. A status-only
	// revision makes the previous JSON Patch resourceVersion test impossible.
	// If the revision is unchanged, wait for the old admission window to expire.
	a, b := existing.Review.Step, next.Review.Step
	if a.Item.Owner == "standalone" && b.Item.Owner == "standalone" && existing.Admitted == 0 &&
		(a.Item.Component.ResourceVersion != b.Item.Component.ResourceVersion || !time.Now().Before(existing.Review.Expires)) {
		return key, nil
	}
	// Observation of Git receipts requires the original actor's Git scope.
	// Other actors cannot inspect or release that claim.
	if existing.Review.Scope == q.scope {
		_, observed := q.observe(existing)
		if observed.Release {
			return key, nil
		}
	}
	return "", promotionConflict("Another promotion owns this generation. Check the previous receipt before submitting.")
}

func (q *promotionSession) validateApply(in promotionInput, rec promotionRecord) (*apps.Deployment, error) {
	rev, step := rec.Review, rec.Review.Step
	dep, err := q.deployment(step.Item.Target)
	if err != nil {
		return nil, err
	}
	stale := promotionConflict("The target revision, bindings or owner changed. Review the current destination again.")
	if !promotionTargetMatches(dep, step) || dep.Spec.Replicas == nil || *dep.Spec.Replicas < 1 || dep.Spec.Paused {
		return nil, stale
	}
	dst, err := q.destination(dep, rev.Report.ProposedImage)
	if err != nil {
		return nil, err
	}
	if dst.Binding != rev.Binding || len(dst.Policy) > 0 {
		return nil, stale
	}
	ref, ok := parseUpdateImage(rev.Report.ProposedImage)
	if !ok || ref.digest == "" {
		return nil, stale
	}
	evidence, err := q.registryEvidence(ref, dst.Required)
	if err != nil {
		return nil, err
	}
	if sgDigest(evidence) != sgDigest(rev.Evidence) {
		return nil, promotionConflict("The destination registry or required platforms changed. Review again.")
	}
	if step.Item.Owner == "standalone" {
		if err := q.updates.require("apps", "deployments", "patch", dep.Name); err != nil {
			return nil, err
		}
		if err := q.updates.standaloneUpdateOwner(dep); err != nil {
			return nil, err
		}
		if err := q.updates.bindStackImage(dep, &step); err != nil || !samePromotionStack(step.Stack, rev.Step.Stack) {
			return nil, stale
		}
		admitted, err := q.updates.patchImage(dep, &step, true)
		if err != nil {
			return nil, err
		}
		if sgDigest(admitted.Spec) != step.ExpectedSpec {
			return nil, stale
		}
	}
	// Keep source verification closest to the write. Recovery is based on
	// the prior destination receipt, and does not contact a disconnected peer.
	if in.ReverseOf == "" {
		d, err := q.source(in)
		if err != nil {
			return nil, err
		}
		if rev.Report.Source == nil || promotionDescriptorRevision(d) != promotionDescriptorRevision(*rev.Report.Source) {
			return nil, promotionConflict("The source evidence changed. Refresh and review the new revision.")
		}
	} else {
		prior, err := q.load(in.ReverseOf)
		if err != nil {
			return nil, err
		}
		out, _ := q.observe(prior)
		if !out.CanReverse || prior.Review.Report.UID != in.UID || prior.Review.Report.Container != in.Container {
			return nil, promotionConflict("Recovery no longer matches the previous promotion and current destination.")
		}
	}
	if err := q.recheckNamespace(true); err != nil {
		return nil, err
	}
	dep, err = q.deployment(step.Item.Target)
	if err != nil {
		return nil, err
	}
	if !promotionTargetMatches(dep, step) || !time.Now().Before(rev.Expires) {
		return nil, stale
	}
	return dep, nil
}

func samePromotionStack(a, b *stackImageBinding) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func promotionTargetMatches(dep *apps.Deployment, step imageUpdateStep) bool {
	owner, _ := updateOwner(dep)
	return owner == step.Item.Owner && dep.Generation == step.BeforeGeneration &&
		dep.ResourceVersion == step.Item.Component.ResourceVersion &&
		string(dep.UID) == step.Item.Target.UID &&
		(proposalLive{dep: dep}).image(step.Item.Target.Container) == step.Item.Component.Image
}

func (q *promotionSession) createProposal(in promotionInput, rec promotionRecord) error {
	git, err := q.updates.updateProposal()
	if err != nil {
		return err
	}
	input := rec.Review.Step.proposalInput(true)
	if in.ReverseOf != "" {
		parent, err := q.load(in.ReverseOf)
		if err != nil {
			return err
		}
		input.Image, input.ReverseOf = "", parent.Review.Step.GitRequest
	}
	var result client.WorkloadProposal
	return git.propose(input, &result, true)
}

func (q *promotionSession) status(id string) (promotionReport, error) {
	// Always revalidate the current reader and resource against the receipt.
	// Persist positive observations only while the lifecycle writer is idle.
	rec, err := q.load(id)
	if err != nil {
		return promotionReport{}, err
	}
	if _, err := q.deployment(rec.Review.Step.Item.Target); err != nil {
		return promotionReport{}, err
	}
	s := q.engine.server
	if s.Desk == nil || !s.Desk.lifecycleWrites.TryLock() {
		out, _ := q.observe(rec)
		return out, nil
	}
	defer s.Desk.lifecycleWrites.Unlock()
	rec, err = q.load(id)
	if err != nil {
		return promotionReport{}, err
	}
	out, obs := q.observe(rec)
	if obs.Admitted > 0 && rec.Admitted == 0 || obs.Release || obs.Outcome != nil || rec.Admitted > 0 && rec.Review.Step.Stack != nil && !rec.StackSynced {
		if err := q.save(&rec, obs); err != nil {
			out.Blockers = append(out.Blockers, promotionError(err, "Receipt observation could not be stored."))
			out.CanReverse = false
		}
	}
	return out, nil
}

func (q *promotionSession) observe(rec promotionRecord) (out promotionReport, observation promotionObservation) {
	out = rec.Review.Report
	step := rec.Review.Step
	defer func() {
		// Persist observations of the exact admitted revision. Live drift
		// cannot rewrite this receipt, and an earlier failure may recover.
		if observation.Admitted == 0 && !observation.Release ||
			out.Phase != "verified" && out.Phase != "failed" ||
			rec.Outcome != nil && (rec.Outcome.Phase == out.Phase || rec.Outcome.Phase == "verified") {
			return
		}
		observation.Outcome = &promotionOutcome{out.Phase, out.Message, out.ProposalURL, slices.Clone(out.Checks), time.Now().UTC()}
	}()
	out.Checks = slices.Clone(out.Checks)
	out.RequestID, out.Confirmation = rec.ID, ""
	out.Phase, out.Message = "unconfirmed", "Submission acknowledgement is incomplete. Reopen this receipt before retrying."
	if rec.AuditID != "" {
		out.Checks = append(out.Checks, "Activity request "+rec.AuditID+".")
	}
	if rec.LastError != "" {
		out.Checks = append(out.Checks, rec.LastError)
	}
	dep, err := q.deployment(step.Item.Target)
	if err != nil {
		return out, observation
	}
	actualImage := (proposalLive{dep: dep}).image(step.Item.Target.Container)
	if rec.ReversedBy != "" {
		return rec.historical(out, "A separate recovery receipt verified reversal: "+rec.ReversedBy+"."), observation
	}
	owner, _ := updateOwner(dep)
	if owner != out.Owner {
		return rec.historical(out, "The destination owner changed. Review recovery with the current owner."), observation
	}
	if out.Owner == "flux" {
		result, missing, err := q.gitObservation(step)
		if err != nil {
			return out, observation
		}
		if missing {
			observation.Retryable = promotionTargetMatches(dep, step) && rec.Attempted
			return out, observation
		}
		out.ProposalURL = result.PullUrl
		out.Checks = append(out.Checks, "GitHub pull request: "+result.Merge+".", "GitHub checks: "+result.Checks+".",
			"Flux reconciliation: "+result.Reconciliation+".")
		if result.State == "closed" || result.State == "superseded" {
			observation.Release = result.State == "closed"
			return rec.historical(out, result.Reason), observation
		}
		if result.Reconciliation != "applied" {
			out.Phase, out.Message = "waiting-for-git", result.Reason
			return out, observation
		}
		if actualImage != out.ProposedImage || sgDigest(dep.Spec) != step.ExpectedSpec {
			return rec.historical(out, "Flux applied the merge, but the destination fields differ from the reviewed change."), observation
		}
		observation.Admitted = dep.Generation
	} else {
		if rec.Admitted == 0 && dep.Generation == step.BeforeGeneration &&
			dep.ResourceVersion != step.Item.Component.ResourceVersion && actualImage == step.Item.Component.Image {
			observation.Release = true
			return rec.historical(out, "The destination revision changed before admission. Review it again."), observation
		}
		if rec.Rejected && promotionTargetMatches(dep, step) {
			out.Phase, out.Message = "failed", "Kubernetes rejected the image patch. Verify the recorded admission or permission result."
			observation.Release = true
			return out, observation
		}
		if promotionTargetMatches(dep, step) {
			observation.Retryable = rec.Attempted
			return out, observation
		}
		if sgDigest(dep.Spec) != step.ExpectedSpec || actualImage != out.ProposedImage {
			return rec.historical(out, "The destination changed after review. Inspect the current revision before recovering."), observation
		}
		if rec.Admitted == dep.Generation || rec.Admitted == 0 && dep.Generation == step.BeforeGeneration+1 && imageUpdateOwnsField(dep, step) {
			observation.Admitted = dep.Generation
		}
		if observation.Admitted == 0 {
			return out, observation
		}
		out.Checks = append(out.Checks, "Kubernetes accepted the selected image on the reviewed Deployment UID.")
	}
	out.CanReverse = len(rec.Review.Prior.Platforms) > 0 && (step.Stack == nil || rec.StackSynced) &&
		(rec.Admitted == 0 || rec.Admitted == dep.Generation) && !q.protected
	rollout, endpoints := (proposalSession{ctx: q.ctx, clients: q.updates.clients}).health(dep, step.Item.Target.Container, out.ProposedImage, false)
	out.Checks = append(out.Checks, "Deployment rollout: "+rollout+".", "Ready Service endpoints: "+endpoints+".")
	if rollout == "failed" {
		out.Phase, out.Message = "failed", "The selected Deployment rollout failed. Inspect the failure or review the previous image."
		return out, observation
	}
	out.Phase, out.Message = "rolling-out", "Waiting for the destination rollout and runtime verification."
	if rollout != "ready" || endpoints != "ready" && endpoints != "not-applicable" {
		return out, observation
	}
	if err := q.runtime(dep, step.Item.Target.Container, out.ProposedImage, rec.Review.Evidence); err != nil {
		if errors.Is(err, promotionRuntimeMismatch) {
			out.Phase, out.Message = "failed", "Running container digests differ from the reviewed node platform manifests."
		} else {
			out.Checks = append(out.Checks, "Runtime digest and node platform: evidence unavailable.")
		}
		return out, observation
	}
	out.Checks = append(out.Checks, "Runtime digests match the verified platform manifests.")
	route, ready := q.routeVerification(dep, rec.Review.Probes)
	out.Checks = append(out.Checks, route)
	if ready {
		out.Phase, out.Message = "verified", "The destination rollout and running image were verified."
	}
	return out, observation
}

func (q *promotionSession) gitObservation(step imageUpdateStep) (client.WorkloadProposal, bool, error) {
	var out client.WorkloadProposal
	git, err := q.updates.updateProposal()
	if err != nil {
		return out, false, err
	}
	p, err := git.open(step.GitRequest)
	if err != nil {
		return out, false, err
	}
	_, err = git.git.WorkloadPull(q.ctx, p.draft())
	if errors.Is(err, gitvm.ErrWorkloadMissing) {
		return out, true, nil
	}
	if err != nil {
		return out, false, err
	}
	out, err = git.status(step.GitRequest)
	return out, false, err
}

func (rec promotionRecord) historical(out promotionReport, live string) promotionReport {
	out.Phase, out.Message, out.CanReverse = "failed", live, false
	if rec.Outcome != nil {
		out.Phase = rec.Outcome.Phase
		out.Message = rec.Outcome.Message
		out.ProposalURL = rec.Outcome.ProposalURL
		out.Checks = slices.Clone(rec.Outcome.Checks)
		out.Checks = append(out.Checks, "Recorded at "+rec.Outcome.ObservedAt.Format(time.RFC3339)+".", live)
	} else {
		out.Checks = append(out.Checks, live)
	}
	return out
}
