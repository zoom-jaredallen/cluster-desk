package kube

import (
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"testing"
)

func TestApplicationPlacement(t *testing.T) {
	needs := func(mem string) core.Pod {
		return core.Pod{Spec: core.PodSpec{Containers: []core.Container{{Resources: core.ResourceRequirements{Requests: core.ResourceList{core.ResourceMemory: resource.MustParse(mem)}}}}}}
	}
	var nodes []core.Node
	for _, name := range []string{"a", "b", "c", "d"} {
		nodes = append(nodes, core.Node{ObjectMeta: meta.ObjectMeta{Name: name, Labels: map[string]string{"host": name}}, Status: core.NodeStatus{NodeInfo: core.NodeSystemInfo{OperatingSystem: "linux", Architecture: "arm64"}, Conditions: []core.NodeCondition{{Type: core.NodeReady, Status: core.ConditionTrue}}, Allocatable: core.ResourceList{core.ResourceMemory: resource.MustParse("4Gi"), core.ResourcePods: resource.MustParse("8")}}})
	}
	nodes[1].Status.NodeInfo.Architecture = "amd64"
	if CanPlaceApplication(nodes, nil, nil, needs("8Gi"), 1) {
		t.Fatal("combined capacity incorrectly used")
	}
	if CanPlaceApplication(nodes, nil, nil, needs("3Gi"), 5) {
		t.Fatal("replicas did not compete")
	}
	if !CanPlaceApplication(nodes, nil, nil, needs("3Gi"), 4) {
		t.Fatal("expected exact placement")
	}
	nodes[0].Status.NodeInfo.Architecture = "arm"
	nodes[2].Spec.Unschedulable = true
	nodes[3].Spec.Taints = []core.Taint{{Key: "reserved", Effect: core.TaintEffectNoSchedule}}
	used := needs("2Gi")
	used.Spec.NodeName = "b"
	if CanPlaceApplication(nodes, []core.Pod{used}, nil, needs("3Gi"), 1) {
		t.Fatal("ignored existing requests")
	}
	volume := core.PersistentVolume{Spec: core.PersistentVolumeSpec{NodeAffinity: &core.VolumeNodeAffinity{Required: &core.NodeSelector{NodeSelectorTerms: []core.NodeSelectorTerm{{MatchExpressions: []core.NodeSelectorRequirement{{Key: "host", Operator: "In", Values: []string{"a"}}}}}}}}}
	if CanPlaceApplication(nodes, nil, []core.PersistentVolume{volume}, needs("1Gi"), 1) {
		t.Fatal("local volume on wrong node")
	}
}

func TestApplicationQuota(t *testing.T) {
	cpu := resource.MustParse("1")
	pod := core.Pod{Spec: core.PodSpec{Containers: []core.Container{{Resources: core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: cpu}}}}}}
	limit := core.ResourceList{core.ResourceRequestsCPU: resource.MustParse("2")}
	quotas := []core.ResourceQuota{{Spec: core.ResourceQuotaSpec{Hard: limit}, Status: core.ResourceQuotaStatus{Hard: limit, Used: core.ResourceList{core.ResourceRequestsCPU: cpu}}}}
	if fits, known := ApplicationQuota(quotas, pod, 1); !fits || !known {
		t.Fatal("exact capacity")
	}
	if fits, known := ApplicationQuota(quotas, pod, 2); fits || !known {
		t.Fatal("quota overcommit")
	}
	quotas[0].Status.Used = nil
	if fits, known := ApplicationQuota(quotas, pod, 1); fits || known {
		t.Fatal("unknown quota usage")
	}
}

func TestDemandDefaultsRequestsFromLimits(t *testing.T) {
	pod := core.Pod{Spec: core.PodSpec{Containers: []core.Container{{Resources: core.ResourceRequirements{Limits: core.ResourceList{core.ResourceMemory: resource.MustParse("8Gi")}}}}}}
	got := demand(&pod)
	if got.Memory().Cmp(resource.MustParse("8Gi")) != 0 || pod.Spec.Containers[0].Resources.Requests != nil {
		t.Fatal("limits-only workload undercounted or input mutated")
	}
}

func TestDemandPreservesExplicitRequestsAndInitDefaults(t *testing.T) {
	r := core.ResourceRequirements{
		Limits:   core.ResourceList{core.ResourceCPU: resource.MustParse("2"), core.ResourceMemory: resource.MustParse("64Mi")},
		Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("250m")},
	}
	pod := core.Pod{Spec: core.PodSpec{
		Containers:     []core.Container{{Resources: r}},
		InitContainers: []core.Container{{Resources: r, RestartPolicy: new(core.ContainerRestartPolicyAlways)}},
		Overhead:       core.ResourceList{core.ResourceMemory: resource.MustParse("8Mi")},
	}}
	got := demand(&pod)
	if got.Cpu().MilliValue() != 500 || got.Memory().Cmp(resource.MustParse("136Mi")) != 0 || len(r.Requests) != 1 {
		t.Fatalf("wrong resource accounting or input mutation: %v, %v", got, r)
	}
}
