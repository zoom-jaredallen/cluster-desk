package app

import (
	"slices"
	"testing"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func evacuationTestNode(name, arch, cpu string) core.Node {
	return core.Node{
		ObjectMeta: meta.ObjectMeta{Name: name, UID: types.UID(name + "-uid"), ResourceVersion: "1", Labels: map[string]string{core.LabelArchStable: arch, core.LabelOSStable: "linux"}},
		Status:     core.NodeStatus{NodeInfo: core.NodeSystemInfo{Architecture: arch, OperatingSystem: "linux"}, Conditions: []core.NodeCondition{{Type: core.NodeReady, Status: core.ConditionTrue}}, Allocatable: core.ResourceList{core.ResourceCPU: resource.MustParse(cpu), core.ResourceMemory: resource.MustParse("2Gi"), core.ResourcePods: resource.MustParse("16")}},
	}
}

func evacuationTestPod(name string) core.Pod {
	return core.Pod{
		ObjectMeta: meta.ObjectMeta{Name: name, Namespace: "test", UID: types.UID(name + "-uid"), ResourceVersion: "1"},
		Spec:       core.PodSpec{NodeName: "source", Containers: []core.Container{{Name: "app", Resources: core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("600m")}}}}},
		Status:     core.PodStatus{Phase: core.PodRunning, Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}},
	}
}

func TestEvacuationFit(t *testing.T) {
	t.Run("F14-A reserves capacity once and excludes other architectures", func(t *testing.T) {
		source, small, other := evacuationTestNode("source", "arm64", "4"), evacuationTestNode("small", "arm64", "1"), evacuationTestNode("other", "amd64", "8")
		p, q := evacuationTestPod("app-1"), evacuationTestPod("app-2")
		owner := evacuationOwner{kind: "ReplicaSet", name: "app", uid: "owner", revision: "1", replicas: 2}
		result := planEvacuation(evacuationInput{source: &source, nodes: []core.Node{source, small, other}, pods: []core.Pod{p, q}, owners: map[types.UID]evacuationOwner{p.UID: owner, q.UID: owner}, coverage: "complete"})
		if result.preview.Eligible || len(result.preview.Groups) != 1 {
			t.Fatalf("aggregate shortage was not recorded: %+v", result.preview)
		}
		rows := result.preview.Groups[0].Pods
		if len(rows) != 2 || rows[0].Destination != "small" || rows[1].Disposition != "blocked" {
			t.Fatalf("unexpected simulated placement: %+v", rows)
		}
		if slices.ContainsFunc(result.preview.Candidates, func(c evacuationCandidate) bool { return c.Name == "source" }) {
			t.Fatalf("source appeared as a destination")
		}
	})
}
