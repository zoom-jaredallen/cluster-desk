package app

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
)

func (q proposalSession) status(id string) (client.WorkloadProposal, error) {
	out, _, err := q.observeStatus(id)
	if errors.Is(err, gitvm.ErrWorkloadMissing) {
		err = proposalGitError(err)
	}
	return out, err
}

func (q proposalSession) observeStatus(id string) (client.WorkloadProposal, gitvm.WorkloadPull, error) {
	return q.readStatus(id, false)
}

// The interactive lookup can reconstruct a lost review from an actor-bound
// receipt. Ordinary observers and reversal checks still require a pull request.
func (q proposalSession) readStatus(id string, recoverReview bool) (client.WorkloadProposal, gitvm.WorkloadPull, error) {
	var out client.WorkloadProposal
	var pull gitvm.WorkloadPull
	p, err := q.open(id)
	if err != nil {
		return out, pull, err
	}
	live, err := q.live(p.Name)
	if err != nil {
		return out, pull, err
	}
	pull, err = q.git.WorkloadPull(q.ctx, p.draft())
	if recoverReview && errors.Is(err, gitvm.ErrWorkloadMissing) {
		if p.UID != string(live.dep.UID) || p.Identity != live.identity || p.Owner != live.owner || p.Source != live.source {
			return out, pull, kube.E(409, "Deployment or Flux identity changed. Inspect the current owner and source.")
		}
		out = client.WorkloadProposal{Namespace: q.namespace, Name: p.Name, RequestId: id, DraftBranch: p.draft().Branch,
			Field: p.Field, Container: p.Container, Before: p.Before, After: p.After, State: "reviewed",
			Reason: "No pull request found. Inspect the reviewed branch in GitHub before starting another review."}
		q.source(&out, p.Base, p.Path)
		live.describe(&out)
		if q.canRecoverReview(p) {
			out.ReviewId = p.Review
			out.Reason = "No pull request found. Check the field and branch before resuming the same request."
		}
		return out, pull, nil
	}
	if err != nil {
		if !errors.Is(err, gitvm.ErrWorkloadMissing) {
			err = proposalGitError(err)
		}
		return out, pull, err
	}
	out = client.WorkloadProposal{Namespace: q.namespace, Name: p.Name, RequestId: id, DraftBranch: p.draft().Branch,
		Field: p.Field, Container: p.Container, Before: p.Before, After: p.After, CanReverse: new(false)}
	q.source(&out, p.Base, p.Path)
	describeWorkloadPull(&out, pull)
	live.describe(&out)
	if p.UID != out.UID || p.Identity != live.identity || p.Owner != live.owner || p.Source != live.source {
		out.State, out.Reconciliation, out.Reason = "superseded", "unknown", "Deployment or Flux identity changed. Inspect the current owner and source."
		return out, pull, nil
	}
	scaleToZero := p.Field == "replicas" && p.After == "0"
	out.Rollout, out.Endpoints = q.health(live.dep, p.Container, live.image(p.Container), scaleToZero)
	if pull.State != "merged" {
		return out, pull, nil
	}
	if !live.current || !q.git.ContainsWorkloadMerge(q.ctx, live.applied, pull.MergeCommit) {
		out.Reason = "Waiting for a verified Flux revision containing the merge."
		return out, pull, nil
	}
	src, err := q.locate(live, live.applied, p.Container, p.Before)
	if err != nil || src.Path != p.Path {
		out.Reconciliation, out.Reason = "unknown", "Cannot confirm the field in the applied source. Inspect Flux and GitHub."
		return out, pull, nil
	}
	retained := live.image(p.Container) == p.After
	if p.Field == "replicas" {
		n, _ := strconv.Atoi(p.After)
		owner, err := horizontalOwner(q.namespace, "Deployment", p.Name, horizontalInventory(q.ctx, q.clients, q.namespace))
		if err != nil {
			out.Reconciliation, out.Reason = "unknown", "Cannot verify autoscaler ownership. Check the current policies."
			return out, pull, nil
		}
		retained = src.ExplicitReplicas(n) && int(*live.dep.Spec.Replicas) == n && owner == nil
	}
	if !retained {
		out.State, out.Reconciliation, out.Reason = "superseded", "superseded", "The applied revision or current controller no longer retains the proposed field."
		return out, pull, nil
	}
	out.Reconciliation = "applied"
	out.Reason = "Flux applied the change. Check the rollout and Service endpoints."
	if scaleToZero && out.Rollout == "scaled down" && out.Endpoints == "not-applicable" {
		out.State, out.Reason = "ready", "Flux applied the change and the Deployment scaled down to zero replicas."
	} else if out.Rollout == "ready" && (out.Endpoints == "ready" || out.Endpoints == "not-applicable") {
		out.State, out.Reason = "ready", "Flux applied the change and the Deployment is ready."
	} else if out.Rollout == "failed" {
		out.Reason = "Flux applied the change, but the rollout failed. Inspect the Pods and review a recovery change."
	}
	// A tag-only previous value is not a verified immutable recovery image.
	if p.Field == "replicas" {
		*out.CanReverse = true
	} else if _, err = src.Image(); err == nil {
		*out.CanReverse = true
	}
	return out, pull, nil
}

// Health is a separate observation from Git delivery. Verify exact controller
// UIDs and the current template before counting ready Pods or endpoints.
func (q proposalSession) health(dep *apps.Deployment, container, image string, scaleToZero bool) (string, string) {
	view := rolloutDeployment(dep)
	state := strings.ToLower(view.Health)
	// A zero target has no ready Pods to attest an image. Only an explicit
	// replica change can finish on evidence that all revisions have drained.
	var draining map[types.UID]bool
	if scaleToZero && state == "scaled down" {
		st := dep.Status
		if view.ObservedGeneration != view.Generation || view.Ready != 0 || view.Updated != 0 || view.Available != 0 ||
			st.UnavailableReplicas != 0 || st.TerminatingReplicas != nil && *st.TerminatingReplicas != 0 {
			return "progressing", "unknown"
		}
		draining = map[types.UID]bool{}
	} else if state != "ready" || view.Ready != view.Desired || view.ObservedGeneration != view.Generation {
		if state == "ready" {
			state = "progressing"
		}
		return state, "unknown"
	}
	selector, err := meta.LabelSelectorAsSelector(dep.Spec.Selector)
	if err != nil || selector.Empty() {
		return "unknown", "unknown"
	}
	app, err := q.clients.AppsV1()
	if err != nil {
		return "unknown", "unknown"
	}
	api, err := q.clients.CoreV1()
	if err != nil {
		return "unknown", "unknown"
	}
	opts := meta.ListOptions{LabelSelector: selector.String()}
	budget := rolloutMaxPages
	owner := rolloutOwner{"Deployment", dep.Name, dep.UID}
	var current rolloutOwner
	err = rolloutList(q.ctx, &budget, opts, func(o meta.ListOptions) ([]apps.ReplicaSet, string, error) {
		l, err := app.ReplicaSets(dep.Namespace).List(q.ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(rs *apps.ReplicaSet) error {
		owned, ambiguous := owner.owns(rs)
		if ambiguous {
			return rolloutAmbiguous
		}
		if owned && draining != nil {
			if !rolloutIdentity(rs, dep.Namespace, "") || draining[rs.UID] || rs.Status.Replicas != 0 ||
				rs.Spec.Replicas != nil && *rs.Spec.Replicas != 0 {
				return rolloutAmbiguous
			}
			draining[rs.UID] = true
		}
		if owned && rolloutSameTemplate(rs.Spec.Template, dep.Spec.Template) {
			if current.uid != "" || !rolloutIdentity(rs, dep.Namespace, "") || rs.DeletionTimestamp != nil {
				return rolloutAmbiguous
			}
			current = rolloutOwner{"ReplicaSet", rs.Name, rs.UID}
		}
		return nil
	})
	if err != nil || current.uid == "" {
		return "unknown", "unknown"
	}
	pods := map[types.UID]string{}
	remaining := false
	err = rolloutList(q.ctx, &budget, opts, func(o meta.ListOptions) ([]core.Pod, string, error) {
		l, err := api.Pods(dep.Namespace).List(q.ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(p *core.Pod) error {
		if draining != nil {
			for _, ref := range p.OwnerReferences {
				if draining[ref.UID] && p.Status.Phase != core.PodSucceeded && p.Status.Phase != core.PodFailed {
					remaining = true
				}
			}
			return nil
		}
		owned, ambiguous := current.owns(p)
		if ambiguous {
			return rolloutAmbiguous
		}
		if !owned || p.DeletionTimestamp != nil {
			return nil
		}
		if !rolloutIdentity(p, dep.Namespace, "") || !selector.Matches(labels.Set(p.Labels)) || pods[p.UID] != "" {
			return rolloutAmbiguous
		}
		if p.Status.Phase == core.PodRunning && diagnosticPodCondition(p, core.PodReady) == core.ConditionTrue {
			// An admission webhook can rewrite the Pod after the ReplicaSet
			// was created. Ready alone is not proof of the selected image.
			found := false
			for _, c := range p.Spec.Containers {
				if c.Name == container && c.Image == image && image != "" {
					found = true
				}
			}
			if !found {
				return rolloutAmbiguous
			}
			pods[p.UID] = p.Name
		}
		return nil
	})
	if err != nil {
		return "unknown", "unknown"
	}
	if remaining || len(pods) != view.Desired {
		return "progressing", "unknown"
	}
	if draining != nil {
		return "scaled down", "not-applicable"
	}
	return "ready", q.endpoints(dep, pods)
}

func (q proposalSession) endpoints(dep *apps.Deployment, pods map[types.UID]string) string {
	ns := dep.Namespace
	if !q.allowed(ns, "", "services", "") {
		return "unknown"
	}
	api, err := q.clients.CoreV1()
	if err != nil {
		return "unknown"
	}
	services := map[string]types.UID{}
	budget := rolloutMaxPages
	err = rolloutList(q.ctx, &budget, meta.ListOptions{}, func(o meta.ListOptions) ([]core.Service, string, error) {
		l, err := api.Services(ns).List(q.ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(s *core.Service) error {
		if len(s.Spec.Selector) > 0 && s.Spec.Type != core.ServiceTypeExternalName && labels.SelectorFromSet(s.Spec.Selector).Matches(labels.Set(dep.Spec.Template.Labels)) {
			if !rolloutIdentity(s, ns, "") || s.DeletionTimestamp != nil {
				return rolloutAmbiguous
			}
			services[s.Name] = s.UID
		}
		return nil
	})
	if err != nil {
		return "unknown"
	}
	if len(services) == 0 {
		return "not-applicable"
	}
	if !q.allowed(ns, "discovery.k8s.io", "endpointslices", "") {
		return "unknown"
	}
	slices, err := q.clients.DiscoveryV1()
	if err != nil {
		return "unknown"
	}
	ready := map[string]bool{}
	err = rolloutList(q.ctx, &budget, meta.ListOptions{}, func(o meta.ListOptions) ([]discovery.EndpointSlice, string, error) {
		l, err := slices.EndpointSlices(ns).List(q.ctx, o)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(s *discovery.EndpointSlice) error {
		name := s.Labels[discovery.LabelServiceName]
		if services[name] == "" || s.DeletionTimestamp != nil {
			return nil
		}
		owner := meta.GetControllerOf(s)
		if !rolloutIdentity(s, ns, "") || owner == nil || owner.APIVersion != "v1" || owner.Kind != "Service" || owner.Name != name || owner.UID != services[name] {
			return rolloutAmbiguous
		}
		for _, ep := range s.Endpoints {
			t := ep.TargetRef
			if t != nil && t.Kind == "Pod" && t.Namespace == ns && t.Name != "" && pods[t.UID] == t.Name && len(ep.Addresses) > 0 &&
				ep.Conditions.Ready != nil && *ep.Conditions.Ready && (ep.Conditions.Terminating == nil || !*ep.Conditions.Terminating) {
				ready[name] = true
			}
		}
		return nil
	})
	if err != nil {
		return "unknown"
	}
	if len(ready) != len(services) {
		return "pending"
	}
	return "ready"
}

// Re-run the read-only review and match its full intent, patch and source
// against the original receipt. A reversal needs the original reverseOf
// receipt, which cannot be inferred from its field values.
func (q proposalSession) canRecoverReview(p proposalReceipt) bool {
	if !p.fresh(time.Now()) {
		return false
	}
	in := client.WorkloadProposalRequest{Name: p.Name, UID: p.UID}
	switch p.Field {
	case "image":
		in.Container, in.Image = p.Container, p.After
	case "replicas":
		n, err := strconv.Atoi(p.After)
		if err != nil || !validReplicas(&n) {
			return false
		}
		in.Replicas = &n
	default:
		return false
	}
	var checked client.WorkloadProposal
	if err := q.propose(in, &checked, false); err != nil || checked.State != "reviewed" {
		return false
	}
	current, err := q.open(checked.RequestId)
	if err != nil {
		return false
	}
	current.Review, current.Issued = p.Review, p.Issued
	return current == p && q.git.CanResumeWorkload(q.ctx, p.draft()) && p.fresh(time.Now())
}
