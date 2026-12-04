package app

import (
	v1 "k8s.io/api/core/v1"
	d "k8s.io/api/discovery/v1"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"testing"
)

func TestLBEndpoints(t *testing.T) {
	yes := true
	svc := v1.Service{ObjectMeta: m.ObjectMeta{Name: "web", Namespace: "lab", UID: "now"}, Spec: v1.ServiceSpec{Type: "LoadBalancer"}}
	slice := d.EndpointSlice{ObjectMeta: m.ObjectMeta{Namespace: "lab", Labels: map[string]string{d.LabelServiceName: "web"}, OwnerReferences: []m.OwnerReference{{Controller: &yes, Kind: "Service", APIVersion: "v1", Name: "web", UID: "now"}}}, Endpoints: []d.Endpoint{{Addresses: []string{"10.0.0.1"}, Conditions: d.EndpointConditions{Ready: &yes}, TargetRef: &v1.ObjectReference{Kind: "Pod", UID: "one", Name: "p"}}}}
	old := slice.DeepCopy()
	old.OwnerReferences[0].UID = "old"
	old.Endpoints[0].TargetRef.UID = "two"
	r := lbSummary(&svc, []d.EndpointSlice{slice, slice, *old}, true, true)
	if r.Ready != 1 || r.Total != 1 || r.Status != "Address pending" {
		t.Fatal(r)
	}
	slice.Endpoints[0].Conditions.Terminating = &yes
	if lbSummary(&svc, []d.EndpointSlice{slice}, true, true).Ready != 0 || lbSummary(&svc, nil, false, false).Known {
		t.Fatal("misleading readiness")
	}
}
