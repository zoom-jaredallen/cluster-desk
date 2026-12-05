package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
)

const rolloutRestartedAt = "kubectl.kubernetes.io/restartedAt"

var rolloutStale = kube.E(409, "The rollout or a reviewed revision changed, or the confirmation expired. Refresh and review again.")

type rolloutBinding struct {
	Actor, Cluster, Namespace, Kind, Name string
	Intent                                client.RolloutChange
	Live, Previous, Current               storageVersion
	Expires                               int
}

func (v rolloutBinding) token() string {
	return signReview([]any{"workload-rollout/v1", v})
}

type rolloutPatch struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value"`
}

type rolloutPlan struct {
	target            *u.Unstructured
	want              *u.Unstructured
	operations        []rolloutPatch
	previous, current storageVersion
	revision          string
	impact            []string
}

func (p *rolloutPlan) add(path string, value any) {
	p.operations = append(p.operations, rolloutPatch{"add", path, value})
}

func (s *Server) rolloutChange(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.rolloutCanWrite(r) {
		return kube.E(403, "Rollout changes require administrator access to this namespace.")
	}
	var in client.RolloutChange
	if err := decodeLimit(w, r, &in, 8<<10); err != nil {
		return err
	}
	if in.TargetGeneration < 1 {
		return kube.E(400, "Select the current workload generation.")
	}
	switch in.Operation {
	case "restart":
		if in.RevisionName != "" || in.RevisionUid != "" || in.RevisionVersion != "" {
			return kube.E(400, "Remove revision fields from the restart request.")
		}
	case "rollback":
		if r.PathValue("kind") != "Deployment" || !storageValidName(in.RevisionName) ||
			in.RevisionVersion == "" || len(in.RevisionVersion) > 128 || in.RevisionUid == "" || len(in.RevisionUid) > 128 {
			return kube.E(400, "Select an earlier Deployment revision and its identity.")
		}
	default:
		return kube.E(400, "Choose restart or rollback.")
	}
	if in.TargetUid == "" || len(in.TargetUid) > 128 {
		return kube.E(400, "Supply the selected workload identity.")
	}
	if recorder, ok := w.(*activityWriter); ok {
		recorder.action, recorder.operation = "review", in.Operation
		if in.Confirm != nil {
			recorder.action = "apply"
		}
	}
	q, err := s.openRollout(r, h)
	if err != nil {
		return err
	}
	created(w, q.name)
	ctx := r.Context()
	now := time.Now()
	confirm := in.Confirm
	in.Confirm = nil
	binding := rolloutBinding{
		Actor: s.principal(r).actor, Cluster: s.Cluster.Base, Namespace: q.ns, Kind: q.kind.kind, Name: q.name,
		Intent: in, Expires: int(now.Add(storageReviewLife).Unix()),
	}
	if confirm != nil {
		if confirm.Name != q.name || len(confirm.Token) != sha256.Size*2 ||
			confirm.Expires <= int(now.Unix()) || confirm.Expires > binding.Expires {
			return rolloutStale
		}
		binding.Expires = confirm.Expires
	}
	stamp := now.UTC().Format(time.RFC3339Nano)
	resolve := func() (rolloutPlan, error) {
		plan, err := q.plan(ctx, in, stamp)
		if err == nil {
			binding.Live, binding.Previous, binding.Current = storageRevision(plan.target), plan.previous, plan.current
		}
		return plan, err
	}
	plan, err := resolve()
	if err != nil {
		return err
	}
	token := binding.token()
	if confirm != nil && !hmac.Equal([]byte(confirm.Token), []byte(token)) {
		return rolloutStale
	}
	if err := q.execute(ctx, plan, true); err != nil {
		return err
	}
	result := client.RolloutChangeResult{
		Namespace: q.ns, Kind: q.kind.kind, Name: q.name, UID: in.TargetUid,
		Operation: in.Operation, Revision: plan.revision, Impact: plan.impact,
	}
	if confirm == nil {
		result.State, result.Token, result.Expires = "review", token, &binding.Expires
		output(w, 200, result)
		return nil
	}

	// Admission neither reserves the workload nor freezes its revision history.
	plan, err = resolve()
	if err != nil {
		return err
	}
	if time.Now().Unix() >= int64(binding.Expires) || !hmac.Equal([]byte(confirm.Token), []byte(binding.token())) {
		return rolloutStale
	}
	if err := q.execute(ctx, plan, false); err != nil {
		return err
	}
	result.State = "accepted"
	output(w, 202, result)
	return nil
}

func (q rolloutRequest) plan(ctx context.Context, in client.RolloutChange, stamp string) (rolloutPlan, error) {
	var plan rolloutPlan
	allowed, err := q.mayPatch(ctx)
	if err != nil {
		return plan, rolloutReadError(err, "Could not verify Kubernetes permission for this rollout.")
	}
	if !allowed {
		return plan, kube.E(403, "Kubernetes denied permission to change this workload.")
	}
	v, err := q.fetch(ctx, q.kind, q.name)
	if err != nil {
		return plan, err
	}
	if string(v.GetUID()) != in.TargetUid || v.GetGeneration() != int64(in.TargetGeneration) {
		return plan, rolloutStale
	}
	view, err := rolloutObserve(v)
	if err != nil {
		return plan, err
	}
	if reason := rolloutProtected(view); reason != "" {
		return plan, kube.E(409, reason)
	}
	plan.target, plan.want = v, v.DeepCopy()
	plan.operations = []rolloutPatch{
		{"test", "/metadata/uid", v.GetUID()},
		{"test", "/metadata/resourceVersion", v.GetResourceVersion()},
	}
	plan.impact = []string{"Kubernetes will reconcile the changed Pod template using the controller’s update strategy. Watch readiness and failing Pods."}
	if view.workload.Strategy == "Recreate" {
		plan.impact = append(plan.impact, "The Recreate strategy can stop all existing replicas before it starts replacements.")
	}
	if q.kind.kind == "StatefulSet" {
		plan.impact = append(plan.impact, "A StatefulSet rolling update respects any configured partition and may update only some Pods.")
	}
	if in.Operation == "restart" {
		err := plan.planRestart(stamp)
		return plan, err
	}
	return q.planRollback(ctx, plan, view, in)
}

func (p *rolloutPlan) planRestart(stamp string) error {
	template, found, err := u.NestedMap(p.target.Object, "spec", "template")
	if err != nil || !found || template == nil {
		return kube.E(409, "Kubernetes returned an incomplete Pod template.")
	}
	_, hasMetadata, err := u.NestedMap(template, "metadata")
	if err != nil {
		return kube.E(409, "Kubernetes returned invalid Pod template metadata.")
	}
	annotations, hasAnnotations, err := u.NestedMap(template, "metadata", "annotations")
	if err != nil {
		return kube.E(409, "Kubernetes returned invalid Pod template annotations.")
	}
	fields := []string{"spec", "template", "metadata"}
	path := "/spec/template/metadata"
	var value any = object{"annotations": object{rolloutRestartedAt: stamp}}
	if hasMetadata {
		fields = append(fields, "annotations")
		path += "/annotations"
		value = object{rolloutRestartedAt: stamp}
	}
	if hasAnnotations && annotations != nil {
		fields = append(fields, rolloutRestartedAt)
		path += "/kubectl.kubernetes.io~1restartedAt"
		value = stamp
	}
	p.add(path, value)
	if err := u.SetNestedField(p.want.Object, value, fields...); err != nil {
		return kube.E(409, "Kubernetes returned invalid Pod template metadata.")
	}
	p.impact = append(p.impact, "Restart requests replacement Pods using the existing template settings.")
	return nil
}

func (q rolloutRequest) planRollback(ctx context.Context, plan rolloutPlan, view rolloutSnapshot, in client.RolloutChange) (rolloutPlan, error) {
	history := q.revisions(ctx, view)
	if history.err != nil {
		return plan, rolloutReadError(history.err, "Could not verify complete and unambiguous Deployment revision history.")
	}
	rs, ok := history.sets[in.RevisionName]
	number := rolloutNumber(rs.Annotations[deploymentRevision])
	if !ok || string(rs.UID) != in.RevisionUid || rs.ResourceVersion != in.RevisionVersion || number == 0 ||
		number >= rolloutNumber(view.currentRevision) || externallyManaged(rs.ObjectMeta) {
		return plan, rolloutStale
	}
	raw, err := q.fetch(ctx, rolloutKind{"ReplicaSet", "replicasets"}, rs.Name)
	if err != nil {
		if rolloutReadState(err, false) == "missing" {
			return plan, rolloutStale
		}
		return plan, err
	}
	owned, _ := view.owner().owns(raw)
	if !owned || raw.GetDeletionTimestamp() != nil || storageRevision(raw) != storageRevision(&rs) ||
		raw.GetAnnotations()[deploymentRevision] != rs.Annotations[deploymentRevision] ||
		!view.selector.Matches(labels.Set(raw.GetLabels())) ||
		!view.selector.Matches(labels.Set(rs.Spec.Template.Labels)) {
		return plan, rolloutStale
	}
	template, found, err := u.NestedMap(raw.Object, "spec", "template")
	containers, _, containerErr := u.NestedSlice(template, "spec", "containers")
	if err != nil || containerErr != nil || !found || len(containers) == 0 {
		return plan, kube.E(409, "The earlier ReplicaSet has an incomplete Pod template.")
	}
	u.RemoveNestedField(template, "metadata", "labels", apps.DefaultDeploymentUniqueLabelKey)
	currentTemplate, _, err := u.NestedMap(plan.target.Object, "spec", "template")
	if err != nil || equality.Semantic.DeepEqual(currentTemplate, template) {
		return plan, kube.E(409, "The selected revision does not provide a different Pod template.")
	}
	// Replace only the Pod template. Read and patch the JSON through the
	// official Apps client to retain fields the pinned types cannot express.
	if err := u.SetNestedMap(plan.want.Object, template, "spec", "template"); err != nil {
		return plan, kube.E(409, "The earlier ReplicaSet has an invalid Pod template.")
	}
	plan.add("/spec/template", template)
	plan.previous, plan.current = storageRevision(&rs), storageRevision(history.current)
	plan.revision = rs.Annotations[deploymentRevision]
	plan.impact = append(plan.impact, "Rollback restores the entire selected Pod template, including container settings and volume references.")
	return plan, nil
}

func (q rolloutRequest) execute(ctx context.Context, p rolloutPlan, dry bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	body, err := json.Marshal(p.operations)
	if err != nil {
		return kube.E(500, "Could not prepare the rollout patch.")
	}
	request := q.apps.RESTClient().Patch(types.JSONPatchType).Namespace(q.ns).Resource(q.kind.resource).Name(q.name).
		Param("fieldManager", "cluster-desk-rollouts").Param("fieldValidation", meta.FieldValidationStrict).Body(body)
	if dry {
		request.Param("dryRun", meta.DryRunAll)
	}
	data, err := request.DoRaw(ctx)
	if dry && ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if dry {
			return rolloutReadError(err, "Kubernetes did not admit the rollout dry run. Check access and admission policy.")
		}
		return rolloutReadError(err, "The rollout change was not confirmed. Inspect the live workload before retrying.")
	}
	var got u.Unstructured
	if err := got.UnmarshalJSON(data); err == nil && rolloutIdentity(&got, q.ns, q.name) && got.GetKind() == q.kind.kind &&
		got.GetAPIVersion() == "apps/v1" && rolloutMetadataAdmitted(p.want, &got) &&
		equality.Semantic.DeepEqual(p.want.GetFinalizers(), got.GetFinalizers()) &&
		equality.Semantic.DeepEqual(p.want.Object["spec"], got.Object["spec"]) {
		return nil
	}
	if dry {
		return kube.E(409, "Admission changed the reviewed workload. Check cluster policy and review again.")
	}
	return kube.E(502, "Kubernetes returned an unexpected result. Inspect the live workload before retrying.")
}

// Kubernetes exposes the internal DaemonSet template generation through an
// apps/v1 annotation. A restart can advance it once, even on server dry run.
// Keep the original review immutable and compare all other metadata as usual.
func rolloutMetadataAdmitted(want, got *u.Unstructured) bool {
	if storageAdmitted(want, got) {
		return true
	}
	if want.GetKind() != "DaemonSet" {
		return false
	}
	annotations := want.GetAnnotations()
	n, err := strconv.ParseInt(annotations[apps.DeprecatedTemplateGeneration], 10, 64)
	if err != nil || n < 0 || n == math.MaxInt64 {
		return false
	}
	annotations[apps.DeprecatedTemplateGeneration] = strconv.FormatInt(n+1, 10)
	expected := want.DeepCopy()
	expected.SetAnnotations(annotations)
	return storageAdmitted(expected, got)
}
