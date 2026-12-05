package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

type rolloutSnapshot struct {
	workload        client.RolloutWorkload
	selector        labels.Selector
	currentRevision string
	condition       string
	meta            meta.ObjectMeta
	deployment      *apps.Deployment
}

func rolloutObserve(o *u.Unstructured) (rolloutSnapshot, error) {
	var v rolloutSnapshot
	var selector *meta.LabelSelector
	var err error
	switch o.GetKind() {
	case "Deployment":
		var d apps.Deployment
		err = runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &d)
		v.workload, v.meta, selector = rolloutDeployment(&d), d.ObjectMeta, d.Spec.Selector
		if v.workload.Health == "Failed" {
			v.condition = rolloutDeploymentFailure(&d)
		}
		v.currentRevision = d.Annotations[deploymentRevision]
		v.deployment = &d
	case "StatefulSet":
		var s apps.StatefulSet
		err = runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &s)
		v.workload, v.meta, selector = rolloutStatefulSet(&s), s.ObjectMeta, s.Spec.Selector
		v.currentRevision = s.Status.UpdateRevision
	case "DaemonSet":
		var d apps.DaemonSet
		err = runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &d)
		v.workload, v.meta, selector = rolloutDaemonSet(&d), d.ObjectMeta, d.Spec.Selector
	}
	if err != nil {
		return v, kube.E(502, "Kubernetes returned an incomplete rollout observation.")
	}
	v.selector, err = meta.LabelSelectorAsSelector(selector)
	if err != nil || selector == nil || v.selector.Empty() {
		return v, kube.E(409, "Kubernetes returned an incomplete workload selector.")
	}
	return v, nil
}

type rolloutOwner struct {
	kind, name string
	uid        types.UID
}

func (v rolloutSnapshot) owner() rolloutOwner {
	return rolloutOwner{v.workload.Kind, v.workload.Name, v.meta.UID}
}

// Report ambiguous references separately from unrelated objects that share
// labels or have a reference to a previous incarnation of this workload.
func (o rolloutOwner) owns(item meta.Object) (owned, ambiguous bool) {
	refs := item.GetOwnerReferences()
	for _, r := range refs {
		if r.UID != o.uid {
			continue
		}
		if len(refs) == 1 && r.Controller != nil && *r.Controller &&
			r.APIVersion == "apps/v1" && r.Kind == o.kind && r.Name == o.name {
			return true, false
		}
		return false, true
	}
	return false, false
}

type rolloutHistory struct {
	items   []client.RolloutRevision
	owners  map[types.UID]rolloutOwner
	sets    map[string]apps.ReplicaSet
	current *apps.ReplicaSet
	err     error
}

func rolloutNumber(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != s {
		return 0
	}
	return n
}

var rolloutAmbiguous = kube.E(409, "Kubernetes did not report unambiguous Deployment revision history. Refresh and check the controller.")

func (q rolloutRequest) revisions(ctx context.Context, view rolloutSnapshot) rolloutHistory {
	out := rolloutHistory{
		items:  []client.RolloutRevision{},
		owners: map[types.UID]rolloutOwner{},
		sets:   map[string]apps.ReplicaSet{},
	}
	owner := view.owner()
	options := meta.ListOptions{LabelSelector: view.selector.String()}
	budget := rolloutMaxPages
	numbers := map[int64]bool{}
	ambiguous := false
	if q.kind.kind == "Deployment" {
		currentNumber := rolloutNumber(view.currentRevision)
		out.err = rolloutList(ctx, &budget, options, func(opts meta.ListOptions) ([]apps.ReplicaSet, string, error) {
			l, err := q.apps.ReplicaSets(q.ns).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return l.Items, l.Continue, nil
		}, func(rs *apps.ReplicaSet) error {
			owned, invalid := owner.owns(rs)
			ambiguous = ambiguous || invalid
			if !owned {
				return nil
			}
			if !rolloutIdentity(rs, q.ns, "") || !view.selector.Matches(labels.Set(rs.Labels)) {
				ambiguous = true
				return nil
			}
			if _, present := out.owners[rs.UID]; present {
				ambiguous = true
				return nil
			}
			out.owners[rs.UID] = rolloutOwner{"ReplicaSet", rs.Name, rs.UID}
			revision := rs.Annotations[deploymentRevision]
			number := rolloutNumber(revision)
			_, present := out.sets[rs.Name]
			if present || numbers[number] || number == 0 || number > currentNumber || rs.DeletionTimestamp != nil {
				ambiguous = true
			}
			numbers[number] = true
			out.sets[rs.Name] = *rs
			current := number != 0 && number == currentNumber
			if current {
				out.current = rs
			}
			out.items = append(out.items, client.RolloutRevision{
				ResourceVersion: rs.ResourceVersion, Name: rs.Name, UID: string(rs.UID), Revision: revisionOrUnknown(number), Ready: int(rs.Status.ReadyReplicas), Current: current,
				Rollback: number != 0 && number < currentNumber && !externallyManaged(rs.ObjectMeta) &&
					view.selector.Matches(labels.Set(rs.Spec.Template.Labels)) && !rolloutSameTemplate(rs.Spec.Template, view.deployment.Spec.Template),
			})
			return nil
		})
		if out.err == nil && (ambiguous || out.current == nil || !rolloutSameTemplate(out.current.Spec.Template, view.deployment.Spec.Template)) {
			out.err = rolloutAmbiguous
		}
	} else {
		out.err = rolloutList(ctx, &budget, options, func(opts meta.ListOptions) ([]apps.ControllerRevision, string, error) {
			l, err := q.apps.ControllerRevisions(q.ns).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return l.Items, l.Continue, nil
		}, func(revision *apps.ControllerRevision) error {
			owned, invalid := owner.owns(revision)
			if invalid || owned && (!rolloutIdentity(revision, q.ns, "") ||
				!view.selector.Matches(labels.Set(revision.Labels)) || revision.Revision < 1) {
				ambiguous = true
				return nil
			}
			if owned {
				out.items = append(out.items, client.RolloutRevision{
					ResourceVersion: revision.ResourceVersion, Name: revision.Name, UID: string(revision.UID), Revision: strconv.FormatInt(revision.Revision, 10),
					Current: q.kind.kind == "StatefulSet" && revision.Name == view.currentRevision,
				})
			}
			return nil
		})
		if out.err == nil && ambiguous {
			out.err = kube.E(409, "Kubernetes returned incomplete controller revision identities.")
		}
	}
	if out.err != nil {
		for i := range out.items {
			out.items[i].Rollback = false
		}
	}
	slices.SortFunc(out.items, func(a, b client.RolloutRevision) int {
		return intCompare(rolloutNumber(b.Revision), rolloutNumber(a.Revision))
	})
	return out
}

func intCompare(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func revisionOrUnknown(n int64) string {
	if n == 0 {
		return "Unknown"
	}
	return strconv.FormatInt(n, 10)
}

func rolloutSameTemplate(a, b core.PodTemplateSpec) bool {
	a = *a.DeepCopy()
	b = *b.DeepCopy()
	delete(a.Labels, apps.DefaultDeploymentUniqueLabelKey)
	delete(b.Labels, apps.DefaultDeploymentUniqueLabelKey)
	return equality.Semantic.DeepEqual(a, b)
}

func (q rolloutRequest) problemPods(ctx context.Context, view rolloutSnapshot, history rolloutHistory) ([]client.RolloutPod, string) {
	items := []client.RolloutPod{}
	if q.kind.kind == "Deployment" && history.err != nil && len(history.owners) == 0 {
		return items, "unavailable"
	}
	api, err := q.clients.CoreV1()
	if err != nil {
		return items, "unavailable"
	}
	owner := view.owner()
	budget := rolloutMaxPages
	ambiguous := false
	err = rolloutList(ctx, &budget, meta.ListOptions{LabelSelector: view.selector.String()}, func(opts meta.ListOptions) ([]core.Pod, string, error) {
		l, err := api.Pods(q.ns).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	}, func(p *core.Pod) error {
		parent := owner
		if view.deployment != nil {
			found := false
			for _, ref := range p.OwnerReferences {
				if candidate, ok := history.owners[ref.UID]; ok {
					parent, found = candidate, true
					break
				}
			}
			if !found {
				return nil
			}
		}
		owned, invalid := parent.owns(p)
		if invalid || owned && (!rolloutIdentity(p, q.ns, "") || !view.selector.Matches(labels.Set(p.Labels))) {
			ambiguous = true
			return nil
		}
		if pod, problem := rolloutPodHealth(p); owned && problem {
			items = append(items, pod)
		}
		return nil
	})
	if err == nil && (ambiguous || view.deployment != nil && history.err != nil) {
		return items, "partial"
	}
	return items, rolloutReadState(err, len(items) > 0)
}

func rolloutPodHealth(p *core.Pod) (client.RolloutPod, bool) {
	phase := safeRolloutPodPhase(p.Status.Phase)
	item := client.RolloutPod{Name: p.Name, UID: string(p.UID), Phase: phase}
	for _, list := range [][]core.ContainerStatus{p.Status.InitContainerStatuses, p.Status.ContainerStatuses} {
		for _, ctr := range list {
			item.Restarts += int(ctr.RestartCount)
			if item.Signal != "" {
				continue
			}
			if waiting := ctr.State.Waiting; waiting != nil {
				switch waiting.Reason {
				case "CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError", "CreateContainerError", "RunContainerError", "InvalidImageName":
					item.Signal = waiting.Reason
				}
			}
			if terminated := ctr.State.Terminated; terminated != nil && terminated.ExitCode != 0 {
				item.Signal = "Container exited with an error"
				if terminated.Reason == "OOMKilled" {
					item.Signal = "OOMKilled"
				}
			}
		}
	}
	if p.DeletionTimestamp != nil || phase == "Succeeded" {
		return item, false
	}
	for _, c := range p.Status.Conditions {
		if c.Type == core.PodReady && c.Status == core.ConditionTrue {
			return item, item.Signal != ""
		}
		if item.Signal == "" && c.Type == core.PodScheduled && c.Status == core.ConditionFalse {
			item.Signal = "Waiting for scheduling"
		}
	}
	if item.Signal == "" {
		item.Signal = "Pod is not ready"
	}
	return item, true
}

func safeRolloutPodPhase(phase core.PodPhase) string {
	switch phase {
	case core.PodPending, core.PodRunning, core.PodSucceeded, core.PodFailed, core.PodUnknown:
		return string(phase)
	}
	return "Unknown"
}

func (s *Server) rolloutCanWrite(r *http.Request) bool {
	return s.permitWrite(r, rolloutChangeRoute) && (s.Mode != "managed" || s.principal(r).role == "administrator")
}

func (q rolloutRequest) mayPatch(ctx context.Context) (bool, error) {
	return q.clients.Review(ctx, auth.ResourceAttributes{
		Group: "apps", Version: "v1", Resource: q.kind.resource, Verb: "patch", Namespace: q.ns, Name: q.name,
	})
}

func rolloutProtected(view rolloutSnapshot) string {
	if view.meta.DeletionTimestamp != nil {
		return "The workload is terminating."
	}
	if len(view.meta.OwnerReferences) != 0 || externallyManaged(view.meta) {
		return "This workload is managed through its parent or external source."
	}
	if view.workload.Health == "Paused" {
		return "Resume the Deployment before reviewing a rollout change."
	}
	switch view.workload.Strategy {
	case "RollingUpdate", "Recreate":
	case "OnDelete":
		return "The OnDelete strategy requires manual Pod replacement."
	default:
		return "The workload uses an unsupported update strategy."
	}
	return ""
}

func (s *Server) rolloutDetail(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	if _, err := s.operationsAccess(r, r.PathValue("ns")); err != nil {
		return err
	}
	q, err := s.openRollout(r, h)
	if err != nil {
		return err
	}
	ctx := r.Context()
	current, err := q.fetch(ctx, q.kind, q.name)
	if err != nil {
		return err
	}
	view, err := rolloutObserve(current)
	if err != nil {
		return err
	}
	history := q.revisions(ctx, view)
	pods, podState := q.problemPods(ctx, view, history)
	out := client.RolloutDetail{
		Workload: view.workload, Condition: view.condition, Revisions: history.items, Pods: pods,
		HistoryState: rolloutReadState(history.err, len(history.items) > 0), PodState: podState,
	}
	switch reason := rolloutProtected(view); {
	case !s.rolloutCanWrite(r):
		out.ActionsReason = "Changes require administrator access to this namespace."
	case reason != "":
		out.ActionsReason = reason
	default:
		allowed, err := q.mayPatch(ctx)
		switch {
		case err != nil:
			out.ActionsReason = "Kubernetes permission could not be verified."
		case !allowed:
			out.ActionsReason = "Kubernetes denied permission to change this workload."
		default:
			out.Restart = true
			out.Rollback = slices.ContainsFunc(history.items, func(rev client.RolloutRevision) bool { return rev.Rollback })
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	output(w, 200, out)
	return nil
}
