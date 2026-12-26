package app

import (
	"reflect"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auto "k8s.io/api/autoscaling/v2"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func horizontalFixture() (horizontalScalingEvidence, auto.HorizontalPodAutoscaler, client.CapacityTarget) {
	d := &apps.Deployment{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "web", UID: "deployment", ResourceVersion: "1"}}
	d.Spec.Template.Spec.Containers = []core.Container{{Name: "app", Resources: core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("100m")}}}}
	e := horizontalScalingEvidence{
		namespace: "lab", deployment: d,
		target:       client.CapacityTarget{Kind: "Deployment", Name: "web", UID: "deployment", ResourceVersion: "1"},
		policies:     diagnosticList[auto.HorizontalPodAutoscaler]{state: "available", items: []auto.HorizontalPodAutoscaler{}},
		metricsState: "available",
		pods: diagnosticList[core.Pod]{state: "available", items: []core.Pod{{
			ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "web-1", UID: "pod", ResourceVersion: "2"},
			Spec:       *d.Spec.Template.Spec.DeepCopy(),
			Status:     core.PodStatus{Phase: core.PodRunning},
		}}},
	}
	minimum, cpu := int32(2), int32(70)
	h := auto.HorizontalPodAutoscaler{
		ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "web-cpu", UID: "policy", ResourceVersion: "7"},
		Spec: auto.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: auto.CrossVersionObjectReference{APIVersion: "apps/v1", Kind: "Deployment", Name: "web"},
			MinReplicas:    &minimum, MaxReplicas: 8,
			Metrics: []auto.MetricSpec{{Type: auto.ResourceMetricSourceType, Resource: &auto.ResourceMetricSource{
				Name: core.ResourceCPU, Target: auto.MetricTarget{Type: auto.UtilizationMetricType, AverageUtilization: &cpu},
			}}},
		},
	}
	return e, h, client.CapacityTarget{Kind: "HorizontalPodAutoscaler", Name: "web-cpu", UID: "policy", ResourceVersion: "7"}
}

func TestHorizontalScalingCPU(t *testing.T) {
	e, h, id := horizontalFixture()
	before, original := h.DeepCopy(), e.deployment.DeepCopy()
	if err := e.checkReplicaChange(); err != nil {
		t.Fatal(err)
	}
	if err := e.checkCPUPolicy(nil, &h.Spec); err != nil {
		t.Fatal(err)
	}
	e.policies.items = append(e.policies.items, h)
	if err := e.checkCPUPolicy(&id, &h.Spec); err != nil {
		t.Fatal(err)
	}
	if err := e.checkReplicaChange(); err == nil {
		t.Fatal("allowed manual or Git scale with an active HPA")
	}
	if err := e.checkCPUPolicy(nil, &h.Spec); err == nil {
		t.Fatal("allowed second autoscaler")
	}
	e.metricsState = "denied"
	if err := e.checkCPUPolicy(&id, nil); err != nil {
		t.Fatal("missing metrics blocked independent removal", err)
	}
	if !reflect.DeepEqual(before, &e.policies.items[0]) || !reflect.DeepEqual(original, e.deployment) {
		t.Fatal("validation modified input")
	}
}

func TestHorizontalScalingCoverage(t *testing.T) {
	for _, state := range []string{"denied", "partial", "unavailable", "missing", "stale", ""} {
		t.Run(state, func(t *testing.T) {
			e, h, _ := horizontalFixture()
			e.policies.state = state
			for _, err := range []error{e.checkReplicaChange(), e.checkCPUPolicy(nil, &h.Spec)} {
				k, ok := err.(*kube.Error)
				if !ok || (state == "denied" && k.Code != 403) {
					t.Fatalf("uncertain inventory lost: %v", err)
				}
			}
			e.policies.state = "available"
			e.metricsState = state
			if err := e.checkCPUPolicy(nil, &h.Spec); err == nil || !strings.Contains(err.Error(), "metrics") {
				t.Fatalf("missing metrics accepted or misclassified: %v", err)
			}
			if err := e.checkReplicaChange(); err != nil {
				t.Fatal("metrics required for manual scale", err)
			}
		})
	}
	e, h, _ := horizontalFixture()
	e.policies.items = nil
	if err := e.checkReplicaChange(); err == nil {
		t.Fatal("nil list treated as confirmed absence")
	}
	e.policies.items = make([]auto.HorizontalPodAutoscaler, diagnosticPages*diagnosticPageSize+1)
	for i := range e.policies.items {
		e.policies.items[i] = h
		e.policies.items[i].Spec.ScaleTargetRef.Name = "other"
	}
	if err := e.checkReplicaChange(); err == nil {
		t.Fatal("oversize list treated as complete")
	}
}

func TestHorizontalScalingTarget(t *testing.T) {
	for _, change := range []func(*auto.CrossVersionObjectReference){
		func(r *auto.CrossVersionObjectReference) { r.Kind = "StatefulSet" },
		func(r *auto.CrossVersionObjectReference) { r.Name = "other" },
		func(r *auto.CrossVersionObjectReference) { r.APIVersion = "example.org/v1" },
	} {
		e, h, _ := horizontalFixture()
		change(&h.Spec.ScaleTargetRef)
		e.policies.items = append(e.policies.items, h)
		if err := e.checkReplicaChange(); err != nil {
			t.Fatal("unrelated resource matched", err)
		}
		if err := e.checkCPUPolicy(nil, &h.Spec); err == nil {
			t.Fatal("proposal for an unrelated target")
		}
	}
	for _, version := range []string{"", "apps/v1beta1", "extensions/v1beta1", "apps/v1/v2"} {
		e, h, _ := horizontalFixture()
		h.Spec.ScaleTargetRef.APIVersion = version
		e.policies.items = append(e.policies.items, h)
		if err := e.checkReplicaChange(); err == nil {
			t.Fatalf("unresolved Deployment reference %q allowed", version)
		}
	}
}

func TestHorizontalScalingLowercaseAlias(t *testing.T) {
	e, h, id := horizontalFixture()
	spec := h.Spec.DeepCopy()
	h.Spec.ScaleTargetRef.Kind = "deployment"
	e.policies.items = append(e.policies.items, h)
	if e.checkReplicaChange() == nil || e.checkCPUPolicy(nil, spec) == nil {
		t.Fatal("overlooked the lowercase Deployment alias registered by Kubernetes discovery")
	}
	if e.checkCPUPolicy(&id, spec) == nil || e.checkCPUPolicy(&id, nil) == nil {
		t.Fatal("allowed changes to a noncanonical target")
	}
}

func TestHorizontalScalingRecheck(t *testing.T) {
	for name, change := range map[string]func(*horizontalScalingEvidence, *auto.HorizontalPodAutoscaler){
		"deployment replaced": func(e *horizontalScalingEvidence, _ *auto.HorizontalPodAutoscaler) { e.deployment.UID = "new" },
		"deployment modified": func(e *horizontalScalingEvidence, _ *auto.HorizontalPodAutoscaler) {
			e.deployment.ResourceVersion = "2"
		},
		"no reviewed revision": func(e *horizontalScalingEvidence, _ *auto.HorizontalPodAutoscaler) { e.target.ResourceVersion = "" },
		"another scope":        func(e *horizontalScalingEvidence, _ *auto.HorizontalPodAutoscaler) { e.namespace = "other" },
		"foreign policy":       func(_ *horizontalScalingEvidence, h *auto.HorizontalPodAutoscaler) { h.Namespace = "foreign" },
		"competing owner": func(e *horizontalScalingEvidence, h *auto.HorizontalPodAutoscaler) {
			other := *h
			other.Name = "competing"
			other.UID = "second"
			e.policies.items = append(e.policies.items, other)
		},
		"policy replaced": func(_ *horizontalScalingEvidence, h *auto.HorizontalPodAutoscaler) { h.UID = "replacement" },
		"policy changed":  func(_ *horizontalScalingEvidence, h *auto.HorizontalPodAutoscaler) { h.ResourceVersion = "8" },
		"policy renamed":  func(_ *horizontalScalingEvidence, h *auto.HorizontalPodAutoscaler) { h.Name = "other" },
		"policy deleting": func(_ *horizontalScalingEvidence, h *auto.HorizontalPodAutoscaler) {
			now := meta.Now()
			h.DeletionTimestamp = &now
		},
		"managed policy": func(_ *horizontalScalingEvidence, h *auto.HorizontalPodAutoscaler) {
			h.Labels = map[string]string{"app.kubernetes.io/managed-by": "Helm"}
		},
		"parent owner": func(_ *horizontalScalingEvidence, h *auto.HorizontalPodAutoscaler) {
			h.OwnerReferences = []meta.OwnerReference{{Kind: "ScaledObject"}}
		},
		"Flux takes over": func(e *horizontalScalingEvidence, _ *auto.HorizontalPodAutoscaler) {
			e.deployment.Labels = map[string]string{"kustomize.toolkit.fluxcd.io/name": "git"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, h, id := horizontalFixture()
			change(&e, &h)
			e.policies.items = append(e.policies.items, h)
			if e.checkReplicaChange() == nil || e.checkCPUPolicy(&id, &h.Spec) == nil || e.checkCPUPolicy(&id, nil) == nil {
				t.Fatal("accepted unsafe mutation")
			}
		})
	}
	e, h, id := horizontalFixture()
	if e.checkCPUPolicy(&id, &h.Spec) == nil || e.checkCPUPolicy(&id, nil) == nil {
		t.Fatal("vanished owner allowed")
	}
	e.deployment.ManagedFields = []meta.ManagedFieldsEntry{{Manager: "kustomize-controller"}}
	if e.checkCPUPolicy(nil, &h.Spec) == nil {
		t.Fatal("allowed direct CPU policy for Git-managed Deployment")
	}
	if err := e.checkReplicaChange(); err != nil {
		t.Fatal("the HPA guard must compose with separate Git ownership checks", err)
	}
	e.deployment.UID = "new"
	if e.checkReplicaChange() == nil {
		t.Fatal("allowed replica change after UID replacement")
	}
}

func TestHorizontalScalingSimplePoliciesOnly(t *testing.T) {
	for name, change := range map[string]func(*auto.HorizontalPodAutoscalerSpec){
		"zero min":      func(s *auto.HorizontalPodAutoscalerSpec) { *s.MinReplicas = 0 },
		"reversed":      func(s *auto.HorizontalPodAutoscalerSpec) { s.MaxReplicas = 1 },
		"zero max":      func(s *auto.HorizontalPodAutoscalerSpec) { s.MaxReplicas = 0 },
		"excessive max": func(s *auto.HorizontalPodAutoscalerSpec) { s.MaxReplicas = 1001 },
		"missing min":   func(s *auto.HorizontalPodAutoscalerSpec) { s.MinReplicas = nil },
		"zero CPU":      func(s *auto.HorizontalPodAutoscalerSpec) { *s.Metrics[0].Resource.Target.AverageUtilization = 0 },
		"missing value": func(s *auto.HorizontalPodAutoscalerSpec) { s.Metrics[0].Resource.Target.AverageUtilization = nil },
		"mixed target": func(s *auto.HorizontalPodAutoscalerSpec) {
			s.Metrics[0].Resource.Target.Value = resource.NewQuantity(4, resource.DecimalSI)
		},
		"memory":       func(s *auto.HorizontalPodAutoscalerSpec) { s.Metrics[0].Resource.Name = core.ResourceMemory },
		"extra metric": func(s *auto.HorizontalPodAutoscalerSpec) { s.Metrics = append(s.Metrics, s.Metrics[0]) },
		"behavior":     func(s *auto.HorizontalPodAutoscalerSpec) { s.Behavior = &auto.HorizontalPodAutoscalerBehavior{} },
	} {
		t.Run(name, func(t *testing.T) {
			e, h, id := horizontalFixture()
			simple := h.Spec.DeepCopy()
			change(&h.Spec)
			if e.checkCPUPolicy(nil, &h.Spec) == nil {
				t.Fatal("unsafe create")
			}
			e.policies.items = append(e.policies.items, h)
			if existing, err := e.owner(); err != nil || existing == nil {
				t.Fatal("cannot inspect existing policy", err)
			}
			if e.checkCPUPolicy(&id, simple) == nil || e.checkCPUPolicy(&id, nil) == nil {
				t.Fatal("changed complex policy")
			}
		})
	}
}

func TestHorizontalScalingRequests(t *testing.T) {
	e, h, _ := horizontalFixture()
	pod := &e.deployment.Spec.Template.Spec
	pod.InitContainers = []core.Container{{Name: "setup"}}
	if err := e.checkCPUPolicy(nil, &h.Spec); err != nil {
		t.Fatal(err)
	}
	always := core.ContainerRestartPolicyAlways
	pod.InitContainers[0].RestartPolicy = &always
	if e.checkCPUPolicy(nil, &h.Spec) == nil {
		t.Fatal("missed restartable init container")
	}
	pod.InitContainers = nil
	pod.Containers = append(pod.Containers, core.Container{Name: "sidecar"})
	if e.checkCPUPolicy(nil, &h.Spec) == nil {
		t.Fatal("missed regular sidecar")
	}
	pod.Containers[1].Resources.Requests = core.ResourceList{core.ResourceCPU: resource.MustParse("0")}
	if e.checkCPUPolicy(nil, &h.Spec) == nil {
		t.Fatal("accepted zero CPU request")
	}
}

func TestHorizontalScalingK3sOwnership(t *testing.T) {
	for _, key := range []string{"helm.cattle.io/chart", "objectset.rio.cattle.io/id"} {
		for _, obj := range []string{"Deployment", "HorizontalPodAutoscaler"} {
			t.Run(key+"/"+obj, func(t *testing.T) {
				e, h, id := horizontalFixture()
				if obj == "Deployment" {
					e.deployment.Annotations = map[string]string{key: "chart"}
					if e.checkCPUPolicy(nil, &h.Spec) == nil {
						t.Error("allowed policy creation on a managed Deployment")
					}
				} else {
					h.Labels = map[string]string{key: "chart"}
				}
				e.policies.items = append(e.policies.items, h)
				if e.checkCPUPolicy(&id, &h.Spec) == nil || e.checkCPUPolicy(&id, nil) == nil {
					t.Error("allowed a change to a managed target")
				}
			})
		}
	}
}

func TestHorizontalScalingLiveRequests(t *testing.T) {
	for name, adjust := range map[string]func(*horizontalScalingEvidence){
		"unavailable": func(e *horizontalScalingEvidence) { e.pods.state = "denied" },
		"empty":       func(e *horizontalScalingEvidence) { e.pods.items = nil },
		"foreign":     func(e *horizontalScalingEvidence) { e.pods.items[0].Namespace = "other" },
		"injected": func(e *horizontalScalingEvidence) {
			s := &e.pods.items[0].Spec
			s.Containers = append(s.Containers, core.Container{Name: "proxy"})
		},
		"previous ReplicaSet": func(e *horizontalScalingEvidence) {
			old := e.pods.items[0].DeepCopy()
			old.Name, old.UID = "web-old", "older"
			old.Spec.Containers[0].Resources.Requests = nil
			e.pods.items = append(e.pods.items, *old)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, h, id := horizontalFixture()
			adjust(&e)
			if e.checkCPUPolicy(nil, &h.Spec) == nil {
				t.Error("allowed create with uncertain Pod requests")
			}
			e.policies.items = append(e.policies.items, h)
			if e.checkCPUPolicy(&id, &h.Spec) == nil {
				t.Error("allowed edit with uncertain Pod requests")
			}
			if err := e.checkCPUPolicy(&id, nil); err != nil {
				t.Error("could not remove policy", err)
			}
		})
	}
}
