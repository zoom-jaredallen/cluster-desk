package app

import (
	"maps"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
	podresource "k8s.io/component-helpers/resource"
)

func diagnosticRequests(p *core.Pod) core.ResourceList {
	// The scheduler accounts for allocated resources of already bound pods
	// during an in-place resize. Unbound pods are evaluated from spec.
	requests := podresource.PodRequests(p, podresource.PodResourcesOptions{UseStatusResources: p.Spec.NodeName != ""})
	for name, q := range requests {
		requests[name] = diagnosticSchedulerQuantity(name, q)
	}
	requests[core.ResourcePods] = *resource.NewQuantity(1, resource.DecimalSI)
	return requests
}

// The scheduler converts each pod's requests to integer millicores or base
// units before aggregating them. Copy quantities that may share API objects.
func diagnosticSchedulerQuantity(name core.ResourceName, amount resource.Quantity) resource.Quantity {
	amount = amount.DeepCopy()
	var scale resource.Scale
	if name == core.ResourceCPU {
		scale = resource.Milli
	}
	amount.RoundUp(scale)
	return amount
}

func mergeUsage(total, page map[string]core.ResourceList) {
	for node, resources := range page {
		if total[node] == nil {
			total[node] = core.ResourceList{}
		}
		for name, amount := range resources {
			q := total[node][name]
			q.Add(amount)
			total[node][name] = q
		}
	}
}

func diagnosticUsage(pods []core.Pod) map[string]core.ResourceList {
	total := make(map[string]core.ResourceList)
	for i := range pods {
		p := &pods[i]
		if p.Spec.NodeName == "" || diagnosticTerminal(p) {
			continue
		}
		used := total[p.Spec.NodeName]
		if used == nil {
			used = core.ResourceList{}
			total[p.Spec.NodeName] = used
		}
		for name, amount := range diagnosticRequests(p) {
			q := used[name]
			q.Add(amount)
			used[name] = q
		}
	}
	return total
}

func diagnosticCapacity(allocatable, used core.ResourceList, showRequests bool) []client.OperationCapacity {
	var names []core.ResourceName
	names = slices.AppendSeq(names, maps.Keys(allocatable))
	names = slices.AppendSeq(names, maps.Keys(used))
	slices.Sort(names)
	out := []client.OperationCapacity{}
	for _, name := range slices.Compact(names) {
		if len(name) > 253 || len(validation.IsQualifiedName(string(name))) != 0 {
			continue
		}
		row := client.OperationCapacity{Name: string(name)}
		if q, exists := allocatable[name]; exists {
			row.Allocatable = q.String()
		}
		if showRequests {
			q := used[name]
			row.Requested = q.String()
		}
		out = append(out, row)
	}
	return out
}
