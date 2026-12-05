package app

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	policy "k8s.io/api/policy/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/validation"
	policyclient "k8s.io/client-go/kubernetes/typed/policy/v1"
)

func (s *Server) diagnosticNode(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	access, err := s.operationsAccess(r, "")
	if err != nil {
		return err
	}
	name, uid, err := diagnosticSelection(r)
	if err != nil {
		return err
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the node inventory.")
	}
	ctx := r.Context()
	n, err := api.Nodes().Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "Could not read the node.")
	}
	if !diagnosticIdentity(n, "", name) {
		return kube.E(502, "Unexpected node identity.")
	}
	if uid != "" && uid != string(n.UID) {
		return kube.E(409, "The node was replaced. Reopen it from the directory.")
	}
	out := client.OperationNodeDetail{
		Node: diagnosticNodeSummary(n), Conditions: diagnosticNodeConditions(n), Taints: diagnosticTaints(n),
		PodCoverage: access.coverage, Pods: []client.OperationNodePod{},
	}
	read := diagnosticPodList(ctx, api, access, fields.OneTermEqualSelector("spec.nodeName", name), func(p *core.Pod) bool {
		return p.Spec.NodeName == name
	}, projectNodePods)
	out.PodsState = read.state
	usage := map[string]core.ResourceList{}
	var visible []core.Pod
	for _, page := range read.items {
		mergeUsage(usage, page.usage)
		visible = append(visible, page.pods...)
	}
	out.Capacity = diagnosticCapacity(n.Status.Allocatable, usage[name], read.state == "available" || read.state == "partial")
	pods := slices.DeleteFunc(visible, func(p core.Pod) bool { return diagnosticTerminal(&p) })
	slices.SortFunc(pods, func(a, b core.Pod) int {
		return diagnosticComparePods(diagnosticPodSummary(&a), diagnosticPodSummary(&b))
	})
	budgetAPI, err := kube.Policy(s.Cluster.Base, h)
	if err != nil {
		return diagnosticReadError(err, "Could not open disruption budget inventory.")
	}
	out.Pods, out.BudgetsState = diagnosticDisruptions(ctx, budgetAPI, pods, read.state)
	return diagnosticOutput(ctx, w, out)
}

func diagnosticNodeConditions(n *core.Node) []client.OperationCondition {
	out := []client.OperationCondition{}
	for _, c := range n.Status.Conditions {
		switch c.Type {
		case core.NodeReady, core.NodeMemoryPressure, core.NodeDiskPressure, core.NodePIDPressure, core.NodeNetworkUnavailable:
			out = append(out, diagnosticCondition(string(c.Type), c.Status, c.LastTransitionTime))
		}
	}
	return out
}

func diagnosticTaints(n *core.Node) []client.OperationTaint {
	out := []client.OperationTaint{}
	for _, t := range n.Spec.Taints {
		if len(t.Key) > 253 || len(validation.IsQualifiedName(t.Key)) != 0 || len(validation.IsValidLabelValue(t.Value)) != 0 {
			continue
		}
		switch t.Effect {
		case core.TaintEffectNoSchedule, core.TaintEffectPreferNoSchedule, core.TaintEffectNoExecute:
			out = append(out, client.OperationTaint{Key: t.Key, Value: t.Value, Effect: string(t.Effect)})
		}
	}
	return out
}

type diagnosticBudget struct {
	model    client.OperationBudget
	selector labels.Selector
	overflow bool
}

func diagnosticDisruptions(ctx context.Context, api policyclient.PolicyV1Interface, pods []core.Pod, podsState string) ([]client.OperationNodePod, string) {
	scopes := []string{}
	for i := range pods {
		scopes = append(scopes, pods[i].Namespace)
	}
	slices.Sort(scopes)
	scopes = slices.Compact(scopes)

	status := make(map[string]string)
	read := diagnosticRead(ctx, scopes, meta.ListOptions{}, func(ns string, opts meta.ListOptions) ([]policy.PodDisruptionBudget, string, error) {
		page, err := api.PodDisruptionBudgets(ns).List(ctx, opts)
		for i := range page.Items {
			if !diagnosticIdentity(&page.Items[i], ns, "") {
				return nil, "", kube.E(502, "Unexpected disruption budget identity.")
			}
		}
		if err == nil && page.Items != nil && len(page.Items) <= diagnosticPageSize && page.Continue == "" {
			status[ns] = "available"
		}
		return page.Items, page.Continue, err
	})
	if len(scopes) == 0 {
		read.state = podsState
	}
	byNamespace := make(map[string][]diagnosticBudget)
	for i := range read.items {
		pdb := &read.items[i]
		selector, err := meta.LabelSelectorAsSelector(pdb.Spec.Selector)
		if err != nil {
			status[pdb.Namespace], read.state = "partial", "partial"
			continue
		}
		state := "current"
		if pdb.Generation <= 0 || pdb.Status.ObservedGeneration != pdb.Generation {
			state = "stale"
		}
		unhealthy := "IfHealthyBudget"
		if p := pdb.Spec.UnhealthyPodEvictionPolicy; p != nil && *p != policy.IfHealthyBudget {
			unhealthy = "Unknown"
			if *p == policy.AlwaysAllow {
				unhealthy = "AlwaysAllow"
			}
		}
		b := diagnosticBudget{selector: selector, overflow: len(pdb.Status.DisruptedPods) > 2000, model: client.OperationBudget{
			Name: pdb.Name, Namespace: pdb.Namespace, UID: string(pdb.UID), State: state,
			DisruptionsAllowed: int(pdb.Status.DisruptionsAllowed), UnhealthyPolicy: unhealthy,
			CurrentHealthy: int(pdb.Status.CurrentHealthy), DesiredHealthy: int(pdb.Status.DesiredHealthy), ExpectedPods: int(pdb.Status.ExpectedPods),
		}}
		byNamespace[pdb.Namespace] = append(byNamespace[pdb.Namespace], b)
	}

	out := make([]client.OperationNodePod, 0, len(pods))
	for i := range pods {
		p := &pods[i]
		budgets := byNamespace[p.Namespace]
		for j := range budgets {
			if budgets[j].selector.Matches(labels.Set(p.Labels)) {
				budgets[j].model.MatchingNodePods++
			}
		}
	}
	for i := range pods {
		p := &pods[i]
		out = append(out, diagnosticDisruption(p, byNamespace[p.Namespace], status[p.Namespace] == "available"))
	}
	return out, read.state
}

func diagnosticDisruption(p *core.Pod, budgets []diagnosticBudget, complete bool) client.OperationNodePod {
	row := client.OperationNodePod{
		Pod: diagnosticPodSummary(p), Risks: []string{}, Budgets: []client.OperationBudget{},
	}
	owner := meta.GetControllerOfNoCopy(p)
	_, mirror := p.Annotations[core.MirrorPodAnnotationKey]
	// Only a controller identity in the built-in apps group marks a daemon.
	daemon := owner != nil && owner.Kind == "DaemonSet" && strings.HasPrefix(owner.APIVersion, "apps/") && owner.UID != ""
	if !mirror && (owner == nil || owner.UID == "") {
		row.Risks = append(row.Risks, "unmanaged")
	}
	for _, volume := range p.Spec.Volumes {
		var risk string
		switch {
		case volume.EmptyDir != nil:
			risk = "empty-dir"
		case volume.HostPath != nil:
			risk = "host-path"
		case volume.Ephemeral != nil:
			risk = "ephemeral-volume"
		case volume.PersistentVolumeClaim != nil || volume.CSI != nil:
			risk = "storage-locality-unknown"
		}
		if risk != "" && !slices.Contains(row.Risks, risk) {
			row.Risks = append(row.Risks, risk)
		}
	}

	var first *diagnosticBudget
	for i := range budgets {
		b := &budgets[i]
		if !b.selector.Matches(labels.Set(p.Labels)) {
			continue
		}
		if len(row.Budgets) == 10 {
			row.Risks = append(row.Risks, "more-budgets")
			break
		}
		if first == nil {
			first = b
		}
		row.Budgets = append(row.Budgets, b.model)
	}
	switch {
	case mirror:
		row.EvictionState = "mirror"
	case daemon:
		row.EvictionState = "daemon"
	case p.DeletionTimestamp != nil:
		row.EvictionState = "deleting"
	case p.Status.Phase == core.PodPending:
		row.EvictionState = "pending"
	case len(row.Budgets) > 1:
		row.EvictionState = "overlap"
	case !complete:
		row.EvictionState = "unknown"
	case first == nil:
		row.EvictionState = "no-matching-budget"
	default:
		row.EvictionState = diagnosticBudgetImpact(p, *first)
	}
	return row
}

func diagnosticBudgetImpact(p *core.Pod, b diagnosticBudget) string {
	if b.model.State != "current" || b.model.UnhealthyPolicy == "Unknown" {
		return "unknown"
	}
	if p.Status.Phase == core.PodRunning && diagnosticPodCondition(p, core.PodReady) != core.ConditionTrue {
		if b.model.UnhealthyPolicy == "AlwaysAllow" || b.model.DesiredHealthy > 0 && b.model.CurrentHealthy >= b.model.DesiredHealthy {
			return "budget-exempt"
		}
	}
	if b.model.DisruptionsAllowed <= 0 || b.overflow {
		return "blocked"
	}
	return "budget-available"
}

type nodePodPage struct {
	usage map[string]core.ResourceList
	pods  []core.Pod
}

// Keep only disruption and summary inputs once resource accounting is done.
func projectNodePods(items []core.Pod) []nodePodPage {
	page := nodePodPage{usage: diagnosticUsage(items), pods: make([]core.Pod, 0, len(items))}
	for i := range items {
		p := &items[i]
		slim := core.Pod{ObjectMeta: meta.ObjectMeta{Name: p.Name, Namespace: p.Namespace, UID: p.UID, Labels: p.Labels, OwnerReferences: p.OwnerReferences, CreationTimestamp: p.CreationTimestamp, DeletionTimestamp: p.DeletionTimestamp},
			Spec:   core.PodSpec{NodeName: p.Spec.NodeName, SchedulingGates: p.Spec.SchedulingGates, Volumes: p.Spec.Volumes},
			Status: core.PodStatus{Phase: p.Status.Phase}}
		if _, mirror := p.Annotations[core.MirrorPodAnnotationKey]; mirror {
			slim.Annotations = map[string]string{core.MirrorPodAnnotationKey: ""}
		}
		for _, c := range p.Status.Conditions {
			slim.Status.Conditions = append(slim.Status.Conditions, core.PodCondition{Type: c.Type, Status: c.Status})
		}
		page.pods = append(page.pods, slim)
	}
	return []nodePodPage{page}
}
