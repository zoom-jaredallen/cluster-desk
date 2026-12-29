package app

import (
	"encoding/json"
	"net/http"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	d "k8s.io/api/discovery/v1"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	virt "kubevirt.io/api/core/v1"
	pool "kubevirt.io/api/pool/v1beta1"
	"maps"
	"strings"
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

func TestLBPorts(t *testing.T) {
	p := client.LBPort{Name: "web", Protocol: "TCP", Port: 80, Target: "8080"}
	for _, x := range []client.LBPort{p, {Name: "other", Protocol: "TCP", Port: 80, Target: "8081"}, {Name: "web", Protocol: "UDP", Port: 53, Target: "53"}, {Name: "bad", Protocol: "UDP", Port: 53, Target: "0"}} {
		if _, e := lbPorts([]client.LBPort{p, x}, nil); e == nil {
			t.Fatal(x)
		}
	}
	if _, e := lbPorts([]client.LBPort{p}, []virt.Port{{Port: 8081}}); e == nil {
		t.Fatal("accepted undeclared guest port")
	}
	if _, e := lbPorts([]client.LBPort{p}, nil); e != nil {
		t.Fatal(e)
	}
}

func TestLBPoolIdentity(t *testing.T) {
	p := newPool("lab", client.PoolCreate{Name: "workers", Architecture: "amd64", CPU: 1, MemoryMiB: 512, Replicas: 1, Image: "example.com/guest:v1"})
	p.UID = "pool"
	p.ResourceVersion = "1"
	yes := true
	owner := func(kind, name string, uid types.UID) []m.OwnerReference {
		version := "kubevirt.io/v1"
		if kind == "VirtualMachinePool" {
			version = "pool.kubevirt.io/v1beta1"
		}
		return []m.OwnerReference{{APIVersion: version, Kind: kind, Name: name, UID: uid, Controller: &yes}}
	}
	labels := maps.Clone(p.Spec.Selector.MatchLabels)
	labels["kubevirt.io"] = "virt-launcher"
	vm := &virt.VirtualMachine{ObjectMeta: m.ObjectMeta{Name: "worker", Namespace: "lab", UID: "vm", Labels: labels, OwnerReferences: owner("VirtualMachinePool", p.Name, p.UID)}, Spec: p.Spec.VirtualMachineTemplate.Spec}
	i := &virt.VirtualMachineInstance{ObjectMeta: m.ObjectMeta{Name: vm.Name, Namespace: "lab", UID: "i", OwnerReferences: owner("VirtualMachine", vm.Name, vm.UID)}, Spec: vm.Spec.Template.Spec}
	pod := v1.Pod{ObjectMeta: m.ObjectMeta{Namespace: "lab", Name: "launcher", UID: "pod", Labels: labels, OwnerReferences: owner("VirtualMachineInstance", i.Name, i.UID)}}
	a := lbInventory{pools: map[string]*pool.VirtualMachinePool{p.Name: p}, vms: map[string]*virt.VirtualMachine{vm.Name: vm}, instances: map[string]*virt.VirtualMachineInstance{i.Name: i}, pods: []m.ObjectMeta{pod.ObjectMeta}}
	b := a.binding("VirtualMachinePool", p.Name, false)
	if b.target.Reason != "" || len(b.members) != 1 {
		t.Fatal(b)
	}
	t.Run("launcher handoff changes reviewed membership", func(t *testing.T) {
		source := pod.DeepCopy()
		now := m.Now()
		source.DeletionTimestamp = &now
		destination := pod.DeepCopy()
		destination.Name, destination.UID = "destination", "new"
		list := v1.PodList{TypeMeta: m.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: []v1.Pod{*source, *destination}}
		h := inventoryClient(func(*http.Request) (int, string) {
			data, err := json.Marshal(list)
			if err != nil {
				t.Fatal(err)
			}
			return 200, string(data)
		})
		s := Server{Cluster: &kube.Connection{Base: "https://cluster.invalid"}}
		current := a
		observe := func() lbBinding {
			pods, err := s.targetPods(t.Context(), h, "lab")()
			if err != nil {
				t.Fatal(err)
			}
			current.pods = pods
			binding := current.binding("VirtualMachinePool", p.Name, false)
			if binding.target.Reason != "" {
				t.Fatal(binding.target.Reason)
			}
			return binding
		}
		both := observe()
		if len(both.members) != 2 || both.members[0].PodUID != "new" || both.members[1].PodUID != "pod" {
			t.Fatal(both.members)
		}
		list.Items[0].Status.Phase = v1.PodSucceeded
		moved := observe()
		if len(moved.members) != 1 || moved.members[0].PodUID != "new" || lbToken(moved.members) == lbToken(b.members) {
			t.Fatal(moved.members)
		}
	})
	svc := &v1.Service{ObjectMeta: m.ObjectMeta{Name: "web", Namespace: "lab", UID: "service", ResourceVersion: "3", Labels: b.labels, OwnerReferences: []m.OwnerReference{b.owner}}, Spec: v1.ServiceSpec{Selector: b.selector}}
	if _, e := a.owned(svc); e != nil {
		t.Fatal(e)
	}
	foreign := vm.DeepCopy()
	foreign.Name = "foreign"
	foreign.UID = "other"
	foreign.OwnerReferences = nil
	foreign.Labels = nil
	a.vms[foreign.Name] = foreign
	if a.binding("VirtualMachinePool", p.Name, false).target.Reason == "" {
		t.Fatal("foreign stopped template accepted")
	}
	delete(a.vms, foreign.Name)
	svc.Spec.ExternalIPs = []string{"192.0.2.1"}
	if _, err := a.owned(svc); err == nil {
		t.Fatal("unsupported Service was writable")
	}
	svc.Spec.ExternalIPs = nil
	a.pods[0].OwnerReferences = nil
	if a.binding("VirtualMachinePool", p.Name, false).target.Reason == "" {
		t.Fatal("foreign launcher matched")
	}
	p.UID = "replacement"
	if _, e := a.owned(svc); e == nil {
		t.Fatal("replacement inherited ownership")
	}
}

func TestLBPreservesAllocations(t *testing.T) {
	v := &v1.Service{ObjectMeta: m.ObjectMeta{Labels: map[string]string{serviceManager: "cluster-desk"}, Annotations: map[string]string{"provider.example/address": "192.0.2.5"}}, Spec: v1.ServiceSpec{ClusterIP: "10.0.0.1", Type: "LoadBalancer", Ports: []v1.ServicePort{{Name: "web", Protocol: "TCP", NodePort: 31000}}}}
	in := client.LBChange{Type: "NodePort", Affinity: "ClientIP", Traffic: "Local", Ports: []client.LBPort{{Name: "web", Protocol: "TCP", Port: 80, Target: "8080"}}}
	if err := lbConfigure(v, in, lbBinding{}); err != nil || v.Spec.Ports[0].NodePort != 31000 || v.Spec.ExternalTrafficPolicy != "Local" || v.Spec.SessionAffinity != "ClientIP" {
		t.Fatal(v, err)
	}
	in.Type = "ClusterIP"
	if err := lbConfigure(v, in, lbBinding{}); err != nil || v.Spec.Ports[0].NodePort != 0 || v.Spec.ClusterIP != "10.0.0.1" || v.Spec.ExternalTrafficPolicy != "" || len(v.Annotations) != 1 {
		t.Fatal(v, err)
	}
	v.Labels["kustomize.toolkit.fluxcd.io/name"] = "apps"
	if !lbExternal(v) {
		t.Fatal("Flux ownership ignored")
	}
}
func TestLBControllerAssignedAddress(t *testing.T) {
	v := &v1.Service{ObjectMeta: m.ObjectMeta{Annotations: map[string]string{"kube-vip.io/loadbalancerIPs": "192.0.2.7"}}, Spec: v1.ServiceSpec{Type: "LoadBalancer", LoadBalancerIP: "192.0.2.7"}}
	if !lbSupported(v) {
		t.Fatal("controller-assigned address disabled ordinary edits")
	}
	if err := lbConfigure(v.DeepCopy(), client.LBChange{Type: "ClusterIP", Ports: []client.LBPort{{Name: "web", Protocol: "TCP", Port: 80, Target: "80"}}}, lbBinding{}); err == nil {
		t.Fatal("unsafe kube-vip downgrade")
	}
	raw := string(lbPatch(v, v))
	if strings.Contains(raw, "loadBalancerIP") {
		t.Fatal("must leave address management to the controller")
	}
}
func TestLBRejectsRetainedAddressAndAdmissionDrift(t *testing.T) {
	v := &v1.Service{ObjectMeta: m.ObjectMeta{Labels: map[string]string{serviceManager: "cluster-desk"}, OwnerReferences: []m.OwnerReference{{Kind: "VirtualMachinePool", UID: "owner"}}}, Spec: v1.ServiceSpec{Type: "ClusterIP", LoadBalancerIP: "192.0.2.8", Ports: []v1.ServicePort{{Name: "web", Protocol: "TCP", Port: 80}}}}
	if lbConfigure(v.DeepCopy(), client.LBChange{Type: "LoadBalancer", Ports: []client.LBPort{{Name: "web", Protocol: "TCP", Port: 80, Target: "80"}}}, lbBinding{}) == nil {
		t.Fatal("reused a retained address")
	}
	v.Spec.LoadBalancerIP = ""
	if !lbAdmitted(v, v) {
		t.Fatal("rejected identical Service")
	}
	for _, mutate := range []func(*v1.Service){
		func(s *v1.Service) { s.Spec.ExternalIPs = []string{"192.0.2.2"} },
		func(s *v1.Service) { s.Spec.PublishNotReadyAddresses = true },
		func(s *v1.Service) { s.OwnerReferences[0].Kind = "Other" },
		func(s *v1.Service) { delete(s.Labels, serviceManager) },
	} {
		got := v.DeepCopy()
		mutate(got)
		if lbAdmitted(v, got) {
			t.Fatal("admission drift accepted")
		}
	}
}

func TestLBUnknownEndpoints(t *testing.T) {
	yes := true
	s := &v1.Service{ObjectMeta: m.ObjectMeta{Name: "web", UID: "one"}}
	sl := d.EndpointSlice{ObjectMeta: m.ObjectMeta{Labels: map[string]string{d.LabelServiceName: "web"}, OwnerReferences: []m.OwnerReference{{Controller: &yes, APIVersion: "v1", Kind: "Service", Name: "web", UID: "one"}}}, Endpoints: []d.Endpoint{{Addresses: []string{"10.0.0.1"}}}}
	for _, manual := range []bool{false, true} {
		if manual {
			sl.OwnerReferences = nil
		}
		r := lbSummary(s, []d.EndpointSlice{sl}, true, true)
		if r.Known || r.Status != "Readiness unknown" || manual && len(r.Warnings) == 0 {
			t.Fatal(r)
		}
	}
}
