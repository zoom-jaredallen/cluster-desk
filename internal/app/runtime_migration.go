package app

import (
	"context"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	virt "kubevirt.io/api/core/v1"
)

func (q *runtimeReview) targets(ctx context.Context, move client.MigrationRequest) (map[string]string, error) {
	migratable := false
	for _, c := range q.instance.Status.Conditions {
		if c.Type != virt.VirtualMachineInstanceIsMigratable {
			continue
		}
		if c.Status != v1.ConditionTrue {
			return nil, kube.E(409, strings.TrimSpace("KubeVirt reports LiveMigratable="+string(c.Status)+". "+c.Reason+" "+c.Message))
		}
		migratable = true
	}
	if !migratable {
		return nil, kube.E(409, "Waiting for KubeVirt to report LiveMigratable=True.")
	}
	if err := q.allowed(ctx, "migrate"); err != nil {
		return nil, err
	}
	var nodes v1.NodeList
	if err := corePages(ctx, q, "/api/v1/nodes", func(n *v1.Node) { nodes.Items = append(nodes.Items, *n) }); err != nil {
		return nil, err
	}
	hosts := map[string]int{}
	sourceOK := false
	var sourceKernel string
	for i := range nodes.Items {
		node := &nodes.Items[i]
		hosts[node.Labels[v1.LabelHostname]]++
		if node.Name == q.Node {
			sourceOK = sameArchitecture(node, q.Architecture)
			sourceKernel = node.Status.NodeInfo.KernelVersion
		}
	}
	if !sourceOK {
		return nil, kube.E(409, "Cannot verify a matching Linux guest and source host architecture.")
	}
	for i := range nodes.Items {
		node := &nodes.Items[i]
		if node.Name == q.Node {
			continue
		}
		hostname := node.Labels[v1.LabelHostname]
		reason := q.targetReason(node, hostname != "" && hosts[hostname] == 1)
		target := client.MigrationTarget{Name: node.Name, UID: string(node.UID), Architecture: node.Status.NodeInfo.Architecture, Reason: reason}
		if state := q.instance.Status.MigrationState; state != nil && state.Failed && state.AbortStatus != virt.MigrationAbortSucceeded && state.TargetNode == node.Name {
			target.Warnings = append(target.Warnings, "The last recorded migration for this instance failed on a move to this node name. Check the migration result and guest diagnostics before retrying.")
		}
		if kernel := node.Status.NodeInfo.KernelVersion; kernel != "" && sourceKernel != "" && kernel != sourceKernel {
			target.Warnings = append(target.Warnings, "The source runs kernel "+sourceKernel+" and the destination runs "+kernel+". Verify guest CPU and KVM compatibility.")
		}
		q.Targets = append(q.Targets, target)
		if move.Node == node.Name && move.NodeUID == string(node.UID) {
			if reason != "" {
				return nil, kube.E(409, reason)
			}
			return map[string]string{v1.LabelHostname: hostname, v1.LabelArchStable: q.Architecture}, nil
		}
	}
	if move.Node != "" {
		return nil, kube.E(409, "The destination changed. Review the available nodes again.")
	}
	if !slices.ContainsFunc(q.Targets, func(t client.MigrationTarget) bool { return t.Reason == "" }) {
		return nil, kube.E(409, "No other node passed the migration checks.")
	}
	return nil, nil
}

func sameArchitecture(n *v1.Node, arch string) bool {
	info := n.Status.NodeInfo
	return arch != "" && info.OperatingSystem == "linux" && info.Architecture == arch && n.Labels[v1.LabelArchStable] == arch
}

func (q *runtimeReview) targetReason(n *v1.Node, unique bool) string {
	if !sameArchitecture(n, q.Architecture) {
		return "Host architecture or Linux platform does not match the running guest."
	}
	if !unique {
		return "A unique kubernetes.io/hostname label is required."
	}
	if n.UID == "" || n.DeletionTimestamp != nil || n.Spec.Unschedulable || n.Labels["kubevirt.io/schedulable"] != "true" || !slices.ContainsFunc(n.Status.Conditions, func(c v1.NodeCondition) bool { return c.Type == v1.NodeReady && c.Status == v1.ConditionTrue }) {
		return "Node is unavailable or unschedulable for KubeVirt."
	}
	spec := &q.instance.Spec
	if cpu := spec.Domain.CPU; cpu != nil {
		switch cpu.Model {
		case "", virt.CPUModeHostModel, virt.CPUModeHostPassthrough:
			// KubeVirt derives the effective host CPU at migration time.
		default:
			if n.Labels[virt.CPUModelLabel+cpu.Model] != "true" {
				return "Node does not advertise CPU model " + cpu.Model + "."
			}
		}
		for _, feature := range cpu.Features {
			if (feature.Policy == "require" || feature.Policy == "") && n.Labels[virt.CPUFeatureLabel+feature.Name] != "true" {
				return "Node does not advertise required CPU feature " + feature.Name + "."
			}
		}
	}
	if !labels.SelectorFromSet(spec.NodeSelector).Matches(labels.Set(n.Labels)) || !requiredAffinityMatches(spec.Affinity, n) {
		return "The running instance's node selector or required affinity excludes this node."
	}
	for _, t := range n.Spec.Taints {
		if (t.Effect == v1.TaintEffectNoSchedule || t.Effect == v1.TaintEffectNoExecute) && !slices.ContainsFunc(spec.Tolerations, func(tol v1.Toleration) bool { return tol.ToleratesTaint(&t) }) {
			return "The instance does not tolerate the " + t.Key + " taint."
		}
	}
	return ""
}

func requiredAffinityMatches(a *v1.Affinity, n *v1.Node) bool {
	if a == nil || a.NodeAffinity == nil || a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution == nil {
		return true
	}
	return slices.ContainsFunc(a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms, func(term v1.NodeSelectorTerm) bool {
		if len(term.MatchExpressions)+len(term.MatchFields) == 0 {
			return false
		}
		for _, r := range term.MatchFields {
			if r.Key != "metadata.name" || len(r.Values) != 1 || (r.Operator != v1.NodeSelectorOpIn && r.Operator != v1.NodeSelectorOpNotIn) || (r.Operator == v1.NodeSelectorOpIn) != (n.Name == r.Values[0]) {
				return false
			}
		}
		for _, r := range term.MatchExpressions {
			op := map[v1.NodeSelectorOperator]selection.Operator{
				v1.NodeSelectorOpIn: selection.In, v1.NodeSelectorOpNotIn: selection.NotIn,
				v1.NodeSelectorOpExists: selection.Exists, v1.NodeSelectorOpDoesNotExist: selection.DoesNotExist,
				v1.NodeSelectorOpGt: selection.GreaterThan, v1.NodeSelectorOpLt: selection.LessThan,
			}[r.Operator]
			req, err := labels.NewRequirement(r.Key, op, r.Values)
			if err != nil || !req.Matches(labels.Set(n.Labels)) {
				return false
			}
		}
		return true
	})
}
