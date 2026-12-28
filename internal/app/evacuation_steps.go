package app

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	policy "k8s.io/api/policy/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/types"
)

const evacuationRoute = "/api/v1/operations/evacuations/"
const evacuationDeadline = 20 * time.Second
const evacuationReviewTTL = 5 * time.Minute

var evacuationWriter = make(chan struct{}, 1)

func (s *Server) registerEvacuations(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET "+evacuationRoute+"preview", false, s.evacuationPreview)
	route("GET "+evacuationRoute+"{id}", false, s.evacuationGet)
	route("POST "+evacuationRoute+"review", true, s.evacuationReview)
	route("POST "+evacuationRoute+"apply", true, s.evacuationApply)
}

func (s *Server) evacuationReadAccess(r *http.Request) error {
	if s.Mode != "local" && s.Mode != "cluster" && !s.allNamespaceAdmin(r) {
		return kube.E(403, "Evacuation requires unrestricted cluster visibility.")
	}
	return nil
}

func (s *Server) evacuationWrites(r *http.Request) bool {
	return s.nodeMaintenance(r) && os.Getenv("CLUSTERDESK_EVACUATIONS") == "true" && s.evacuationStore() != nil
}

func (s *Server) evacuationRequireWrite(r *http.Request) error {
	if err := s.evacuationReadAccess(r); err != nil {
		return err
	}
	if !s.nodeMaintenance(r) || os.Getenv("CLUSTERDESK_EVACUATIONS") != "true" {
		return kube.E(403, "Evacuation writes are disabled or outside this actor's scope.")
	}
	if s.evacuationStore() == nil {
		return kube.E(503, "Evacuation requires durable application storage.")
	}
	return nil
}

func validEvacuationNode(name, uid string) bool {
	return storageValidName(name) && historyUID.MatchString(uid)
}

func (s *Server) evacuationPreview(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.evacuationReadAccess(r); err != nil {
		return err
	}
	query := r.URL.Query()
	node, uid := query.Get("node"), query.Get("uid")
	if len(query) != 2 || len(query["node"]) != 1 || len(query["uid"]) != 1 || !validEvacuationNode(node, uid) {
		return kube.E(400, "Choose a node by name and UID.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), evacuationDeadline)
	defer cancel()
	q, err := newEvacuationLive(ctx, s, h, node, uid)
	if err != nil {
		return err
	}
	out := q.plan().preview
	out.ObservedAt = diagnosticStamp(time.Now())
	out.WritesEnabled = s.evacuationWrites(r)
	active, err := s.evacuationActiveRun()
	if err != nil {
		out.Eligible, out.WritesEnabled = false, false
		out.Findings = append(out.Findings, evacuationFinding("journal-unavailable", "The durable evacuation journal could not be inspected.", "Check application storage and refresh."))
	}
	if active.Id != "" {
		out.Eligible = false
		// Keep the original operator's journal reachable after node removal.
		// The run endpoint independently checks visibility before returning details.
		if active.Owner == s.principal(r).actor {
			out.ActiveRunId = active.Id
		}
		out.Findings = append(out.Findings, evacuationFinding("active-maintenance", "A maintenance run is already active.", "Open the active run or coordinate with its administrator."))
	}
	if q.source.Annotations[evacuationCordonAnnotation] != "" && out.ActiveRunId == "" {
		out.Eligible = false
		out.Findings = append(out.Findings, evacuationFinding("cordon-owner", "The node carries an existing evacuation marker.", "Inspect the recorded maintenance run and current node before starting."))
	}
	return evacuationOutput(ctx, w, out)
}

func evacuationOutput(ctx context.Context, w http.ResponseWriter, v any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	body, err := json.Marshal(v)
	if err != nil {
		return kube.E(502, "Could not encode evacuation evidence.")
	}
	if len(body) > 512<<10 {
		return kube.E(409, "The evacuation evidence exceeds the response limit. Inspect the affected work through its owners.")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_, _ = w.Write(body)
	return nil
}

func (s *Server) evacuationGet(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.evacuationReadAccess(r); err != nil {
		return err
	}
	rec, err := s.evacuationLoad(r.PathValue("id"), s.principal(r).actor)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), evacuationDeadline)
	defer cancel()
	if err := evacuationRunVisibility(ctx, kube.NewClients(s.Cluster.Base, h)); err != nil {
		return err
	}
	if rec.SourceRetired {
		return evacuationOutput(ctx, w, evacuationRunView(&rec))
	}
	q, err := newEvacuationLive(ctx, s, h, rec.Run.Node, rec.Run.UID)
	if err != nil {
		if longhornHTTPCode(err) == 403 {
			return err
		}
		evacuationPause(&rec, evacuationReadFinding("source-node", "Source node", err))
	} else {

		if err := q.observeReceipt(&rec); err != nil {
			return err
		}
		if rec.Run.Status != "stopped" && rec.Run.Status != "returned" && !rec.PendingCordon && !rec.PendingReturn && rec.Attempt == nil && rec.nextPending() < 0 {
			q.finish(&rec)
		}
	}
	return evacuationOutput(ctx, w, evacuationRunView(&rec))
}

// Reconcile a lost return response in the local journal once the exact node
// proves the scheduling switch already happened. This releases the durable
// maintenance lock without a second Kubernetes mutation or a second review.
func (q *evacuationLive) observeReceipt(rec *evacuationRecord) error {
	pending := rec.PendingReturn
	q.observe(rec)
	if !pending || rec.PendingReturn || rec.Run.Status != "returned" {
		return nil
	}
	err := q.s.evacuationSave(rec, false)
	if longhornHTTPCode(err) != http.StatusConflict {
		return err
	}
	latest, reload := q.s.evacuationLoad(rec.Run.Id, rec.Run.Owner)
	if reload != nil {
		return reload
	}
	*rec = latest
	return nil
}

func evacuationRunView(rec *evacuationRecord) client.EvacuationRun {
	out := rec.Run
	out.ObservedAt = diagnosticStamp(time.Now())
	out.Steps = make([]client.EvacuationStep, len(rec.Moves))
	for i := range rec.Moves {
		out.Steps[i] = rec.Moves[i].Step
	}
	return out
}

func evacuationDecode(w http.ResponseWriter, r *http.Request) (client.EvacuationRequest, error) {
	var in client.EvacuationRequest
	if err := decodeLimit(w, r, &in, 4096); err != nil {
		return in, err
	}
	if !validEvacuationNode(in.Node, in.UID) || !evacuationRequestID.MatchString(in.RequestId) ||
		!slices.Contains([]string{"start", "resume", "stop", "return-to-service"}, in.Action) ||
		in.Action == "start" && in.RunId != "" || in.Action != "start" && !evacuationID(in.RunId) {
		return in, kube.E(400, "Choose a valid action, node identity and unique request ID.")
	}
	created(w, in.Node)
	if rec, ok := w.(*activityWriter); ok {
		rec.operation = in.Action
		rec.action = "review"
		if in.Confirm != nil {
			rec.action = "apply"
		}
	}
	return in, nil
}

type evacuationAction struct {
	SourceRetired bool
	Review        client.EvacuationReview
	Live          *evacuationLive
	Record        evacuationRecord
	Plan          evacuationPlan
	Position      int
}

func (a *evacuationAction) stamp() string {
	var nodeRevision string
	if a.Live != nil {
		nodeRevision = a.Live.source.ResourceVersion
	}
	var moves []evacuationMove
	switch a.Review.Action {
	case "start":
		moves = a.Plan.moves
	case "resume":
		if a.Position >= 0 {
			moves = []evacuationMove{a.Plan.moves[a.Position]}
		}
	}
	return setupDigest([]any{nodeRevision, a.Record.Version, a.Record.Moves, a.Record.Attempt, a.Record.Run.Status, a.Record.Run.CordonOwned, a.SourceRetired, moves})
}

func (s *Server) prepareEvacuation(ctx context.Context, r *http.Request, h *http.Client, in client.EvacuationRequest) (evacuationAction, error) {
	a := evacuationAction{Position: -1, Review: client.EvacuationReview{Action: in.Action, Node: in.Node, UID: in.UID, RunId: in.RunId,
		Owner: s.principal(r).actor, Findings: []client.OperationFinding{},
		Recovery: "Review the recorded step and live workload before resuming. Use a separate review to return this node to service."}}
	review := &a.Review
	if in.Action != "start" {
		rec, err := s.evacuationLoad(in.RunId, review.Owner)
		if err != nil {
			return a, err
		}
		if rec.Run.Node != in.Node || rec.Run.UID != in.UID {
			return a, kube.E(409, "The operation targets a different node identity.")
		}
		a.Record = rec
	}
	q, err := newEvacuationLive(ctx, s, h, in.Node, in.UID)
	if err != nil {
		// Stopping changes the journal only and remains possible if a host
		// disappears. The recorded step and cordon ownership stay visible.
		code := longhornHTTPCode(err)
		if in.Action != "stop" || code == http.StatusForbidden || code == http.StatusUnauthorized {
			return a, err
		}
		if q != nil && q.sourceRetired {
			if err := q.checkPermission("get", "nodes", "", "", in.Node); err != nil {
				return a, err
			}
			if err := evacuationRunVisibility(ctx, q.c); err != nil {
				return a, err
			}
			a.SourceRetired = true
		}
	} else {
		a.Live = q
		if in.Action != "start" {
			if err := evacuationRunVisibility(ctx, q.c); err != nil {
				return a, err
			}
			q.observe(&a.Record)
		}
	}
	switch in.Action {
	case "start":
		review.Impact = "Cordon this worker and begin at most one policy-respecting eviction. Review each subsequent move and verify readiness before taking the worker offline."
		active, err := s.evacuationActiveRun()
		if err != nil {
			return a, err
		}
		if active.Id != "" || q.source.Annotations[evacuationCordonAnnotation] != "" {
			review.Findings = append(review.Findings, evacuationFinding("active-maintenance", "A maintenance run or cordon marker already exists.", "Inspect the active run before starting another."))
			break
		}
		a.Plan = q.plan()
		review.Findings = evacuationPlanFindings(a.Plan)
		if !a.Plan.preview.Eligible {
			break
		}
		if !q.source.Spec.Unschedulable {
			if err := q.checkPermission("patch", "nodes", "", "", in.Node); err != nil {
				return a, err
			}
		}
		if err := q.checkEvictions(a.Plan.moves); err != nil {
			return a, err
		}
		review.Eligible = true
	case "stop":
		review.Impact = "Pause new moves. A submitted Kubernetes action may still finish. Keep the cordon and all recorded outcomes."
		review.Eligible = a.Record.Run.Status != "returned"
		if a.SourceRetired {
			review.Impact = "Release the maintenance lock for the removed node identity and retain submitted steps for inspection."
			review.Recovery = "Inspect any submitted moves through their workload controllers. Review the current node as a separate identity."
		}
	case "resume":
		review.Impact = "Reconcile the exact in-flight step and advance at most one next eviction after current disruption, storage and readiness checks."
		rec := &a.Record
		if rec.Run.Status == "returned" || rec.SourceRetired || rec.PendingReturn || rec.Attempt != nil {
			review.Findings = append(review.Findings, rec.Run.Findings...)
			if len(review.Findings) == 0 {
				review.Findings = append(review.Findings, evacuationFinding("run-state", "This run cannot advance in its current state.", "Refresh the operation and inspect the pending step."))
			}
			break
		}
		active, err := s.evacuationActiveRun()
		if err != nil {
			return a, err
		}
		if active.Id != "" && active.Id != rec.Run.Id {
			review.Findings = append(review.Findings, evacuationFinding("active-maintenance", "Another maintenance run is active.", "Finish or recover the other run before resuming."))
			break
		}
		if err := q.checkCordon(rec); err != nil {
			review.Findings = append(review.Findings, evacuationFinding("cordon-changed", "The original cordon state could not be verified.", "Inspect the node and operation before resuming."))
			break
		}
		if f := q.completedFinding(rec); f.Code != "" {
			review.Findings = append(review.Findings, f)
			break
		}
		a.Plan = q.plan()
		review.Findings = evacuationPlanFindings(a.Plan)
		if !a.Plan.preview.Eligible {
			break
		}
		next := rec.nextPending()
		if next >= 0 {
			m := rec.Moves[next]
			a.Position = slices.IndexFunc(a.Plan.moves, func(fresh evacuationMove) bool { return evacuationSameMove(m, fresh) })
			if a.Position < 0 {
				review.Findings = append(review.Findings, evacuationFinding("step-identity", "The next exact pod or its controller changed before submission.", "Inspect the changed workload. Stop this run and complete a separate recovery review if necessary."))
				break
			}
			if err := q.checkEvictions([]evacuationMove{a.Plan.moves[a.Position]}); err != nil {
				return a, err
			}
		} else if len(a.Plan.moves) > 0 {
			review.Findings = append(review.Findings, evacuationFinding("new-source-pods", "New pods appeared on the source after this run was reviewed.", "Inspect the new workloads before taking the worker offline."))
			break
		}
		if rec.PendingCordon {
			if err := q.checkPermission("patch", "nodes", "", "", in.Node); err != nil {
				return a, err
			}
		}
		review.Eligible = true
	case "return-to-service":
		review.Impact = "Re-enable scheduling on the same node that this run cordoned after node readiness, application endpoints and known attached volumes pass inspection."
		if a.Record.Run.Status != "stopped" && a.Record.Run.Status != "returned" && !a.Record.PendingReturn && a.Record.nextPending() < 0 && a.Record.Attempt == nil {
			q.finish(&a.Record)
		}
		review.Findings = q.returnFindings(&a.Record)
		if len(review.Findings) > 0 {
			break
		}
		if err := q.checkPermission("patch", "nodes", "", "", in.Node); err != nil {
			return a, err
		}
		review.Eligible = true
	}
	return a, nil
}

func evacuationPlanFindings(plan evacuationPlan) []client.OperationFinding {
	out := append([]client.OperationFinding{}, plan.preview.Findings...)
	codes := map[string]bool{}
	for _, f := range out {
		codes[f.Code] = true
	}
	for _, group := range plan.preview.Groups {
		for _, pod := range group.Pods {
			for _, f := range pod.Findings {
				if codes[f.Code] || len(out) >= 32 {
					continue
				}
				codes[f.Code] = true
				f.Message = group.Namespace + "/" + pod.Name + ": " + f.Message
				out = append(out, f)
			}
		}
	}
	return out
}

func evacuationRunVisibility(ctx context.Context, c *kube.Clients) error {
	allowed, err := c.Review(ctx, auth.ResourceAttributes{Version: "v1", Verb: "list", Resource: "pods"})
	if err != nil {
		return diagnosticReadError(err, "Could not verify cluster-wide pod visibility for the evacuation run.")
	}
	if !allowed {
		return kube.E(403, "Evacuation run evidence requires cluster-wide pod visibility.")
	}
	return nil
}

func (q *evacuationLive) checkPermission(verb, resource, subresource, ns, name string) error {
	allowed, err := q.c.Review(q.ctx, auth.ResourceAttributes{Version: "v1", Verb: verb, Resource: resource, Subresource: subresource, Namespace: ns, Name: name})
	if err != nil {
		return diagnosticReadError(err, "Kubernetes could not verify the requested maintenance permission.")
	}
	if !allowed {
		return kube.E(403, "Kubernetes denied the required "+verb+" permission on "+resource+strings.TrimSuffix("/"+subresource, "/")+".")
	}
	return nil
}

func (q *evacuationLive) checkEvictions(moves []evacuationMove) error {
	if len(moves) == 0 {
		return nil
	}
	res, err := q.c.Discover(q.ctx, core.SchemeGroupVersion)
	if err != nil {
		return diagnosticReadError(err, "Could not verify the Kubernetes eviction API.")
	}
	if !slices.ContainsFunc(res.APIResources, func(r meta.APIResource) bool {
		return r.Name == "pods/eviction" && r.Namespaced && r.Kind == "Eviction" && r.Group == "policy" && r.Version == "v1" && slices.Contains(r.Verbs, "create")
	}) {
		return kube.E(409, "The policy/v1 pod eviction API is missing or unsupported.")
	}
	seen := map[string]bool{}
	for _, m := range moves {
		if seen[m.Step.Namespace] {
			continue
		}
		if err := q.checkPermission("create", "pods", "eviction", m.Step.Namespace, ""); err != nil {
			return err
		}
		seen[m.Step.Namespace] = true
	}
	return nil
}

func (s *Server) evacuationBinding(a evacuationAction, in client.EvacuationRequest, expires int) string {
	return signReview([]any{"evacuation/v1", s.Cluster.Base, a.Review.Owner, in, a.stamp(), expires})
}

func (s *Server) evacuationReview(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.evacuationRequireWrite(r); err != nil {
		return err
	}
	in, err := evacuationDecode(w, r)
	if err != nil {
		return err
	}
	if in.Confirm != nil {
		return kube.E(400, "Request a review before supplying a confirmation.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), evacuationDeadline)
	defer cancel()
	a, err := s.prepareEvacuation(ctx, r, h, in)
	if err != nil {
		return err
	}
	if a.Review.Eligible {
		expires := int(time.Now().Add(evacuationReviewTTL).Unix())
		a.Review.Confirm = &client.StorageConfirm{Name: in.Node, Expires: expires, Token: s.evacuationBinding(a, in, expires)}
	}
	return evacuationOutput(ctx, w, a.Review)
}

func (s *Server) evacuationApply(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if err := s.evacuationRequireWrite(r); err != nil {
		return err
	}
	if r.Header.Get("X-ClusterDesk-Request") != "1" {
		return kube.E(403, "The maintenance request header is required.")
	}
	in, err := evacuationDecode(w, r)
	if err != nil {
		return err
	}
	stale := kube.E(409, "The reviewed action, placement or live revision changed. Review the operation again.")
	if in.Confirm == nil || in.Confirm.Name != in.Node {
		return stale
	}
	ctx, cancel := context.WithTimeout(r.Context(), evacuationDeadline)
	defer cancel()
	select {
	case evacuationWriter <- struct{}{}:
		defer func() { <-evacuationWriter }()
	case <-ctx.Done():
		return ctx.Err()
	}
	fingerprint := setupDigest(in)
	actor := s.principal(r).actor
	replay, err := s.evacuationReplay(actor, in.RequestId, fingerprint)
	if err != nil {
		return err
	}
	if replay != nil {
		if live, err := newEvacuationLive(ctx, s, h, replay.Run.Node, replay.Run.UID); err == nil {
			if err := evacuationRunVisibility(ctx, live.c); err != nil {
				return err
			}
			if err := live.observeReceipt(replay); err != nil {
				return err
			}
		} else if longhornHTTPCode(err) == 403 {
			return err
		}
		return evacuationOutput(ctx, w, evacuationRunView(replay))
	}
	confirm := in.Confirm
	in.Confirm = nil
	now := time.Now()
	if confirm.Expires <= int(now.Unix()) || confirm.Expires > int(now.Add(evacuationReviewTTL).Unix()) {
		return stale
	}
	a, err := s.prepareEvacuation(ctx, r, h, in)
	if err != nil {
		return err
	}
	if !a.Review.Eligible || !hmac.Equal([]byte(confirm.Token), []byte(s.evacuationBinding(a, in, confirm.Expires))) {
		return stale
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	rec := &a.Record
	create := in.Action == "start"
	if create {
		rec.Scope = s.evacuationPrefix()
		rec.Run = client.EvacuationRun{Id: deskID(), Node: in.Node, UID: in.UID, Owner: actor, Status: "running", OriginallyCordoned: a.Live.source.Spec.Unschedulable,
			Findings: []client.OperationFinding{}, NextAction: "Verifying the source cordon and first workload move."}
		rec.Moves = a.Plan.moves
		rec.PendingCordon = !rec.Run.OriginallyCordoned
	}
	if err := evacuationActionRecord(rec, in.RequestId, fingerprint); err != nil {
		return err
	}
	switch in.Action {
	case "stop":
		rec.Run.Status, rec.Run.NextAction = "stopped", "Inspect remaining and submitted steps. Review resume or return to service when ready."
		if a.SourceRetired {
			rec.SourceRetired = true
			rec.Run.CordonOwned, rec.PendingCordon, rec.PendingReturn = false, false, false
			f := evacuationFinding("source-node-retired", "The original node identity no longer exists.", "Inspect any submitted moves through their workload controllers.")
			rec.Run.NextAction = f.NextStep
			rec.Run.Findings = append(rec.Run.Findings, f)
		}
	case "return-to-service":
		rec.PendingReturn = true
	case "resume":
		rec.Run.Status = "running"
	}
	if err := s.evacuationSave(rec, create); err != nil {
		return err
	}
	if in.Action != "stop" {
		err = a.Live.apply(rec, in.Action, a.Plan, a.Position)
		if err != nil {
			return err
		}
	}
	if rec, ok := w.(*activityWriter); ok {
		rec.action += "/" + a.Record.Run.Status
	}
	return evacuationOutput(context.WithoutCancel(ctx), w, evacuationRunView(rec))
}

func evacuationSameMove(prior, current evacuationMove) bool {
	return prior.Step.UID == current.Step.UID && prior.Step.Name == current.Step.Name && prior.Step.Namespace == current.Step.Namespace &&
		prior.NamespaceUID == current.NamespaceUID && prior.Step.ControllerUid == current.Step.ControllerUid && prior.PodControllerUID == current.PodControllerUID
}

func (q *evacuationLive) checkCordon(rec *evacuationRecord) error {
	if externallyManaged(q.source.ObjectMeta) || len(q.source.OwnerReferences) > 0 {
		return kube.E(409, "The node became externally managed.")
	}
	if rec.Run.OriginallyCordoned && q.source.Spec.Unschedulable && q.source.Annotations[evacuationCordonAnnotation] == "" ||
		rec.ownsCordon(q.source) ||
		rec.PendingCordon && !q.source.Spec.Unschedulable && q.source.Annotations[evacuationCordonAnnotation] == "" {
		return nil
	}
	return kube.E(409, "The reviewed cordon state changed.")
}

func (q *evacuationLive) patchCordon(rec *evacuationRecord, cordon bool) error {
	n := q.source
	if err := q.checkCordon(rec); err != nil {
		return err
	}
	if cordon && (n.Spec.Unschedulable || n.Annotations[evacuationCordonAnnotation] != "") || !cordon && !rec.ownsCordon(n) {
		return kube.E(409, "The node does not have the reviewed cordon state.")
	}
	var marker any
	if cordon {
		marker = rec.Run.Id
	}
	patch, _ := json.Marshal(map[string]any{
		"metadata": map[string]any{"uid": n.UID, "resourceVersion": n.ResourceVersion, "annotations": map[string]any{evacuationCordonAnnotation: marker}},
		"spec":     map[string]any{"unschedulable": cordon},
	})
	expectedSpec := n.Spec.DeepCopy()
	expectedSpec.Unschedulable = cordon
	expectedAnnotations := maps.Clone(n.Annotations)
	if expectedAnnotations == nil {
		expectedAnnotations = map[string]string{}
	}
	if cordon {
		expectedAnnotations[evacuationCordonAnnotation] = rec.Run.Id
	} else {
		delete(expectedAnnotations, evacuationCordonAnnotation)
	}
	for _, dry := range []bool{true, false} {
		opts := meta.PatchOptions{FieldManager: "cluster-desk-evacuation"}
		if dry {
			opts.DryRun = []string{meta.DryRunAll}
		}
		got, err := q.api.Nodes().Patch(q.ctx, n.Name, types.MergePatchType, patch, opts)
		if err != nil {
			return diagnosticReadError(err, "Kubernetes did not confirm the requested node scheduling state.")
		}
		if !diagnosticIdentity(got, "", n.Name) || got.UID != n.UID || !equality.Semantic.DeepEqual(got.Spec, *expectedSpec) ||
			!maps.Equal(got.Annotations, expectedAnnotations) || !maps.Equal(got.Labels, n.Labels) ||
			!equality.Semantic.DeepEqual(got.Finalizers, n.Finalizers) ||
			externallyManaged(got.ObjectMeta) || len(got.OwnerReferences) > 0 {
			return kube.E(409, "The node response did not match the reviewed scheduling state.")
		}
		if !dry {
			q.source = got
		}
	}
	return nil
}

func (q *evacuationLive) apply(rec *evacuationRecord, action string, plan evacuationPlan, pos int) error {
	if action == "return-to-service" {
		if err := q.patchCordon(rec, false); err != nil {
			evacuationPause(rec, evacuationFinding("uncordon-unconfirmed", "Kubernetes did not confirm the return to service.", "Refresh the same node and inspect the scheduling state."))
		} else {
			rec.PendingReturn, rec.Run.CordonOwned = false, false
			rec.Run.Status, rec.Run.NextAction = "returned", "The node accepts new scheduling assignments."
			rec.Run.Findings = []client.OperationFinding{}
		}
		return q.s.evacuationSave(rec, false)
	}
	if rec.PendingCordon {
		if err := q.patchCordon(rec, true); err != nil {
			evacuationPause(rec, evacuationFinding("cordon-unconfirmed", "Kubernetes did not confirm the cordon.", "Refresh the same node and review resume after checking the scheduling state."))
			return q.s.evacuationSave(rec, false)
		}
		rec.PendingCordon, rec.Run.CordonOwned = false, true
		if err := q.s.evacuationSave(rec, false); err != nil {
			return err
		}
	}
	if err := q.checkCordon(rec); err != nil {
		evacuationPause(rec, evacuationFinding("cordon-changed", "The original cordon changed before the next move.", "Review the node and restore safe scheduling state."))
		return q.s.evacuationSave(rec, false)
	}
	if next := rec.nextPending(); next >= 0 {
		if action == "start" {
			pos = 0
		}
		if pos < 0 || pos >= len(plan.moves) {
			return kube.E(409, "No reviewed step is available for this action.")
		}
		return q.advance(rec, next, plan.moves[pos])
	}
	q.finish(rec)
	return q.s.evacuationSave(rec, false)
}

func (q *evacuationLive) advance(rec *evacuationRecord, index int, reviewed evacuationMove) error {
	// Discard pre-cordon evidence. Recheck all current assignments and
	// disruption/attachment state immediately before attempting the exact pod.
	q.controllers = map[[4]string]evacuationOwner{}
	q.namespaces = map[string]*core.Namespace{}
	q.services = map[string]diagnosticList[core.Service]{}
	q.policies = map[string]diagnosticList[policy.PodDisruptionBudget]{}
	q.attachments = nil
	source, err := q.api.Nodes().Get(q.ctx, rec.Run.Node, meta.GetOptions{})
	if err != nil || !diagnosticIdentity(source, "", rec.Run.Node) || string(source.UID) != rec.Run.UID {
		evacuationPause(rec, evacuationFinding("source-node", "The live source node identity could not be verified.", "Inspect the original node before continuing."))
		return q.s.evacuationSave(rec, false)
	}
	q.source = source
	if err := q.checkCordon(rec); err != nil {
		evacuationPause(rec, evacuationFinding("cordon-changed", "The reviewed cordon no longer matches the source.", "Inspect the node and stop or recover the operation."))
		return q.s.evacuationSave(rec, false)
	}
	if f := q.completedFinding(rec); f.Code != "" {
		evacuationPause(rec, f)
		return q.s.evacuationSave(rec, false)
	}
	plan := q.plan()
	pos := slices.IndexFunc(plan.moves, func(m evacuationMove) bool { return evacuationSameMove(rec.Moves[index], m) })
	if !plan.preview.Eligible || pos < 0 || setupDigest(plan.moves[pos]) != setupDigest(reviewed) {
		rec.Run.Findings = evacuationPlanFindings(plan)
		rec.Run.Status, rec.Run.NextAction = "paused", "Resolve current placement, disruption and storage blockers before resuming."
		if len(rec.Run.Findings) == 0 {
			rec.Run.Findings = append(rec.Run.Findings, evacuationFinding("step-stale", "The exact next target changed after review.", "Inspect the workload identity and review again."))
		}
		return q.s.evacuationSave(rec, false)
	}
	m := plan.moves[pos]
	if m.Migration || m.PodControllerUID == "" {
		evacuationPause(rec, evacuationFinding("migration-blocked", "The next target is outside the UID-preconditioned pod eviction path.", "Inspect the target controller before continuing."))
		return q.s.evacuationSave(rec, false)
	}
	if err := q.checkEvictions([]evacuationMove{m}); err != nil {
		evacuationPause(rec, evacuationReadFinding("eviction", "Pod eviction permission", err))
		return q.s.evacuationSave(rec, false)
	}
	pods := q.controllerPods(&m)
	if pods.state != "available" {
		evacuationPause(rec, evacuationFinding("controller-pods-"+pods.state, "Original controller pod evidence is "+pods.state+".", "Restore the live pod inventory before resuming."))
		return q.s.evacuationSave(rec, false)
	}
	before := []string{}
	for _, p := range pods.items {
		if diagnosticTerminal(&p) {
			continue
		}
		if !evacuationReady(&p) {
			evacuationPause(rec, evacuationFinding("controller-pods-changing", "A pod under the same controller is changing or has become unavailable.", "Wait for stable replicas before another disruption."))
			return q.s.evacuationSave(rec, false)
		}
		before = append(before, string(p.UID))
	}
	live, err := q.api.Pods(m.Step.Namespace).Get(q.ctx, m.Step.Name, meta.GetOptions{})
	if err != nil || !diagnosticIdentity(live, m.Step.Namespace, m.Step.Name) || string(live.UID) != m.Step.UID || live.ResourceVersion != m.Revision ||
		live.Spec.NodeName != rec.Run.Node || externallyManaged(live.ObjectMeta) || !evacuationReady(live) || !slices.Contains(before, m.Step.UID) {
		evacuationPause(rec, evacuationFinding("pod-stale", "The reviewed pod changed before submission.", "Refresh the exact pod identity and review again."))
		return q.s.evacuationSave(rec, false)
	}
	m.Step.Status, m.Step.Detail = "submitted", "Eviction intent recorded. Waiting for Kubernetes and the original controller."
	rec.Moves[index] = m
	rec.Attempt = &evacuationAttempt{Index: index, At: time.Now().Unix(), Before: before, Revision: m.Revision}
	rec.Run.Status, rec.Run.NextAction = "running", "Inspect the original pod and its replacement before the next move."
	rec.Run.Findings = []client.OperationFinding{}
	if err := q.s.evacuationSave(rec, false); err != nil {
		return err
	}
	eviction := &policy.Eviction{TypeMeta: meta.TypeMeta{APIVersion: "policy/v1", Kind: "Eviction"}, ObjectMeta: meta.ObjectMeta{Name: live.Name, Namespace: live.Namespace},
		DeleteOptions: &meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &live.UID, ResourceVersion: &live.ResourceVersion}}}
	// Disable client-go Retry-After retries for writes. An ambiguous response
	// must pass durable readback before another attempt can be reviewed.
	err = evacuationEvict(q, eviction)
	if err == nil {
		return nil
	}
	code := longhornHTTPCode(kube.SDKError(err))
	rec.Attempt.Rejected = slices.Contains([]int{http.StatusTooManyRequests, http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity}, code)
	switch {
	case code == http.StatusTooManyRequests:
		rec.wait("paused", "Kubernetes refused the eviction because disruption allowance changed.", "disruption-refused", "Wait for the policy to allow a move and review resume.")
	case rec.Attempt.Rejected:
		rec.wait("paused", "Kubernetes refused the reviewed eviction.", "eviction-refused", "Check the policy, authorization and exact pod revision before resuming.")
	default:
		rec.wait("submitted", "The eviction response was unconfirmed. Inspect the original pod before retrying.", "eviction-unconfirmed", "Refresh to reconcile the saved intent against the original pod and its replacement.")
	}
	return q.s.evacuationSave(rec, false)
}

func evacuationEvict(q *evacuationLive, eviction *policy.Eviction) error {
	api, err := q.c.CoreV1()
	if err != nil {
		return err
	}
	return api.RESTClient().Post().MaxRetries(0).Namespace(eviction.Namespace).Resource("pods").
		Name(eviction.Name).SubResource("eviction").Body(eviction).Do(q.ctx).Error()
}

func (q *evacuationLive) sourcePods() diagnosticList[core.Pod] {
	return diagnosticPodList(q.ctx, q.api, diagnosticAccess{scopes: []string{""}}, fields.OneTermEqualSelector("spec.nodeName", q.source.Name),
		func(p *core.Pod) bool { return p.Spec.NodeName == q.source.Name }, evacuationProjectPods)
}

func (q *evacuationLive) finish(rec *evacuationRecord) {
	if !q.source.Spec.Unschedulable || q.checkCordon(rec) != nil {
		evacuationPause(rec, evacuationFinding("cordon-changed", "The node is not under the reviewed cordon.", "Inspect the node before taking it offline."))
		return
	}
	page := q.sourcePods()
	if page.state != "available" {
		evacuationPause(rec, evacuationFinding("source-pods-"+page.state, "Remaining source workload evidence is "+page.state+".", "Restore visibility before taking this worker offline."))
		return
	}
	for _, p := range page.items {
		if !diagnosticTerminal(&p) && !q.readOwner(&p).remaining {
			evacuationPause(rec, evacuationFinding("source-workload-remains", "An application pod still occupies the source node.", "Inspect current workloads and complete recovery before taking the source offline."))
			return
		}
	}
	if f := q.completedFinding(rec); f.Code != "" {
		evacuationPause(rec, f)
		return
	}
	if len(q.source.Status.VolumesAttached) > 0 || len(q.source.Status.VolumesInUse) > 0 {
		evacuationPause(rec, evacuationFinding("source-storage-pending", "The source node still reports attached or in-use storage.", "Wait for the source kubelet and CSI driver to confirm detachment before taking the worker offline."))
		return
	}
	rec.Run.Status, rec.Run.NextAction = "ready-for-maintenance", "Begin host maintenance. Review return to service after the worker is Ready."
	rec.Run.Findings = []client.OperationFinding{}
}

func (q *evacuationLive) returnFindings(rec *evacuationRecord) []client.OperationFinding {
	out := []client.OperationFinding{}
	if rec.SourceRetired || rec.Run.OriginallyCordoned || !rec.ownsCordon(q.source) || externallyManaged(q.source.ObjectMeta) || len(q.source.OwnerReferences) > 0 || rec.PendingCordon {
		return append(out, evacuationFinding("original-cordon", "This run does not own the current cordon on the original node.", "Use the existing scheduling owner to review this node."))
	}
	if rec.Attempt != nil || rec.Run.Status != "ready-for-maintenance" && rec.Run.Status != "stopped" && !rec.PendingReturn {
		return append(out, evacuationFinding("run-incomplete", "An evacuation move may still be in flight.", "Wait for the current move to reconcile. Stop or finish the evacuation before return."))
	}
	if diagnosticNodeSummary(q.source).Ready != "Ready" {
		return append(out, evacuationFinding("node-readiness", "The original node has not returned to Ready.", "Check worker health and refresh before re-enabling scheduling."))
	}
	pods := q.sourcePods()
	if pods.state != "available" {
		return append(out, evacuationFinding("return-pods-"+pods.state, "Source pod evidence is "+pods.state+".", "Restore node workload inventory before re-enabling scheduling."))
	}
	for i := range pods.items {
		p := &pods.items[i]
		if !diagnosticTerminal(p) && !evacuationReady(p) {
			return append(out, evacuationFinding("return-pod-health", "A pod on the returning node has not recovered.", "Check node-local services and workload readiness before uncordoning."))
		}
	}
	if f := q.completedFinding(rec); f.Code != "" {
		return append(out, f)
	}
	return out
}

// Completion records what was observed at each move. Before another
// disruption, shutdown or uncordon, prove those same paths still work.
func (q *evacuationLive) completedFinding(rec *evacuationRecord) client.OperationFinding {
	for i := range rec.Moves {
		m := &rec.Moves[i]
		if m.Step.Status != "completed" {
			continue
		}
		p, err := q.api.Pods(m.Step.Namespace).Get(q.ctx, m.Step.Replacement, meta.GetOptions{})
		if err != nil {
			return evacuationReadFinding("completed-replacement", "Previously verified replacement", err)
		}
		unready := evacuationFinding("completed-workload-health", "An earlier replacement or application controller changed or has become unavailable.", "Verify the earlier workload and its live owner before continuing.")
		if !diagnosticIdentity(p, m.Step.Namespace, m.Step.Replacement) || !evacuationReady(p) || p.Spec.NodeName != m.Step.Destination || string(p.UID) != m.ReplacementUID {
			return unready
		}
		owner := q.readOwner(p)
		if owner.uid != m.Step.ControllerUid || owner.namespaceUID != m.NamespaceUID || owner.lineage != m.Lineage || owner.generation != m.WorkloadGeneration || len(owner.findings) > 0 {
			return unready
		}
		destination, err := q.api.Nodes().Get(q.ctx, p.Spec.NodeName, meta.GetOptions{})
		if err != nil {
			return evacuationReadFinding("completed-node", "Previously verified replacement node", err)
		}
		if !diagnosticIdentity(destination, "", p.Spec.NodeName) || string(destination.UID) != m.DestinationUID || destination.Name == q.source.Name || len(evacuationNodeFindings(q.source, destination)) > 0 {
			return evacuationFinding("completed-node-health", "An earlier replacement's destination changed or became unavailable.", "Verify the destination node identity and readiness before continuing.")
		}
		for _, v := range m.Volumes {
			if f := q.verifyAttachment(m, v, p); f.Code != "" {
				return f
			}
		}
		if f := q.endpointFinding(m, p); f.Code != "" {
			return f
		}
	}
	return client.OperationFinding{}
}
