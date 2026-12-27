package app

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auto "k8s.io/api/autoscaling/v2"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	scaling "k8s.io/client-go/kubernetes/typed/autoscaling/v2"
)

const horizontalBase = "/api/v1/namespaces/{ns}/autoscalers"
const horizontalMarker = "clusterdesk.local/autoscaler-request"

type horizontalChange struct {
	Action      string                 `json:"action"`
	Target      client.CapacityTarget  `json:"target"`
	Policy      *client.CapacityTarget `json:"policy,omitempty"`
	MinReplicas *int32                 `json:"minReplicas,omitempty"`
	MaxReplicas *int32                 `json:"maxReplicas,omitempty"`
	TargetCPU   *int32                 `json:"targetCPU,omitempty"`
	ReviewToken string                 `json:"reviewToken,omitempty"`
}

func horizontalCPU(name string, minimum, maximum, cpu int32) *auto.HorizontalPodAutoscalerSpec {
	return &auto.HorizontalPodAutoscalerSpec{
		ScaleTargetRef: auto.CrossVersionObjectReference{APIVersion: apps.SchemeGroupVersion.String(), Kind: "Deployment", Name: name},
		MinReplicas:    &minimum, MaxReplicas: maximum,
		Metrics: []auto.MetricSpec{{Type: auto.ResourceMetricSourceType, Resource: &auto.ResourceMetricSource{Name: core.ResourceCPU, Target: auto.MetricTarget{Type: auto.UtilizationMetricType, AverageUtilization: &cpu}}}},
	}
}

func (in horizontalChange) proposal() (*auto.HorizontalPodAutoscalerSpec, error) {
	valid := func(id client.CapacityTarget, kind string) bool {
		return id.Kind == kind && storageValidName(id.Name) && id.UID != "" && len(id.UID) <= 128 && id.ResourceVersion != "" && len(id.ResourceVersion) <= 128
	}
	if !valid(in.Target, "Deployment") || (in.Policy == nil) != (in.Action == "create") || in.Policy != nil && !valid(*in.Policy, "HorizontalPodAutoscaler") {
		return nil, kube.E(400, "Select the current Deployment and policy revision for this action.")
	}
	switch in.Action {
	case "remove":
		if in.MinReplicas != nil || in.MaxReplicas != nil || in.TargetCPU != nil {
			return nil, kube.E(400, "Remove the policy without setting replicas or CPU.")
		}
		return nil, nil
	case "create", "edit":
		if in.MinReplicas == nil || in.MaxReplicas == nil || *in.MinReplicas < 1 || *in.MaxReplicas > 1000 || *in.MinReplicas > *in.MaxReplicas {
			return nil, kube.E(400, "Choose 1–1000 replicas with the minimum no greater than the maximum.")
		}
		if in.TargetCPU == nil || *in.TargetCPU < 1 {
			return nil, kube.E(400, "Choose a positive CPU utilization percentage.")
		}
		return horizontalCPU(in.Target.Name, *in.MinReplicas, *in.MaxReplicas, *in.TargetCPU), nil
	}
	return nil, kube.E(400, "Choose create, edit or remove.")
}

func (in horizontalChange) name() string {
	if in.Policy != nil {
		return in.Policy.Name
	}
	return in.Target.Name
}

// Each ticket permits at most one live dispatch. Retain the sanitized prior
// policy for retries until expiry. Restarting the server requires a new review.
type horizontalTicket struct {
	binding  string
	expires  time.Time
	previous *horizontalPolicy
	sent     bool
}
type horizontalReviews struct {
	mu      sync.Mutex
	entries map[string]horizontalTicket
}

var horizontalStale = kube.E(409, "The autoscaler review expired or changed. Refresh and review again.")

func (t *horizontalReviews) issue(id, binding string, previous *horizontalPolicy) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	for key, e := range t.entries {
		if !now.Before(e.expires) {
			delete(t.entries, key)
		}
	}
	if len(t.entries) >= 256 {
		return kube.E(429, "Too many autoscaler reviews. Retry in five minutes.")
	}
	t.entries[id] = horizontalTicket{binding: binding, expires: now.Add(5 * time.Minute), previous: previous}
	return nil
}

func (t *horizontalReviews) lookup(id, binding string, dispatch bool) (horizontalTicket, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[id]
	if !ok || e.binding != binding || !time.Now().Before(e.expires) {
		return horizontalTicket{}, horizontalStale
	}
	if dispatch {
		if e.sent {
			return horizontalTicket{}, horizontalStale
		}
		e.sent = true
		t.entries[id] = e
	}
	return e, nil
}

func (s *Server) registerHorizontalScaling(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	reviews := &horizontalReviews{entries: map[string]horizontalTicket{}}
	route("GET "+horizontalBase, false, s.horizontalInspect)
	for _, step := range []string{"review", "apply"} {
		route("POST "+horizontalBase+"/"+step, true, func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
			return s.horizontalChange(w, r, h, reviews, step == "apply")
		})
	}
}

func (s *Server) horizontalChange(w http.ResponseWriter, r *http.Request, h *http.Client, reviews *horizontalReviews, apply bool) error {
	w.Header().Set("Cache-Control", "no-store")
	ns, ctx := r.PathValue("ns"), r.Context()
	access, err := s.operationsAccess(r, ns)
	if err != nil {
		return err
	}
	if !kube.Label(ns) || !s.permitWrite(r, "POST "+horizontalBase+"/apply") {
		return kube.E(403, "Autoscaler administration is unavailable for this role or namespace.")
	}
	var in horizontalChange
	if err := decodeLimit(w, r, &in, 8<<10); err != nil {
		return err
	}
	proposed, err := in.proposal()
	if err != nil {
		return err
	}
	created(w, in.name())
	if recorder, ok := w.(*activityWriter); ok {
		recorder.operation = in.Action
	}
	token := in.ReviewToken
	in.ReviewToken = ""
	if !apply {
		if token != "" {
			return kube.E(400, "Submit a new autoscaler review without a token.")
		}
		token = deskID() + deskID()
	}
	if len(token) != 64 {
		return horizontalStale
	}
	id := deskDigest([]byte(token))
	actor := s.principal(r)
	binding := signReview([]any{"autoscaling/v2", actor.actor, actor.role, s.Cluster.Base, ns, in})
	var ticket horizontalTicket
	if apply {
		ticket, err = reviews.lookup(id, binding, false)
		if err != nil {
			return err
		}
	}
	c := kube.NewClients(s.Cluster.Base, h)
	if err := horizontalPermission(ctx, c, ns, in.Action, in.name()); err != nil {
		return err
	}
	if ticket.sent {
		return in.observe(w, ctx, c, ns, id, proposed, ticket.previous, nil)
	}
	evidence, err := horizontalRead(ctx, c, ns, in.Target.Name, proposed != nil)
	if err != nil {
		return err
	}
	evidence.target = in.Target
	if err := evidence.checkCPUPolicy(in.Policy, proposed); err != nil {
		return err
	}
	policy, _ := evidence.owner()
	api, err := kube.Autoscaling(s.Cluster.Base, h)
	if err != nil {
		return err
	}
	resource := api.HorizontalPodAutoscalers(ns)
	if err := in.write(ctx, resource, ns, id, policy, proposed, true); err != nil {
		return err
	}
	if !apply {
		out := evidence.report()
		if policy != nil {
			previous := horizontalSummary(policy, false)
			out.Previous = &previous
		}
		if proposed == nil {
			out.Warnings = append(out.Warnings, "Removal stops automatic scaling and leaves the Deployment at its current replica count. Review manual scaling separately.")
		} else {
			s.horizontalEstimate(r, c, access, &out, int(proposed.MaxReplicas))
		}
		if err := reviews.issue(id, binding, out.Previous); err != nil {
			return err
		}
		out.ReviewToken = token
		return diagnosticOutput(ctx, w, out)
	}
	// Sample the reviewed selector first. A slow metrics collection must
	// not obscure a later Deployment or autoscaler ownership change.
	if proposed != nil {
		coreAPI, err := c.CoreV1()
		if err != nil {
			return err
		}
		evidence.collectMetrics(ctx, coreAPI)
	}
	fresh, err := horizontalRead(ctx, c, ns, in.Target.Name, false)
	if err != nil {
		return err
	}
	fresh.target = in.Target
	fresh.pods, fresh.metricsState = evidence.pods, evidence.metricsState
	if err := fresh.checkCPUPolicy(in.Policy, proposed); err != nil {
		return err
	}
	if _, err := reviews.lookup(id, binding, true); err != nil {
		return err
	}
	writeErr := in.write(ctx, resource, ns, id, policy, proposed, false)
	return in.observe(w, ctx, c, ns, id, proposed, ticket.previous, writeErr)
}

func (in horizontalChange) write(ctx context.Context, resource scaling.HorizontalPodAutoscalerInterface, ns, id string, current *auto.HorizontalPodAutoscaler, proposed *auto.HorizontalPodAutoscalerSpec, dry bool) error {
	var dryRun []string
	if dry {
		dryRun = []string{meta.DryRunAll}
	}
	var result *auto.HorizontalPodAutoscaler
	var err error
	switch in.Action {
	case "create":
		h := &auto.HorizontalPodAutoscaler{ObjectMeta: meta.ObjectMeta{Name: in.name(), Namespace: ns, Annotations: map[string]string{horizontalMarker: id}}, Spec: *proposed}
		result, err = resource.Create(ctx, h, meta.CreateOptions{FieldManager: "cluster-desk", DryRun: dryRun})
	case "edit":
		// Preserve all unreviewed and future provider fields, including
		// other annotations and fields inside the existing CPU metric.
		ops := []object{
			{"op": "test", "path": "/metadata/uid", "value": in.Policy.UID},
			{"op": "test", "path": "/metadata/resourceVersion", "value": in.Policy.ResourceVersion},
			{"op": "replace", "path": "/spec/minReplicas", "value": in.MinReplicas},
			{"op": "replace", "path": "/spec/maxReplicas", "value": in.MaxReplicas},
			{"op": "replace", "path": "/spec/metrics/0/resource/target/averageUtilization", "value": in.TargetCPU},
		}
		if len(current.Annotations) == 0 {
			ops = append(ops, object{"op": "add", "path": "/metadata/annotations", "value": map[string]string{horizontalMarker: id}})
		} else {
			ops = append(ops, object{"op": "add", "path": "/metadata/annotations/clusterdesk.local~1autoscaler-request", "value": id})
		}
		patch, errMarshal := json.Marshal(ops)
		if errMarshal != nil {
			return errMarshal
		}
		result, err = resource.Patch(ctx, in.name(), types.JSONPatchType, patch, meta.PatchOptions{FieldManager: "cluster-desk", DryRun: dryRun})
	case "remove":
		uid := types.UID(in.Policy.UID)
		orphan := meta.DeletePropagationOrphan
		err = resource.Delete(ctx, in.name(), meta.DeleteOptions{DryRun: dryRun, Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &in.Policy.ResourceVersion}, PropagationPolicy: &orphan})
	}
	if err != nil {
		if dry {
			return diagnosticReadError(err, "Kubernetes rejected the autoscaler preview. Check admission, permissions and the current policy revision.")
		}
		return diagnosticReadError(err, "Kubernetes could not confirm this autoscaler change. Refresh before making a new review.")
	}
	if proposed != nil && !in.matches(result, ns, id, proposed) {
		return kube.E(409, "Admission changed the reviewed autoscaler. Inspect the live policy before continuing.")
	}
	return nil
}

func (in horizontalChange) matches(h *auto.HorizontalPodAutoscaler, ns, id string, proposed *auto.HorizontalPodAutoscalerSpec) bool {
	return h != nil && h.Namespace == ns && h.Name == in.name() && (in.Policy == nil || string(h.UID) == in.Policy.UID) &&
		h.Annotations[horizontalMarker] == id && len(h.OwnerReferences) == 0 && len(h.Finalizers) == 0 && !externallyManaged(h.ObjectMeta) && !k3sManaged(h.ObjectMeta) &&
		reflect.DeepEqual(&h.Spec, proposed)
}

// Recover an ambiguous reply from evidence. Never dispatch a second write
// or infer removal from a denied or truncated policy list.
func (in horizontalChange) observe(w http.ResponseWriter, ctx context.Context, c *kube.Clients, ns, id string, proposed *auto.HorizontalPodAutoscalerSpec, previous *horizontalPolicy, writeErr error) error {
	e, err := horizontalRead(ctx, c, ns, in.Target.Name, false)
	if err != nil {
		return err
	}
	if e.target.UID != in.Target.UID {
		return horizontalStale
	}
	owner, err := e.owner()
	if err != nil {
		return err
	}
	out := e.report()
	out.Previous = previous
	if proposed == nil {
		if owner == nil {
			for _, h := range e.policies.items {
				if h.Name == in.name() || string(h.UID) == in.Policy.UID {
					return horizontalStale
				}
			}
			out.Warnings = append(out.Warnings, "The policy is absent. Review any manual replica change separately.")
			return diagnosticOutput(ctx, w, out)
		}
		if string(owner.UID) == in.Policy.UID && owner.DeletionTimestamp != nil {
			out.Warnings = append(out.Warnings, "Policy deletion is pending. Refresh before changing replicas.")
			return diagnosticOutput(ctx, w, out)
		}
	} else if in.matches(owner, ns, id, proposed) {
		out.Warnings = append(out.Warnings, "The policy was observed. Refresh to check controller status and metrics.")
		return diagnosticOutput(ctx, w, out)
	}
	if writeErr != nil {
		return writeErr
	}
	return kube.E(409, "The expected autoscaler state could not be verified. Refresh before reviewing another change.")
}
