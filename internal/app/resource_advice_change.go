package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	strict "sigs.k8s.io/json"
)

type adviceService struct {
	server   *Server
	provider historyProvider
	mu       sync.Mutex
	reviews  map[string]*adviceTicket
}

type adviceChange struct {
	Container string `json:"container"`
	CPU       string `json:"cpu,omitempty"`
	Memory    string `json:"memory,omitempty"`
}

type adviceChangeRequest struct {
	Target       client.CapacityTarget `json:"target"`
	NamespaceUID string                `json:"namespaceUID"`
	Window       string                `json:"window"`
	Changes      []adviceChange        `json:"changes"`
	RequestID    string                `json:"requestId"`
	ReviewID     string                `json:"reviewId,omitempty"`
	Confirm      string                `json:"confirm,omitempty"`
}

type adviceDiff struct {
	Container string `json:"container"`
	Resource  string `json:"resource"`
	Previous  string `json:"previous,omitempty"`
	Proposed  string `json:"proposed"`
	Admitted  string `json:"admitted,omitempty"`
}

type advicePlacement struct {
	CurrentFit  int    `json:"currentFit"`
	ProposedFit int    `json:"proposedFit"`
	Replicas    int    `json:"replicas"`
	Surge       int    `json:"surge"`
	SurgeFit    int    `json:"surgeFit"`
	State       string `json:"state"`
}

type adviceChangeReport struct {
	Target        client.CapacityTarget `json:"target"`
	Owner         string                `json:"owner"`
	State         string                `json:"state"`
	RequestID     string                `json:"requestId"`
	ReviewID      string                `json:"reviewId,omitempty"`
	ExpiresAt     string                `json:"expiresAt,omitempty"`
	Confirm       string                `json:"confirm"`
	ObservedAt    string                `json:"observedAt"`
	Recovery      string                `json:"recovery"`
	Diff          []adviceDiff          `json:"diff"`
	Blockers      []string              `json:"blockers"`
	Placement     *advicePlacement      `json:"placement,omitempty"`
	ReadyReplicas int                   `json:"readyReplicas"`
}

type adviceTicket struct {
	binding    string
	expires    time.Time
	report     adviceChangeReport
	generation int64
	sent       bool
}

const adviceExpiry = 5 * time.Minute

var staleAdvice = kube.E(409, "The resource request review expired or changed. Refresh advice and review again.")

func (a *adviceService) writeEnabled(r *http.Request) bool {
	s := a.server
	return os.Getenv("CLUSTERDESK_RESOURCE_ADVICE") == "true" && s.sharedObservability(r) && s.permitWrite(r, "POST "+advicePath+"/apply")
}

func (in adviceChangeRequest) binding(s *Server, r *http.Request) string {
	in.ReviewID, in.Confirm = "", ""
	actor := s.principal(r)
	return signReview([]any{"resource-advice/v1", actor.actor, actor.role, s.Cluster.Base, r.PathValue("ns"), in})
}

func (a *adviceService) issue(binding string, report adviceChangeReport, generation int64) (adviceChangeReport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for id, ticket := range a.reviews {
		if !now.Before(ticket.expires) {
			delete(a.reviews, id)
		}
	}
	if len(a.reviews) >= 128 {
		return report, kube.E(429, "Too many resource request reviews. Retry in five minutes.")
	}
	for _, ticket := range a.reviews {
		if report.RequestID == ticket.report.RequestID {
			if ticket.binding == binding && !ticket.sent {
				return ticket.report, nil
			}
			return report, staleAdvice
		}
	}
	report.ReviewID = deskID() + deskID()
	expires := now.Add(adviceExpiry)
	report.ExpiresAt = historyTime(expires)
	a.reviews[report.ReviewID] = &adviceTicket{binding: binding, expires: expires, report: report, generation: generation}
	return report, nil
}

func (a *adviceService) ticket(id, binding string, dispatch bool) (adviceTicket, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ticket := a.reviews[id]
	if ticket == nil || ticket.binding != binding || !time.Now().Before(ticket.expires) || (dispatch && ticket.sent) {
		return adviceTicket{}, staleAdvice
	}
	if dispatch {
		ticket.sent = true
	}
	return *ticket, nil
}

func (a *adviceService) review(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	return a.change(w, r, h, false)
}

func (a *adviceService) apply(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	return a.change(w, r, h, true)
}

func (a *adviceService) change(w http.ResponseWriter, r *http.Request, h *http.Client, apply bool) error {
	w.Header().Set("Cache-Control", "no-store")
	ns := r.PathValue("ns")
	access, err := a.server.operationsAccess(r, ns)
	if err != nil {
		return err
	}
	if !a.writeEnabled(r) || r.Header.Get("X-ClusterDesk-Request") != "1" {
		return kube.E(403, "Resource request reviews are disabled or outside this session's scope.")
	}
	var in adviceChangeRequest
	raw, err := readAdviceBody(w, r)
	if err != nil {
		return err
	}
	if issues, err := strict.UnmarshalStrict(raw, &in); err != nil || len(issues) != 0 {
		return kube.E(400, "Invalid resource request change.")
	}
	s := adviceSelection{ns, in.Target.Name, in.Target.UID, in.Window}
	if !s.valid() || in.Target.Kind != "Deployment" || in.Target.ResourceVersion == "" || len(in.Target.ResourceVersion) > 128 ||
		!historyUID.MatchString(in.NamespaceUID) || !historyUID.MatchString(in.RequestID) || !validAdviceChanges(in.Changes) ||
		(apply && (len(in.ReviewID) != 64 || in.Confirm != s.name)) || (!apply && (in.ReviewID != "" || in.Confirm != "")) {
		return kube.E(400, "Select explicit CPU or memory requests for the current Deployment revision and confirm its name.")
	}
	created(w, s.name)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	k := kube.NewClients(a.server.Cluster.Base, h)
	d, err := s.target(ctx, k)
	if err != nil {
		return err
	}
	uid, err := adviceNamespace(ctx, k, ns)
	if err != nil {
		return err
	}
	if uid != in.NamespaceUID {
		return staleAdvice
	}
	allowed, err := k.Review(ctx, auth.ResourceAttributes{Namespace: ns, Group: "apps", Version: "v1", Resource: "deployments", Name: s.name, Verb: "patch"})
	if err != nil {
		return diagnosticReadError(err, "Could not verify Deployment patch permission.")
	}
	if !allowed {
		return kube.E(403, "This Kubernetes identity cannot patch the selected Deployment.")
	}
	binding := in.binding(a.server, r)
	var ticket adviceTicket
	if apply {
		ticket, err = a.ticket(in.ReviewID, binding, false)
		if err != nil {
			return err
		}
		if ticket.sent {
			return observeAdvice(w, ctx, d, ticket)
		}
	}
	if d.ResourceVersion != in.Target.ResourceVersion {
		return staleAdvice
	}
	report := adviceChangeReport{
		Target: in.Target, Owner: adviceOwner(d), State: "review", RequestID: in.RequestID, Confirm: s.name,
		ObservedAt: historyTime(time.Now()), ReadyReplicas: int(d.Status.ReadyReplicas), Diff: []adviceDiff{}, Blockers: []string{},
		Recovery: "Keep the previous request values. Review restoring them through the workload owner if the rollout degrades. Refresh rollout health and collect new usage before estimating savings.",
	}
	next, patch, err := buildAdvicePatch(d, in.Changes, &report)
	if err != nil {
		return err
	}
	if report.Owner != "direct" {
		report.Blockers = append(report.Blockers, "This Deployment is managed by an external source. Review the diff with its owner.")
	}
	if d.Spec.Paused || report.Owner == "direct" && adviceRollout(d) != "ready" {
		report.Blockers = append(report.Blockers, "Wait for a ready, unpaused rollout before changing resource requests.")
	}
	if len(report.Blockers) == 0 {
		fresh := a.assess(ctx, r, k, s, d, false)
		if !fresh.CanReview || fresh.NamespaceUID != in.NamespaceUID || !adviceMatches(fresh, in.Changes) {
			report.Blockers = append(report.Blockers, "The selected requests no longer match covered advice. Refresh the history and review again.")
		}
	}
	if len(report.Blockers) == 0 {
		report.Placement, report.Blockers = checkAdvicePolicy(ctx, k, access, d, next)
	}
	if len(report.Blockers) != 0 {
		if apply {
			return staleAdvice
		}
		report.State = "blocked"
		return diagnosticOutput(ctx, w, report)
	}
	api, err := k.AppsV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the Deployment write API.")
	}
	deployments := api.Deployments(ns)
	admitted, err := deployments.Patch(ctx, s.name, types.StrategicMergePatchType, patch,
		meta.PatchOptions{FieldManager: "cluster-desk", DryRun: []string{meta.DryRunAll}})
	if err != nil {
		return advicePatchError(err, "Kubernetes rejected the resource request preview. Check admission, the current revision and namespace policy.")
	}
	if !adviceAdmitted(d, next, admitted) {
		return kube.E(409, "Admission changed fields outside the reviewed requests. Check the admission policy before continuing.")
	}
	for i := range report.Diff {
		report.Diff[i].Admitted = report.Diff[i].Proposed
	}
	if !apply {
		report, err = a.issue(binding, report, d.Generation)
		if err != nil {
			return err
		}
		return diagnosticOutput(ctx, w, report)
	}
	if !slices.Equal(ticket.report.Diff, report.Diff) {
		return staleAdvice
	}
	uid, err = adviceNamespace(ctx, k, ns)
	if err != nil || uid != in.NamespaceUID {
		return staleAdvice
	}
	if _, err := a.ticket(in.ReviewID, binding, true); err != nil {
		return err
	}
	actual, patchErr := deployments.Patch(ctx, s.name, types.StrategicMergePatchType, patch, meta.PatchOptions{FieldManager: "cluster-desk"})
	if patchErr == nil && adviceAdmitted(d, next, actual) {
		return observeAdvice(w, ctx, actual, ticket)
	}
	// A timeout can follow a committed patch. Read before reporting its outcome.
	actual, err = s.target(ctx, k)
	if err == nil && adviceAdmitted(d, next, actual) {
		return observeAdvice(w, ctx, actual, ticket)
	}
	if patchErr != nil {
		return advicePatchError(patchErr, "Kubernetes could not confirm the resource request change. Inspect the current rollout before continuing.")
	}
	return kube.E(409, "The expected requests could not be verified. Inspect the live rollout before continuing.")
}

func validAdviceChanges(changes []adviceChange) bool {
	if len(changes) == 0 || len(changes) > adviceMaxContainers {
		return false
	}
	names := map[string]bool{}
	for _, change := range changes {
		if !kube.Label(change.Container) || names[change.Container] || change.CPU == "" && change.Memory == "" {
			return false
		}
		names[change.Container] = true
		for _, value := range []string{change.CPU, change.Memory} {
			if value == "" {
				continue
			}
			q, err := resource.ParseQuantity(value)
			if len(value) > 32 || err != nil || q.Sign() <= 0 || q.String() != value {
				return false
			}
		}
	}
	return true
}

func adviceMatches(report resourceAdviceReport, changes []adviceChange) bool {
	for _, change := range changes {
		i := slices.IndexFunc(report.Containers, func(row resourceAdvice) bool { return row.Name == change.Container })
		if i < 0 || change.CPU != "" && report.Containers[i].CPU.Proposed != change.CPU || change.Memory != "" && report.Containers[i].Memory.Proposed != change.Memory {
			return false
		}
	}
	return true
}

func buildAdvicePatch(d *apps.Deployment, changes []adviceChange, report *adviceChangeReport) (*apps.Deployment, []byte, error) {
	next := d.DeepCopy()
	pod := &next.Spec.Template.Spec
	patches := make([]object, 0, len(changes))
	for _, change := range changes {
		index := slices.IndexFunc(pod.Containers, func(c core.Container) bool { return c.Name == change.Container })
		if index < 0 {
			return nil, nil, staleAdvice
		}
		requests := core.ResourceList{}
		c := &pod.Containers[index]
		for _, v := range []struct {
			name  core.ResourceName
			value string
		}{{core.ResourceCPU, change.CPU}, {core.ResourceMemory, change.Memory}} {
			if v.value == "" {
				continue
			}
			previous := adviceQuantity(c.Resources.Requests, v.name)
			want := resource.MustParse(v.value)
			if have, ok := c.Resources.Requests[v.name]; ok && have.Cmp(want) == 0 {
				return nil, nil, staleAdvice
			}
			if limit, ok := c.Resources.Limits[v.name]; ok && want.Cmp(limit) > 0 {
				return nil, nil, kube.E(409, "A proposed request exceeds its current container limit.")
			}
			report.Diff = append(report.Diff, adviceDiff{Container: c.Name, Resource: string(v.name), Previous: previous, Proposed: v.value})
			requests[v.name] = want
			if c.Resources.Requests == nil {
				c.Resources.Requests = core.ResourceList{}
			}
			c.Resources.Requests[v.name] = want
		}
		patches = append(patches, object{"name": c.Name, "resources": object{"requests": requests}})
	}
	// Strategic merge uses the upstream containers name key. Resource version
	// is the update precondition and the API rejects a changed immutable UID.
	patch, err := json.Marshal(object{
		"metadata": object{"uid": d.UID, "resourceVersion": d.ResourceVersion},
		"spec":     object{"template": object{"spec": object{"containers": patches}}},
	})
	return next, patch, err
}

func adviceAdmitted(before, want, actual *apps.Deployment) bool {
	return actual != nil && diagnosticIdentity(actual, before.Namespace, before.Name) && actual.UID == before.UID &&
		adviceOwner(actual) == "direct" && actual.DeletionTimestamp == nil &&
		equality.Semantic.DeepEqual(want.Spec, actual.Spec) &&
		equality.Semantic.DeepEqual(before.Labels, actual.Labels) && equality.Semantic.DeepEqual(before.Annotations, actual.Annotations) &&
		equality.Semantic.DeepEqual(before.Finalizers, actual.Finalizers)
}

func advicePatchError(err error, message string) error {
	var upstream *kube.Error
	if errors.As(kube.SDKError(err), &upstream) && (upstream.Code == http.StatusConflict || upstream.Code == http.StatusNotFound) {
		return staleAdvice
	}
	return diagnosticReadError(err, message)
}

func observeAdvice(w http.ResponseWriter, ctx context.Context, d *apps.Deployment, ticket adviceTicket) error {
	report := ticket.report
	if d.Generation != ticket.generation+1 || adviceOwner(d) != "direct" {
		return staleAdvice
	}
	for _, row := range report.Diff {
		index := slices.IndexFunc(d.Spec.Template.Spec.Containers, func(c core.Container) bool { return c.Name == row.Container })
		if index < 0 || adviceQuantity(d.Spec.Template.Spec.Containers[index].Resources.Requests, core.ResourceName(row.Resource)) != row.Admitted {
			return staleAdvice
		}
	}
	report.State, report.ReviewID, report.ExpiresAt = adviceRollout(d), "", ""
	report.Target = horizontalTarget("Deployment", d)
	report.ReadyReplicas = int(d.Status.ReadyReplicas)
	report.ObservedAt = historyTime(time.Now())
	return diagnosticOutput(ctx, w, report)
}

func readAdviceBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<10))
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		return nil, kube.E(400, "Expected one resource request change object.")
	}
	return raw, nil
}
