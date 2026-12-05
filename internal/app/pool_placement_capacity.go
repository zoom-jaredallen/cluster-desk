package app

import (
	"context"
	"math"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/util/validation"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
	"k8s.io/klog/v2"
	virt "kubevirt.io/api/core/v1"
	pool "kubevirt.io/api/pool/v1beta1"
)

func poolPlacementTemplate(p *pool.VirtualMachinePool) (*virt.VirtualMachineInstanceSpec, client.PoolPlacementTemplate, core.ResourceList) {
	row := client.PoolPlacementTemplate{Requests: []client.PoolPlacementRequest{}, Unknowns: []string{}}
	requests := core.ResourceList{}
	vm := p.Spec.VirtualMachineTemplate
	if vm == nil || vm.Spec.Template == nil {
		row.Unknowns = append(row.Unknowns, "The pool has no instance template to evaluate.")
		return nil, row, requests
	}
	spec := &vm.Spec.Template.Spec
	row.Architecture = spec.Architecture
	if row.Architecture == "" {
		row.Architecture = spec.NodeSelector[core.LabelArchStable]
	}
	if len(validation.IsValidLabelValue(row.Architecture)) != 0 {
		row.Architecture = ""
	}
	if row.Architecture == "" {
		row.Unknowns = append(row.Unknowns, "Effective guest architecture is unspecified in the pool template.")
	}
	if memory := spec.Domain.Memory; memory != nil && memory.Guest != nil {
		row.GuestMemory = memory.Guest.String()
	}
	row.Unknowns = append(row.Unknowns, "The scheduler uses the final launcher Pod, including overhead, sidecars, admission policy and device requests.")
	if row.GuestMemory != "" && spec.Domain.Resources.Requests.Memory().IsZero() {
		row.Unknowns = append(row.Unknowns, "Effective launcher memory depends on KubeVirt configuration. Guest memory is shown separately.")
	}
	if vm.Spec.Instancetype != nil || vm.Spec.Preference != nil {
		row.Unknowns = append(row.Unknowns, "Instance type and preference defaults are unresolved.")
	}
	if spec.SchedulerName != "" && spec.SchedulerName != core.DefaultSchedulerName {
		row.Unknowns = append(row.Unknowns, "The template selects a custom scheduler.")
	}
	if spec.Affinity != nil && (spec.Affinity.PodAffinity != nil || spec.Affinity.PodAntiAffinity != nil) || len(spec.TopologySpreadConstraints) > 0 {
		row.Unknowns = append(row.Unknowns, "Inter-Pod affinity and topology spread are not evaluated.")
	}
	if !stateless(&vm.Spec) {
		row.Unknowns = append(row.Unknowns, "Disk topology, network attachment and device constraints need separate checks.")
	}

	domain := &spec.Domain
	sources := map[core.ResourceName]string{core.ResourcePods: "pod-slot"}
	requests[core.ResourcePods] = *resource.NewQuantity(1, resource.DecimalSI)
	for name, amount := range domain.Resources.Requests {
		if name != core.ResourcePods && amount.Sign() > 0 && len(validation.IsQualifiedName(string(name))) == 0 {
			requests[name] = diagnosticSchedulerQuantity(name, amount)
			sources[name] = "template"
		}
	}
	if cpu := domain.CPU; cpu != nil {
		row.DedicatedCPU = cpu.DedicatedCPUPlacement
		if vcpus := poolVCPUs(cpu); vcpus > 0 {
			row.Vcpus = &vcpus
			if row.DedicatedCPU {
				floor := int64(vcpus)
				if cpu.IsolateEmulatorThread {
					floor++
				}
				if requested := requests.Cpu(); requested.CmpInt64(floor) < 0 {
					requests[core.ResourceCPU] = *resource.NewQuantity(floor, resource.DecimalSI)
					sources[core.ResourceCPU] = "dedicated-cpu"
				}
			}
		}
	}
	if row.DedicatedCPU {
		row.Unknowns = append(row.Unknowns, "An enabled CPU Manager label and spare requested CPU cannot verify free pinned cores or NUMA alignment.")
	}
	if requests.Cpu().IsZero() {
		row.Unknowns = append(row.Unknowns, "CPU request depends on KubeVirt defaults or admission.")
	}
	names := poolResourceNames(requests)
	if len(names) > 16 {
		for _, name := range names[16:] {
			delete(requests, name)
		}
		row.Unknowns = append(row.Unknowns, "Additional resource requests exceeded the diagnostic limit.")
		names = names[:16]
	}
	for _, name := range names {
		if amount, ok := requests[name]; ok {
			row.Requests = append(row.Requests, client.PoolPlacementRequest{Name: string(name), Quantity: amount.String(), Source: sources[name]})
		}
	}
	return spec, row, requests
}

func poolVCPUs(cpu *virt.CPU) int {
	if cpu.Cores == 0 && cpu.Sockets == 0 && cpu.Threads == 0 {
		return 0
	}
	count := 1
	for _, dimension := range []uint32{cpu.Cores, cpu.Sockets, cpu.Threads} {
		n := int(max(dimension, 1))
		if n > math.MaxInt32/count {
			return 0
		}
		count *= n
	}
	return count
}

func poolPlacementUsage(ctx context.Context, api coreclient.CoreV1Interface, hasNodes, hasScope bool) diagnosticList[map[string]core.ResourceList] {
	if !hasNodes {
		return diagnosticList[map[string]core.ResourceList]{state: "not-needed"}
	}
	if !hasScope {
		return diagnosticList[map[string]core.ResourceList]{state: "denied"}
	}
	return diagnosticPodList(ctx, api, diagnosticAccess{scopes: []string{""}}, fields.Everything(), func(*core.Pod) bool {
		return true
	}, func(pods []core.Pod) []map[string]core.ResourceList {
		return []map[string]core.ResourceList{diagnosticUsage(pods)}
	})
}

func poolResourceNames(requests core.ResourceList) []core.ResourceName {
	names := []core.ResourceName{core.ResourceCPU, core.ResourceMemory, core.ResourcePods}
	additional := []core.ResourceName{}
	for name := range requests {
		if !slices.Contains(names, name) {
			additional = append(additional, name)
		}
	}
	slices.Sort(additional)
	return append(names, additional...)
}

func poolPlacementNodes(nodes []core.Node, usage diagnosticList[map[string]core.ResourceList], spec *virt.VirtualMachineInstanceSpec, template client.PoolPlacementTemplate, requests core.ResourceList, members []client.PoolPlacementMember) []client.PoolPlacementNode {
	totals := map[string]core.ResourceList{}
	complete := usage.state == "available"
	if complete {
		for _, page := range usage.items {
			mergeUsage(totals, page)
		}
	}
	distribution := map[string]struct{ members, ready int }{}
	for _, member := range members {
		if member.Node == "" {
			continue
		}
		count := distribution[member.Node]
		count.members++
		if member.Readiness == "ready" {
			count.ready++
		}
		distribution[member.Node] = count
	}
	var affinity nodeaffinity.RequiredNodeAffinity
	if spec != nil {
		affinity = nodeaffinity.GetRequiredNodeAffinity(&core.Pod{Spec: core.PodSpec{NodeSelector: spec.NodeSelector, Affinity: spec.Affinity}})
	}
	out := make([]client.PoolPlacementNode, 0, len(nodes))
	for i := range nodes {
		node := &nodes[i]
		count := distribution[node.Name]
		arch := node.Status.NodeInfo.Architecture
		if len(validation.IsValidLabelValue(arch)) != 0 {
			arch = ""
		}
		row := client.PoolPlacementNode{
			Name: node.Name, UID: string(node.UID), Architecture: arch, State: "no-observed-blocker",
			Members: count.members, Ready: count.ready, Resources: []client.PoolPlacementResource{}, Issues: []string{},
		}
		unknown := spec == nil || !complete
		if spec != nil {
			unknown = poolPlacementNodeChecks(node, spec, template, affinity, &row) || unknown
		}
		unknown = poolPlacementNodeResources(node, totals[node.Name], requests, complete, &row) || unknown
		if unknown && row.State != "excluded" {
			row.State = "unknown"
		}
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b client.PoolPlacementNode) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func poolPlacementNodeChecks(n *core.Node, spec *virt.VirtualMachineInstanceSpec, template client.PoolPlacementTemplate, affinity nodeaffinity.RequiredNodeAffinity, row *client.PoolPlacementNode) bool {
	unknown := false
	exclude := func(reason string) {
		row.State = "excluded"
		row.Issues = append(row.Issues, reason)
	}
	os, arch := n.Status.NodeInfo.OperatingSystem, row.Architecture
	archLabel := n.Labels[core.LabelArchStable]
	switch {
	case os != "" && os != "linux" || template.Architecture != "" &&
		(arch != "" && arch != template.Architecture || archLabel != "" && archLabel != template.Architecture) ||
		arch != "" && archLabel != "" && arch != archLabel:
		exclude("Host platform or architecture does not match the guest template.")
	case os == "" || arch == "" || archLabel == "" || template.Architecture == "":
		unknown = true
		row.Issues = append(row.Issues, "Guest or host architecture could not be verified.")
	}
	ready := core.ConditionUnknown
	for _, condition := range n.Status.Conditions {
		if condition.Type == core.NodeReady {
			ready = condition.Status
			break
		}
	}
	if n.DeletionTimestamp != nil || n.Spec.Unschedulable || ready == core.ConditionFalse {
		exclude("Node is cordoned, deleting or reports NotReady.")
	} else if ready != core.ConditionTrue {
		unknown = true
		row.Issues = append(row.Issues, "Node readiness is unknown.")
	}
	if n.Labels[virt.NodeSchedulable] != "true" {
		exclude("KubeVirt does not mark this node schedulable.")
	}
	if template.DedicatedCPU && n.Labels[virt.CPUManager] != "true" {
		exclude("Dedicated CPU requires a node marked for KubeVirt CPU Manager.")
	}
	if match, err := affinity.Match(n); err != nil {
		unknown = true
		row.Issues = append(row.Issues, "Required node affinity could not be evaluated.")
	} else if !match {
		exclude("The template's node selector or required node affinity excludes this host.")
	}
	for _, taint := range n.Spec.Taints {
		if (taint.Effect == core.TaintEffectNoSchedule || taint.Effect == core.TaintEffectNoExecute) &&
			!slices.ContainsFunc(spec.Tolerations, func(t core.Toleration) bool { return t.ToleratesTaint(klog.Background(), &taint, false) }) {
			reason := "The template has no toleration for a " + string(taint.Effect) + " taint."
			if len(validation.IsQualifiedName(taint.Key)) == 0 {
				reason = "The template has no toleration for " + taint.Key + " (" + string(taint.Effect) + ")."
			}
			exclude(reason)
			break
		}
	}
	return unknown
}

func poolPlacementNodeResources(node *core.Node, used, requests core.ResourceList, complete bool, row *client.PoolPlacementNode) bool {
	unknown := false
	for _, name := range poolResourceNames(requests) {
		capacity, exists := node.Status.Allocatable[name]
		if !exists {
			unknown = true
			row.Issues = append(row.Issues, "Allocatable "+string(name)+" was not reported.")
			continue
		}
		requirement := requests[name]
		item := client.PoolPlacementResource{Name: string(name), Allocatable: capacity.String()}
		headroom := capacity.DeepCopy()
		if complete {
			requested := used[name]
			headroom.Sub(requested)
			item.Requested, item.Headroom = requested.String(), headroom.String()
		}
		if requirement.Sign() > 0 && headroom.Cmp(requirement) < 0 {
			row.State = "excluded"
			row.Issues = append(row.Issues, "Available "+string(name)+" is below the template baseline.")
		}
		row.Resources = append(row.Resources, item)
	}
	return unknown
}
