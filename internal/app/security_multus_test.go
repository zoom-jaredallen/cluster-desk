package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic/fake"

	virt "kubevirt.io/api/core/v1"
)

func TestSecondaryLifecycle(t *testing.T) {
	vm := sgTestGuest()
	m := client.SGMember{Namespace: "lab", Vm: "guest", UID: "original", Network: "lan", AttachmentUID: "nad"}
	other := client.SGMember{Namespace: "lab", Vm: "other", UID: "other", Network: "pod"}
	g := testGroup()
	g.Members = []client.SGMember{m}

	peer := testGroup()
	peer.Id = "fedcba9876543210"
	peer.Name = "peer"
	peer.Members = []client.SGMember{other}
	g.Rules = []client.SGRule{{Direction: "Ingress", Peer: g.Id, Protocol: "TCP", Port: 80}, {Direction: "Ingress", Peer: peer.Id, Protocol: "TCP", Port: 80}}
	inv := sgInventory{guests: map[string]*sgGuestInfo{"original": {vm: &vm}}, interfaces: map[client.SGMember]client.SGInterface{m: {Member: m, Provider: sgMulti, Attachment: "lab/lan"}, other: {Member: other, Provider: "multus"}}, secondary: map[string]*netv1.NetworkPolicy{}, dynamic: fake.NewSimpleDynamicClient(runtime.NewScheme()), providers: map[string]sgProvider{"lab/lan": {UID: "nad"}}}
	cm := &core.ConfigMap{ObjectMeta: meta.ObjectMeta{UID: "registry"}}
	plan := func() sgPlan { return inv.plan(cm, sgRegistry{Groups: []client.SGGroup{g, peer}}, "lab") }
	p := plan()
	if len(p.state.Blockers) > 0 || len(p.steps) != 2 || p.steps[0].resource.Kind != "MultiNetworkPolicy" || !strings.Contains(p.steps[1].resource.After, sgSecondary) {
		t.Fatal(p.state)
	}
	ctx := context.Background()
	run := func(p sgPlan) {
		t.Helper()
		if err := p.steps[0].run(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	run(p)
	api := inv.dynamic.Resource(sgMultiResource).Namespace("lab")
	name := p.steps[0].resource.Name
	refresh := func() *netv1.NetworkPolicy {
		obj, e := api.Get(ctx, name, meta.GetOptions{})
		if e != nil {
			t.Fatal(e)
		}
		got, e := readMulti(obj)
		if e != nil {
			t.Fatal(e)
		}
		got.UID = "policy"
		got.ResourceVersion = "1"
		inv.secondary["lab/"+name] = got
		return got
	}
	got := refresh()
	if got.Annotations[sgFor] != "lan" || len(got.Spec.Egress) != 0 || len(got.Spec.Ingress) != 1 || got.Spec.Ingress[0].From[0].PodSelector.MatchExpressions[0].Key != sgSecondary || got.Spec.PodSelector.MatchExpressions[0].Key != sgSecondary {
		t.Fatal(got)
	}
	obj, _ := api.Get(ctx, name, meta.GetOptions{})
	obj.SetUID("policy")
	obj.SetResourceVersion("1")
	if _, e := api.Update(ctx, obj, meta.UpdateOptions{}); e != nil {
		t.Fatal(e)
	}
	got.Annotations[sgFor] = "another"
	if len(plan().state.Blockers) == 0 {
		t.Fatal("target drift ignored")
	}
	refresh()
	g.Revision++
	g.Rules = nil
	run(plan())
	if len(refresh().Spec.Ingress) != 0 {
		t.Fatal("update failed")
	}
	g.Members = nil
	run(plan())
	if _, e := api.Get(ctx, name, meta.GetOptions{}); e == nil {
		t.Fatal("delete failed")
	}
}

func TestProviderPins(t *testing.T) {
	nad := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"config": "{}"}}}
	nad.SetUID("nad")
	ds := &apps.DaemonSet{ObjectMeta: meta.ObjectMeta{UID: "controller", Generation: 3}, Status: apps.DaemonSetStatus{ObservedGeneration: 3, DesiredNumberScheduled: 2, UpdatedNumberScheduled: 2, NumberReady: 2, NumberAvailable: 2}}
	pin := sgProvider{UID: "nad", ConfigSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("{}"))), ControllerUID: "controller", Generation: 3}
	if !pin.ready(nad, ds) {
		t.Fatal("valid pin rejected")
	}
	ds.Status.NumberReady = 1
	if pin.ready(nad, ds) {
		t.Fatal("partial readiness")
	}
	ds.Status.NumberReady = 2
	ds.Generation++
	if pin.ready(nad, ds) {
		t.Fatal("changed controller")
	}
	ds.Generation--
	nad.SetUID("replacement")
	if pin.ready(nad, ds) {
		t.Fatal("replacement network")
	}
	nad.SetUID("nad")
	nad.Object["spec"] = map[string]any{"config": "changed"}
	if pin.ready(nad, ds) {
		t.Fatal("config drift")
	}
	vm := sgTestGuest()
	s := &vm.Spec.Template.Spec
	s.Networks = []virt.Network{{Name: "lan", NetworkSource: virt.NetworkSource{Multus: &virt.MultusNetwork{NetworkName: "blue"}}}}
	s.Domain.Devices.Interfaces = []virt.Interface{{Name: "lan", InterfaceBindingMethod: virt.InterfaceBindingMethod{Bridge: &virt.InterfaceBridge{}}}}
	if !bridgeAttachment(s, "lab", "lan", "lab/blue") {
		t.Fatal("unique bridge rejected")
	}
	s.Networks = append(s.Networks, s.Networks[0])
	if bridgeAttachment(s, "lab", "lan", "lab/blue") {
		t.Fatal("ambiguous attachment")
	}
}

func TestDedicatedPool(t *testing.T) {
	t.Setenv("CLUSTERDESK_ARM64_DEDICATED", "true")
	for _, arch := range []string{"arm64", "amd64"} {
		spec := newPool("lab", client.PoolCreate{Architecture: arch, CPU: 2, MemoryMiB: 512}).Spec.VirtualMachineTemplate.Spec.Template.Spec
		dedicated := arch == "arm64"
		if spec.Domain.CPU.DedicatedCPUPlacement != dedicated || (spec.NodeSelector["kubevirt.io/cpumanager"] == "true") != dedicated {
			t.Fatal(arch)
		}
		if dedicated && (spec.Domain.Resources.Requests.Cpu().Value() != 2 || spec.Domain.Resources.Limits.Memory().Value() != 512<<20) {
			t.Fatal(spec.Domain.Resources)
		}
	}
}

// Run only against a disposable cluster with the upstream MultiNetworkPolicy CRD.
// This exercises API persistence and admission. Packet qualification needs guests.
func TestSecondaryAPISandbox(t *testing.T) {
	path := os.Getenv("CLUSTERDESK_TEST_MULTUS_KUBECONFIG")
	if path == "" {
		t.Skip("requires isolated API server")
	}
	conn, err := kube.Local(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	clients := kube.NewClients(conn.Base, conn.Client(""))
	coreAPI, err := clients.CoreV1()
	if err != nil {
		t.Fatal(err)
	}
	dyn, err := clients.Dynamic()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ns, err := coreAPI.Namespaces().Create(ctx, &core.Namespace{ObjectMeta: meta.ObjectMeta{GenerateName: "desk-sg-test-"}}, meta.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := coreAPI.Namespaces().Delete(ctx, ns.Name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &ns.UID}}); err != nil {
			t.Error(err)
		}
	}()
	m := client.SGMember{Namespace: ns.Name, Vm: "guest", UID: "original", Network: "lan", AttachmentUID: "nad"}
	vm := sgTestGuest()
	vm.Namespace = ns.Name
	key := ns.Name + "/blue"
	inv := sgInventory{guests: map[string]*sgGuestInfo{"original": {vm: &vm}}, interfaces: map[client.SGMember]client.SGInterface{m: {Member: m, Provider: sgMulti, Attachment: key}}, secondary: map[string]*netv1.NetworkPolicy{}, dynamic: dyn, providers: map[string]sgProvider{key: {UID: "nad"}}}
	api := dyn.Resource(sgMultiResource).Namespace(ns.Name)
	g := testGroup()
	g.Members = []client.SGMember{m}
	g.Egress = true
	g.Rules = []client.SGRule{{Direction: "Ingress", Protocol: "TCP", Port: 80, Peer: g.Id}, {Direction: "Egress", Protocol: "UDP", Port: 53, Cidr: "192.0.2.1/32"}}
	for _, action := range []string{"Create", "Update", "Delete"} {
		p := sgPlan{scope: ns.Name, revisions: map[string]string{}}
		inv.multiPlan(&p, []client.SGGroup{g}, "registry")
		if len(p.state.Blockers) > 0 || len(p.steps) != 2 {
			t.Fatal(action, p.state)
		}
		for _, step := range p.steps {
			if step.resource.Action != action {
				t.Fatal(step.resource)
			}
			for _, dry := range [][]string{{meta.DryRunAll}, nil} {
				if err := step.run(ctx, dry); err != nil {
					t.Fatal(action, err)
				}
			}
		}
		list, err := api.List(ctx, meta.ListOptions{})
		if err != nil {
			t.Fatal(err)
		}
		inv.secondary = map[string]*netv1.NetworkPolicy{}
		for i := range list.Items {
			policy, err := readMulti(&list.Items[i])
			if err != nil {
				t.Fatal(err)
			}
			inv.secondary[ns.Name+"/"+policy.Name] = policy
		}
		if action == "Delete" && len(list.Items) != 0 {
			t.Fatal("cleanup failed")
		}
		if action == "Update" {
			g.Members = nil
		}
		g.Revision++
		g.Rules = nil
	}
}

func TestSecondaryInventoryOptIn(t *testing.T) {
	vm := sgTestGuest()
	spec := &vm.Spec.Template.Spec
	spec.Networks = append(spec.Networks, virt.Network{Name: "lan", NetworkSource: virt.NetworkSource{Multus: &virt.MultusNetwork{NetworkName: "blue"}}})
	spec.Domain.Devices.Interfaces = append(spec.Domain.Devices.Interfaces, virt.Interface{Name: "lan", InterfaceBindingMethod: virt.InterfaceBindingMethod{Bridge: &virt.InterfaceBridge{}}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		send := func(v any) { json.NewEncoder(w).Encode(v) }
		switch r.URL.Path {
		case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines":
			send(virt.VirtualMachineList{Items: []virt.VirtualMachine{vm}})
		case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances":
			send(virt.VirtualMachineInstanceList{})
		case "/api/v1/namespaces/lab/pods":
			send(core.PodList{})
		case "/apis/networking.k8s.io/v1/namespaces/lab/networkpolicies":
			send(netv1.NetworkPolicyList{})
		case "/apis/k8s.cni.cncf.io/v1/namespaces/lab/network-attachment-definitions/blue":
			fmt.Fprint(w, `{"apiVersion":"k8s.cni.cncf.io/v1","kind":"NetworkAttachmentDefinition","metadata":{"uid":"nad"},"spec":{"config":"{}"}}`)
		case "/apis/apps/v1/namespaces/system/daemonsets/provider":
			if os.Getenv("CLUSTERDESK_MULTUS_POLICIES") == "" {
				t.Error("unexpected controller lookup")
			}
			send(apps.DaemonSet{ObjectMeta: meta.ObjectMeta{UID: "daemon", Generation: 1}, Status: apps.DaemonSetStatus{ObservedGeneration: 1, DesiredNumberScheduled: 1, UpdatedNumberScheduled: 1, NumberReady: 1, NumberAvailable: 1}})
		case "/apis/k8s.cni.cncf.io/v1beta1/namespaces/lab/multi-networkpolicies":
			if os.Getenv("CLUSTERDESK_MULTUS_POLICIES") == "" {
				t.Error("unexpected policy lookup")
			}
			fmt.Fprint(w, `{"apiVersion":"k8s.cni.cncf.io/v1beta1","kind":"MultiNetworkPolicyList","items":[]}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	clients := kube.NewClients(server.URL, server.Client())
	read := func(raw string) *sgInventory {
		t.Setenv("CLUSTERDESK_MULTUS_POLICIES", raw)
		inv, err := readSGInventory(context.Background(), server.URL, server.Client(), clients, []string{"lab"})
		if err != nil {
			t.Fatal(err)
		}
		return inv
	}
	m := client.SGMember{Namespace: "lab", Vm: "guest", UID: "original", Network: "lan", AttachmentUID: "nad"}
	if read("").interfaces[m].Provider != "multus" {
		t.Fatal("implicit activation")
	}
	pin := sgProvider{UID: "nad", ConfigSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("{}"))), Controller: "system/provider", ControllerUID: "daemon", Generation: 1}
	config := func() string { raw, _ := json.Marshal(map[string]sgProvider{"lab/blue": pin}); return string(raw) }
	inv := read(config())
	if len(inv.blockers) > 0 || inv.interfaces[m].Provider != sgMulti {
		t.Fatal(inv.blockers, inv.interfaces)
	}
	pin.Generation++
	if len(read(config()).blockers) == 0 {
		t.Fatal("controller drift must block rollout")
	}
	g := inv.guests["original"]
	g.launchers = []core.Pod{{ObjectMeta: meta.ObjectMeta{Annotations: map[string]string{"k8s.v1.cni.cncf.io/network-status": `[{"name":"lab/blue","interface":"net1"}]`}}}}
	if !reportedAttachment(g, "lab/blue") || reportedAttachment(g, "lab/other") {
		t.Fatal("wrong active attachment")
	}
	g.launchers = append(g.launchers, core.Pod{})
	if reportedAttachment(g, "lab/blue") {
		t.Fatal("missing migration attachment")
	}
}
