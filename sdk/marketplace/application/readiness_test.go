package application

import (
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"testing"
)

func TestRequiredHTTPReadiness(t *testing.T) {
	port := core.ContainerPort{Name: "web", ContainerPort: 8096}
	check := Check{Type: "http", Endpoint: "ui", Path: "/System/Info/Public", RequireReadinessProbe: true}
	probe := &core.Probe{ProbeHandler: core.ProbeHandler{HTTPGet: &core.HTTPGetAction{Port: intstr.FromString("web"), Path: check.Path}}}
	if !matchesHTTPReadiness(probe, port, check.Path) || matchesHTTPReadiness(nil, port, check.Path) {
		t.Fatal("missing or incorrect readiness")
	}
	for _, change := range []func(*core.HTTPGetAction){
		func(h *core.HTTPGetAction) { h.Host = "other" },
		func(h *core.HTTPGetAction) { h.HTTPHeaders = []core.HTTPHeader{{Name: "Host", Value: "other"}} },
		func(h *core.HTTPGetAction) { h.Port = intstr.FromString("wrong") },
		func(h *core.HTTPGetAction) { h.Port = intstr.FromInt32(8097) },
		func(h *core.HTTPGetAction) { h.Path = "/health" },
		func(h *core.HTTPGetAction) { h.Scheme = core.URISchemeHTTPS },
	} {
		p := probe.DeepCopy()
		change(p.HTTPGet)
		if matchesHTTPReadiness(p, port, check.Path) {
			t.Fatal("unverified destination")
		}
	}
	probe.HTTPGet.Port = intstr.FromInt32(8096)
	if !matchesHTTPReadiness(probe, port, check.Path) {
		t.Fatal("numeric port")
	}
}

func TestHTTPReadinessBelongsToTheServingContainer(t *testing.T) {
	path := "/System/Info/Public"
	pod := core.PodTemplateSpec{}
	pod.Labels = map[string]string{"app": "test"}
	pod.Spec.Containers = []core.Container{
		{Name: "app", Ports: []core.ContainerPort{{Name: "http", ContainerPort: 8096}}},
		{Name: "helper", ReadinessProbe: &core.Probe{ProbeHandler: core.ProbeHandler{HTTPGet: &core.HTTPGetAction{Path: path, Port: intstr.FromString("http")}}}},
	}
	inv := inventory{pods: []core.PodTemplateSpec{pod}}
	port := core.ServicePort{Port: 8096, TargetPort: intstr.FromString("http")}
	if !inv.resolves(pod.Labels, port, 8096, "TCP") || inv.resolves(pod.Labels, port, 8096, "TCP", path) {
		t.Fatal("sidecar readiness must not qualify the app")
	}
	pod.Spec.Containers[0].ReadinessProbe = pod.Spec.Containers[1].ReadinessProbe
	if !inv.resolves(pod.Labels, port, 8096, "TCP", path) || inv.resolves(pod.Labels, port, 8096, "TCP", "/health") {
		t.Fatal("mismatched paths")
	}
}
