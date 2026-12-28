package app

import (
	"cmp"
	"maps"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	nodeaffinity "k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
	"k8s.io/klog/v2"
)

type evacuationCandidate = client.EvacuationCandidate

type evacuationOwner struct {
	generation                         int64
	kind, name, uid, revision          string
	workloadUID, namespaceUID, lineage string
	replicas                           int32
	remaining                          bool
	migrate                            bool
	allowedNodes                       map[string]bool
	findings                           []client.OperationFinding
}

type evacuationVolume struct {
	Claim, ClaimUID, Volume, VolumeUID, Driver string
	Handle, ProviderUID                        string
	NodeAffinity                               *core.NodeSelector
	SingleWriter                               bool
}

type evacuationPodEvidence struct {
	findings []client.OperationFinding
	volumes  []evacuationVolume
	services []evacuationService
}

type evacuationService struct{ Name, UID string }

type evacuationInput struct {
	source   *core.Node
	nodes    []core.Node
	pods     []core.Pod
	owners   map[types.UID]evacuationOwner
	evidence map[types.UID]evacuationPodEvidence
	coverage string
	findings []client.OperationFinding
}

type evacuationPlan struct {
	preview client.EvacuationPreview
	moves   []evacuationMove
}

type evacuationMove struct {
	WorkloadGeneration                                                           int64
	Step                                                                         client.EvacuationStep
	Revision, NamespaceUID, ControllerRevision, DestinationUID, ReplacementUID   string
	WorkloadUID, PodControllerKind, PodControllerName, PodControllerUID, Lineage string
	Volumes                                                                      []evacuationVolume
	Services                                                                     []evacuationService
	Migration                                                                    bool
}

func evacuationFinding(code, message, next string) client.OperationFinding {
	return diagnosticFinding(code, "blocker", message, next)
}

func evacuationReady(p *core.Pod) bool {
	return p.DeletionTimestamp == nil && p.Status.Phase == core.PodRunning && diagnosticPodCondition(p, core.PodReady) == core.ConditionTrue
}

func evacuationNodeFindings(source, node *core.Node) []client.OperationFinding {
	out := []client.OperationFinding{}
	if node.DeletionTimestamp != nil || node.Spec.Unschedulable || diagnosticNodeSummary(node).Ready != "Ready" {
		out = append(out, evacuationFinding("node-unavailable", "This destination is cordoned, terminating or lacks a Ready condition.", "Check the destination node before continuing."))
	}
	info, dst := source.Status.NodeInfo, node.Status.NodeInfo
	if info.Architecture == "" || info.Architecture != source.Labels[core.LabelArchStable] || info.Architecture != dst.Architecture || dst.Architecture != node.Labels[core.LabelArchStable] ||
		info.OperatingSystem == "" || info.OperatingSystem != dst.OperatingSystem || dst.OperatingSystem != node.Labels[core.LabelOSStable] {
		out = append(out, evacuationFinding("architecture", "The destination lacks the same verified architecture and operating system as the source.", "Check host architecture, operating system and image support."))
	}
	if _, exists := node.Labels["node-role.kubernetes.io/control-plane"]; exists {
		out = append(out, evacuationFinding("control-plane", "This destination is a control-plane node.", "Choose worker capacity for the evacuation."))
	} else if _, exists := node.Labels["node-role.kubernetes.io/master"]; exists {
		out = append(out, evacuationFinding("control-plane", "This destination is a control-plane node.", "Choose worker capacity for the evacuation."))
	}
	return out
}

func planEvacuation(in evacuationInput) evacuationPlan {
	source := in.source
	result := evacuationPlan{preview: client.EvacuationPreview{
		Node: source.Name, UID: string(source.UID), Revision: source.ResourceVersion, Cordoned: source.Spec.Unschedulable,
		Coverage: in.coverage, Findings: append([]client.OperationFinding{}, in.findings...),
		Groups: []client.EvacuationGroup{}, Candidates: []client.EvacuationCandidate{},
	}}
	out := &result.preview
	if in.coverage != "complete" {
		out.Findings = append(out.Findings, evacuationFinding("incomplete-placement", "Complete placement visibility is required.", "Restore access to the affected workloads, storage and destination nodes."))
	}
	if diagnosticNodeSummary(source).Ready != "Ready" {
		out.Findings = append(out.Findings, evacuationFinding("source-readiness", "The source does not report Ready. Its current workload state may be stale.", "Restore the source's readiness before beginning evacuation."))
	}
	if externallyManaged(source.ObjectMeta) || len(source.OwnerReferences) > 0 {
		out.Findings = append(out.Findings, evacuationFinding("node-owner", "The source node is protected, managed externally or terminating.", "Check the node's owner before changing scheduling."))
	}
	if _, control := source.Labels["node-role.kubernetes.io/control-plane"]; control {
		out.Findings = append(out.Findings, evacuationFinding("source-control-plane", "This evacuation workflow is limited to worker nodes.", "Use the control plane's maintenance procedure."))
	} else if _, legacy := source.Labels["node-role.kubernetes.io/master"]; legacy {
		out.Findings = append(out.Findings, evacuationFinding("source-control-plane", "This evacuation workflow is limited to worker nodes.", "Use the control plane's maintenance procedure."))
	}
	slices.SortFunc(in.nodes, func(a, b core.Node) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortFunc(in.pods, func(a, b core.Pod) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
	used := diagnosticUsage(in.pods)
	byNode := map[string][]*core.Pod{}
	placements := make([]*core.Node, 0, len(in.nodes))
	for i := range in.nodes {
		node := &in.nodes[i]
		if node.Name == source.Name {
			continue
		}
		findings := evacuationNodeFindings(source, node)
		if used[node.Name] == nil {
			used[node.Name] = core.ResourceList{}
		}
		candidate := client.EvacuationCandidate{Name: node.Name, UID: string(node.UID), Architecture: diagnosticNodeSummary(node).Architecture, Eligible: len(findings) == 0 && in.coverage == "complete", Findings: findings, Remaining: map[string]string{}}
		out.Candidates = append(out.Candidates, candidate)
		placements = append(placements, node)
	}
	for i := range in.pods {
		p := &in.pods[i]
		if p.Spec.NodeName != "" && !diagnosticTerminal(p) {
			byNode[p.Spec.NodeName] = append(byNode[p.Spec.NodeName], p)
		}
	}
	groups := map[[4]string]int{}
	for _, p := range byNode[source.Name] {
		owner := in.owners[p.UID]
		evidence := in.evidence[p.UID]
		row, destination := evacuationPlacePod(source, p, owner, evidence, placements, out.Candidates, byNode, used)
		if owner.uid == "" {
			owner.kind, owner.name, owner.uid = "Pod", p.Name, string(p.UID)
		}
		key := [4]string{p.Namespace, owner.kind, owner.name, owner.uid}
		pos, ok := groups[key]
		if !ok {
			pos = len(out.Groups)
			groups[key] = pos
			out.Groups = append(out.Groups, client.EvacuationGroup{Namespace: p.Namespace, Kind: owner.kind, Name: owner.name, UID: owner.uid})
		}
		out.Groups[pos].Pods = append(out.Groups[pos].Pods, row)
		if destination == nil {
			continue
		}
		addDemand(used[destination.Name], evacuationRequests(p))
		byNode[destination.Name] = append(byNode[destination.Name], p)
		move := evacuationMove{
			Step:     client.EvacuationStep{Namespace: p.Namespace, Kind: "Pod", Name: p.Name, UID: string(p.UID), Controller: owner.name, ControllerUid: owner.uid, Destination: destination.Name, Status: "pending", Detail: "Awaiting a reviewed move."},
			Revision: p.ResourceVersion, NamespaceUID: owner.namespaceUID, ControllerRevision: owner.revision,
			DestinationUID: string(destination.UID), WorkloadUID: owner.workloadUID, WorkloadGeneration: owner.generation, Lineage: owner.lineage, Volumes: evidence.volumes, Services: evidence.services, Migration: owner.migrate,
		}
		if ref := meta.GetControllerOf(p); ref != nil {
			move.PodControllerKind, move.PodControllerName, move.PodControllerUID = ref.Kind, ref.Name, string(ref.UID)
		}
		if owner.migrate {
			move.Step.Kind = "VirtualMachineInstance"
		}
		result.moves = append(result.moves, move)
	}
	for i, node := range placements {
		if in.coverage == "complete" {
			out.Candidates[i].Remaining = capacityRemaining(node.Status.Allocatable, used[node.Name])
		}
	}
	if len(placements) == 0 {
		out.Findings = append(out.Findings, evacuationFinding("single-node", "There is no destination in this cluster. Taking this node offline can interrupt all local applications.", "Add a compatible worker before evacuating."))
	}
	out.Eligible = !hasPlacementBlocker(out.Findings) && !slices.ContainsFunc(out.Groups, func(g client.EvacuationGroup) bool {
		return slices.ContainsFunc(g.Pods, func(p client.EvacuationPod) bool { return p.Disposition == "blocked" })
	})
	return result
}

func evacuationRequests(p *core.Pod) core.ResourceList {
	copy := *p
	copy.Spec.NodeName = ""
	return diagnosticRequests(&copy)
}

func evacuationPlacePod(source *core.Node, p *core.Pod, owner evacuationOwner, evidence evacuationPodEvidence, nodes []*core.Node, candidates []client.EvacuationCandidate, byNode map[string][]*core.Pod, used map[string]core.ResourceList) (client.EvacuationPod, *core.Node) {
	row := client.EvacuationPod{Name: p.Name, UID: string(p.UID), Disposition: "blocked", Findings: append([]client.OperationFinding{}, owner.findings...)}
	if owner.remaining {
		row.Disposition = "remaining"
		return row, nil
	}
	row.Findings = append(row.Findings, evidence.findings...)
	if owner.uid == "" && len(row.Findings) == 0 {
		row.Findings = append(row.Findings, evacuationFinding("unmanaged-pod", "No supported controller can recreate this pod.", "Move or replace the pod through its owner."))
	}
	if !evacuationReady(p) {
		row.Findings = append(row.Findings, evacuationFinding("pod-not-ready", "The source pod is terminating or does not currently report Ready.", "Resolve workload health before moving it."))
	}
	if evacuationUnsupportedScheduling(p) {
		row.Findings = append(row.Findings, evacuationFinding("scheduler-constraints", "Placement includes scheduler constraints that this preview cannot evaluate.", "Review custom scheduling, required pod affinity, topology spread and resource claims."))
	}
	if len(row.Findings) > 0 {
		return row, nil
	}
	if owner.replicas == 1 && !owner.migrate {
		row.Findings = append(row.Findings, diagnosticFinding("single-replica-downtime", "unknown", "This workload has one replica. It can be unavailable until its replacement is Ready.", "Plan for downtime before approving the move."))
	}
	if evacuationIncomingAntiAffinity(p, byNode) {
		row.Findings = append(row.Findings, evacuationFinding("pod-anti-affinity", "Existing pods declare required anti-affinity that the simulation cannot evaluate.", "Inspect required pod anti-affinity before moving the workload."))
		return row, nil
	}
	requests := evacuationRequests(p)
	rejected := map[string]client.OperationFinding{}
	for i, node := range nodes {
		if !candidates[i].Eligible {
			for _, f := range candidates[i].Findings {
				rejected[f.Code] = f
			}
			continue
		}
		findings := diagnosticCandidate(p, node, requests, used[node.Name]).Findings
		if owner.migrate && !owner.allowedNodes[node.Name] {
			findings = append(findings, evacuationFinding("vm-placement", "KubeVirt placement evidence did not qualify this destination.", "Review the VM's migration targets."))
		}
		for _, volume := range evidence.volumes {
			if volume.NodeAffinity == nil {
				continue
			}
			match, err := nodeaffinity.NewLazyErrorNodeSelector(volume.NodeAffinity).Match(node)
			if err != nil || !match {
				findings = append(findings, evacuationFinding("volume-topology", "This node does not satisfy the bound volume's verified topology.", "Check volume node affinity and the storage provider."))
				break
			}
		}
		if evacuationHostPortConflict(p, byNode[node.Name]) {
			findings = append(findings, evacuationFinding("host-port", "A requested host port is already reserved on this destination.", "Inspect host-port allocations on the destination."))
		}
		if len(findings) > 0 {
			for _, f := range findings {
				rejected[f.Code] = f
			}
			continue
		}
		row.Disposition, row.Destination = "evict", node.Name
		if owner.migrate {
			row.Disposition = "migrate"
		}
		return row, node
	}
	row.Findings = append(row.Findings, evacuationFinding("no-placement", "No destination fits this pod with current reservations.", "Restore eligible same-architecture worker capacity and review again."))
	for _, key := range slices.Sorted(maps.Keys(rejected)) {
		row.Findings = append(row.Findings, rejected[key])
	}
	return row, nil
}

func evacuationUnsupportedScheduling(p *core.Pod) bool {
	unschedulable := core.Taint{Key: core.TaintNodeUnschedulable, Effect: core.TaintEffectNoSchedule}
	if slices.ContainsFunc(p.Spec.Tolerations, func(t core.Toleration) bool { return t.ToleratesTaint(klog.Background(), &unschedulable, false) }) {
		return true
	}
	if p.Spec.SchedulerName != "" && p.Spec.SchedulerName != core.DefaultSchedulerName || len(p.Spec.SchedulingGates) > 0 || len(p.Spec.ResourceClaims) > 0 {
		return true
	}
	if a := p.Spec.Affinity; a != nil {
		if a.PodAffinity != nil && len(a.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution) > 0 || a.PodAntiAffinity != nil && len(a.PodAntiAffinity.RequiredDuringSchedulingIgnoredDuringExecution) > 0 {
			return true
		}
	}
	return slices.ContainsFunc(p.Spec.TopologySpreadConstraints, func(c core.TopologySpreadConstraint) bool { return c.WhenUnsatisfiable == core.DoNotSchedule })
}

func evacuationIncomingAntiAffinity(p *core.Pod, byNode map[string][]*core.Pod) bool {
	for _, pods := range byNode {
		for _, other := range pods {
			if other.UID == p.UID || other.Spec.Affinity == nil || other.Spec.Affinity.PodAntiAffinity == nil {
				continue
			}
			for _, term := range other.Spec.Affinity.PodAntiAffinity.RequiredDuringSchedulingIgnoredDuringExecution {
				if term.NamespaceSelector != nil || slices.Contains(term.Namespaces, p.Namespace) || len(term.Namespaces) == 0 && other.Namespace == p.Namespace {
					selector, err := meta.LabelSelectorAsSelector(term.LabelSelector)
					if err != nil || selector.Matches(labels.Set(p.Labels)) || len(term.MatchLabelKeys) > 0 || len(term.MismatchLabelKeys) > 0 {
						return true
					}
				}
			}
		}
	}
	return false
}

func evacuationHostPortConflict(p *core.Pod, existing []*core.Pod) bool {
	if len(existing) == 0 {
		return false
	}
	ports := evacuationHostPorts(p)
	for _, other := range existing {
		for _, port := range evacuationHostPorts(other) {
			for _, want := range ports {
				// A shared port and protocol is treated as occupied even when
				// the advertised IPs differ. Wildcard and dual-stack handling
				// are left to the scheduler.
				if want.HostPort == port.HostPort && (want.Protocol == port.Protocol || want.Protocol == "" && port.Protocol == core.ProtocolTCP || port.Protocol == "" && want.Protocol == core.ProtocolTCP) {
					return true
				}
			}
		}
	}
	return false
}

func evacuationHostPorts(p *core.Pod) []core.ContainerPort {
	var out []core.ContainerPort
	for _, containers := range [][]core.Container{p.Spec.Containers, p.Spec.InitContainers} {
		for _, c := range containers {
			for _, port := range c.Ports {
				if port.HostPort > 0 {
					out = append(out, port)
				}
			}
		}
	}
	return out
}
