package kube

import (
	"slices"

	"k8s.io/klog/v2"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	requests "k8s.io/component-helpers/resource"
	"k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
	"k8s.io/component-helpers/storage/volume"
)

func demand(pod *core.Pod) core.ResourceList {
	// Admitted Pods normally already have requests. Only copy containers
	// whose missing defaults would require mutating the caller's maps.
	effective := *pod
	effective.Spec.Resources = pod.Spec.Resources.DeepCopy()
	effective.Spec.Containers = defaultRequests(pod.Spec.Containers)
	effective.Spec.InitContainers = defaultRequests(pod.Spec.InitContainers)
	list := requests.PodRequests(&effective, requests.PodResourcesOptions{})
	list[core.ResourcePods] = *resource.NewQuantity(1, resource.DecimalSI)
	return list
}

func defaultRequests(src []core.Container) []core.Container {
	var out []core.Container
	for i := range src {
		r := &src[i].Resources
		copied := false
		for key, limit := range r.Limits {
			if _, set := r.Requests[key]; set {
				continue
			}
			if out == nil {
				out = slices.Clone(src)
			}
			dst := &out[i].Resources
			if !copied {
				dst.Requests = r.Requests.DeepCopy()
				if dst.Requests == nil {
					dst.Requests = core.ResourceList{}
				}
				copied = true
			}
			dst.Requests[key] = limit.DeepCopy()
		}
	}
	if out == nil {
		return src
	}
	return out
}

func consume(free, need core.ResourceList) bool {
	fits := true
	for k, v := range need {
		left := free[k]
		left.Sub(v)
		free[k] = left
		if left.Sign() < 0 {
			fits = false
		}
	}
	return fits
}

// CanPlaceApplication estimates homogeneous replicas after scheduled requests.
// Eligibility is not a reservation. Do not sum free memory across nodes.
func CanPlaceApplication(nodes []core.Node, pods []core.Pod, volumes []core.PersistentVolume, pod core.Pod, replicas int) bool {
	placement := NewApplicationPlacement(pod, volumes)
	placement.AddNodes(nodes)
	placement.AddPods(pods)
	return placement.Fits(replicas)
}

// ApplicationPlacement keeps per-node capacity without retaining listed pods.
// Add all node pages first, then all pod pages, then call Fits once.
type ApplicationPlacement struct {
	pod       core.Pod
	volumes   []core.PersistentVolume
	remaining map[string]core.ResourceList
}

func NewApplicationPlacement(pod core.Pod, volumes []core.PersistentVolume) *ApplicationPlacement {
	return &ApplicationPlacement{pod: pod, volumes: volumes, remaining: make(map[string]core.ResourceList)}
}

func (p *ApplicationPlacement) AddNodes(nodes []core.Node) {
	placement := nodeaffinity.GetRequiredNodeAffinity(&p.pod)
	for i := range nodes {
		node := &nodes[i]
		info := node.Status.NodeInfo
		if node.Spec.Unschedulable || node.DeletionTimestamp != nil || info.OperatingSystem != "linux" || info.Architecture != "amd64" && info.Architecture != "arm64" {
			continue
		}
		if !slices.ContainsFunc(node.Status.Conditions, func(c core.NodeCondition) bool { return c.Type == core.NodeReady && c.Status == core.ConditionTrue }) {
			continue
		}
		if match, e := placement.Match(node); e != nil || !match {
			continue
		}
		if slices.ContainsFunc(node.Spec.Taints, func(t core.Taint) bool {
			return t.Effect != core.TaintEffectPreferNoSchedule && !slices.ContainsFunc(p.pod.Spec.Tolerations, func(v core.Toleration) bool { return v.ToleratesTaint(klog.Background(), &t, false) })
		}) {
			continue
		}
		if slices.ContainsFunc(p.volumes, func(v core.PersistentVolume) bool { return volume.CheckNodeAffinity(&v, node.Labels) != nil }) {
			continue
		}
		if node.Status.Allocatable != nil {
			p.remaining[node.Name] = node.Status.Allocatable.DeepCopy()
		}
	}
}

func (p *ApplicationPlacement) AddPods(pods []core.Pod) {
	for i := range pods {
		pod := &pods[i]
		if free := p.remaining[pod.Spec.NodeName]; free != nil && pod.Status.Phase != core.PodSucceeded && pod.Status.Phase != core.PodFailed {
			consume(free, demand(pod))
		}
	}
}

// Fits consumes the available capacity while assigning replicas.
func (p *ApplicationPlacement) Fits(replicas int) bool {
	if replicas < 1 || replicas > 128 {
		return false
	}
	need := demand(&p.pod)
	for _, free := range p.remaining {
		for consume(free, need) {
			replicas--
			if replicas == 0 {
				return true
			}
		}
	}
	return false
}

// ApplicationQuota accounts for scoped resources only when their treatment
// is known. Unknown quota dimensions require a separate adapter.
func ApplicationQuota(quotas []core.ResourceQuota, pod core.Pod, replicas int) (fits, verified bool) {
	req, limits := demand(&pod), requests.PodLimits(&pod, requests.PodResourcesOptions{})
	for _, quota := range quotas {
		if len(quota.Spec.Scopes) > 0 || quota.Spec.ScopeSelector != nil || len(quota.Status.Hard) != len(quota.Spec.Hard) {
			return false, false
		}
		for k, max := range quota.Spec.Hard {
			used, ok := quota.Status.Used[k]
			hard, ready := quota.Status.Hard[k]
			if !ok || !ready || max.Cmp(hard) != 0 {
				return false, false
			}
			var q resource.Quantity
			switch k {
			case core.ResourceRequestsCPU, core.ResourceCPU:
				q = req[core.ResourceCPU]
			case core.ResourceRequestsMemory, core.ResourceMemory:
				q = req[core.ResourceMemory]
			case core.ResourceLimitsCPU:
				q = limits[core.ResourceCPU]
			case core.ResourceLimitsMemory:
				q = limits[core.ResourceMemory]
			case core.ResourcePods:
				q = req[core.ResourcePods]
			default:
				return false, false
			}
			if q.Sign() <= 0 {
				return false, true
			}
			q.Mul(int64(replicas))
			used.Add(q)
			if used.Cmp(max) > 0 {
				return false, true
			}
		}
	}
	return true, true
}
