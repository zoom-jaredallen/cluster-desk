package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
)

const sgTestID = "0123456789abcdef"

func testGroup() client.SGGroup {
	return client.SGGroup{Id: sgTestID, Name: "web", Revision: 1, Ingress: true, Rules: []client.SGRule{}, Members: []client.SGMember{}}
}
func TestGroupPeersAndIsolation(t *testing.T) {
	web, db := testGroup(), testGroup()
	db.Id = "fedcba9876543210"
	db.Name = "db"
	db.Egress = true
	a := client.SGMember{Namespace: "east", Vm: "app", UID: "one", Network: "pod"}
	b := client.SGMember{Namespace: "west", Vm: "app", UID: "two", Network: "pod"}
	lan := client.SGMember{Namespace: "east", Vm: "app", UID: "one", Network: "lan", AttachmentUID: "attachment"}
	web.Members = []client.SGMember{b, a, lan}
	db.Members = []client.SGMember{b}
	db.Rules = []client.SGRule{{Direction: "Ingress", Protocol: "TCP", Port: 5432, Peer: web.Id}, {Direction: "Egress", Protocol: "UDP", Port: 53, Cidr: "192.0.2.1/32"}}
	inv := sgInventory{interfaces: map[client.SGMember]client.SGInterface{a: {Provider: "primary"}, b: {Provider: "primary"}, lan: {Provider: "multus"}}}
	groups := []client.SGGroup{web, db}
	if err := validateGroups(groups); err != nil {
		t.Fatal(err)
	}
	state := client.SGState{}
	compile := func() map[string]*netv1.NetworkPolicy {
		return compilePolicies(groups, inv.targets(groups, &state), "registry", &state)
	}
	policies := compile()
	if len(policies) != 4 || len(state.Warnings) != 0 || len(state.Blockers) != 1 {
		t.Fatal(state)
	}
	spec := policies["west/cd-sg-"+db.Id].Spec
	out := policies["west/cd-sg-"+db.Id+"-egress"].Spec
	if !slices.Equal(spec.PolicyTypes, []netv1.PolicyType{netv1.PolicyTypeIngress}) || !slices.Equal(out.PolicyTypes, []netv1.PolicyType{netv1.PolicyTypeEgress}) || len(spec.Egress) != 0 || len(out.Ingress) != 0 || len(out.Egress) != 1 {
		t.Fatal("directions must remain independent")
	}
	if len(spec.Ingress) != 1 || len(spec.Ingress[0].From) != 2 || out.Egress[0].To[0].IPBlock.CIDR != "192.0.2.1/32" || *out.Egress[0].Ports[0].Protocol != core.ProtocolUDP {
		t.Fatal(spec)
	}
	for i, peer := range spec.Ingress[0].From {
		expected := web.Members[1-i]
		if peer.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != expected.Namespace || !slices.Equal(peer.PodSelector.MatchExpressions[0].Values, []string{expected.UID}) {
			t.Fatal(peer)
		}
	}
	slices.Reverse(groups[0].Members)
	if sgDigest(compile()) != sgDigest(policies) {
		t.Fatal("unstable compilation")
	}
	groups[0].Members = []client.SGMember{lan}
	policies = compile()
	spec = policies["west/cd-sg-"+db.Id].Spec
	if len(policies) != 2 || len(spec.Ingress) != 0 || !slices.Contains(spec.PolicyTypes, netv1.PolicyTypeIngress) {
		t.Fatal("empty peer must preserve isolation without adding an allowance")
	}
	groups[0].Members[0].AttachmentUID = "replaced"
	compile()
	if len(state.Blockers) == 0 {
		t.Fatal("replaced attachment accepted")
	}
}
func TestGroupValidationAndUndo(t *testing.T) {
	g := testGroup()
	for _, bad := range []client.SGRule{
		{Direction: "Ingress", Protocol: "TCP", Port: 22, Peer: "missing"},
		{Direction: "Ingress", Protocol: "TCP", Port: 22, Cidr: "192.0.2.1/24"},
		{Direction: "Ingress", Protocol: "TCP", Port: 0, Cidr: "192.0.2.0/24"},
		{Direction: "Egress", Protocol: "UDP", Port: 53, Cidr: "192.0.2.0/24"},
	} {
		g.Rules = []client.SGRule{bad}
		if validateGroups([]client.SGGroup{g}) == nil {
			t.Fatal(bad)
		}
	}
	g = testGroup()
	g.Rules = []client.SGRule{{Direction: "Ingress", Protocol: "TCP", Port: 443, Peer: g.Id}}
	reg := sgRegistry{Groups: []client.SGGroup{g}}
	g.Name = "renamed"
	next, err := sgEdit(reg, client.SGChange{Operation: "save", Groups: []client.SGGroup{g}})
	if err != nil || next.Groups[0].Revision != 2 {
		t.Fatal(next, err)
	}
	restored, err := sgEdit(next, client.SGChange{Operation: "rollback"})
	if err != nil || restored.Groups[0].Name != "web" || restored.Groups[0].Revision != 3 {
		t.Fatal(restored, err)
	}
}
func sgTestGuest() virt.VirtualMachine {
	template := &virt.VirtualMachineInstanceTemplateSpec{}
	template.Spec.Networks = []virt.Network{{Name: "pod", NetworkSource: virt.NetworkSource{Pod: &virt.PodNetwork{}}}}
	template.Spec.Domain.Devices.Interfaces = []virt.Interface{{Name: "pod", InterfaceBindingMethod: virt.InterfaceBindingMethod{Masquerade: &virt.InterfaceMasquerade{}}}}
	return virt.VirtualMachine{ObjectMeta: meta.ObjectMeta{Name: "guest", Namespace: "lab", UID: "original", ResourceVersion: "1"}, Spec: virt.VirtualMachineSpec{Template: template}}
}
func TestGroupLauncherTransition(t *testing.T) {
	vm := sgTestGuest()
	labels := map[string]string{sgGuest: "original", sgOwner: "registry"}
	vm.Spec.Template.ObjectMeta.Labels = labels
	pod := core.Pod{ObjectMeta: meta.ObjectMeta{Labels: labels}, Status: core.PodStatus{Phase: core.PodRunning}}
	g := sgGuestInfo{vm: &vm, instance: &virt.VirtualMachineInstance{ObjectMeta: meta.ObjectMeta{Labels: labels}, Spec: vm.Spec.Template.Spec}, launchers: []core.Pod{pod}}
	if launcherStatus(&g) != "Launcher matched" {
		t.Fatal(launcherStatus(&g))
	}
	g.launchers = append(g.launchers, core.Pod{})
	if launcherStatus(&g) == "Launcher matched" {
		t.Fatal("migration target pending")
	}
	g.instance.Spec.Networks = nil
	if launcherStatus(&g) != "Active pod interface differs" {
		t.Fatal(launcherStatus(&g))
	}
	vm.Spec.Template.Spec.Domain.Devices.Interfaces = nil
	if guestInterfaces(&g, nil)[0].Provider == "primary" {
		t.Fatal("unsupported binding")
	}
}
func TestGroupManagedPermissions(t *testing.T) {
	s := Server{Mode: "managed", Writes: true}
	for _, role := range []string{"viewer", "operator", "administrator"} {
		r := httptest.NewRequest("POST", "/api/v1/security-groups", nil).WithContext(context.WithValue(context.Background(), principalKey{}, principal{"user", role}))
		if s.permitWrite(r, "POST /api/v1/security-groups") != (role == "administrator") {
			t.Fatal(role)
		}
	}
}
func TestGroupReviewedRollout(t *testing.T) {
	t.Setenv("CLUSTERDESK_SECURITY_NAMESPACE", "management")
	var mu sync.Mutex
	vm := sgTestGuest()
	spec := &vm.Spec.Template.Spec
	spec.Networks = append(spec.Networks, virt.Network{Name: "secondary", NetworkSource: virt.NetworkSource{Multus: &virt.MultusNetwork{NetworkName: "lab/lan"}}})
	var registry *core.ConfigMap
	policies := []netv1.NetworkPolicy{}
	rejectLabel := true
	var writes []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("wrong identity")
		}
		w.Header().Set("Content-Type", "application/json")
		send := func(v any) { json.NewEncoder(w).Encode(v) }
		decode := func(v any) {
			if err := json.NewDecoder(r.Body).Decode(v); err != nil {
				t.Error(err)
			}
		}
		dry := r.URL.Query().Get("dryRun") == "All"
		const cm = "/api/v1/namespaces/management/configmaps"
		const kv = "/apis/kubevirt.io/v1/"
		const np = "/apis/networking.k8s.io/v1/"
		switch r.Method + " " + r.URL.Path {
		case "GET " + cm + "/" + sgRegistryName:
			if registry == nil {
				w.WriteHeader(404)
				return
			}
			send(registry)
		case "POST " + cm:
			var obj core.ConfigMap
			decode(&obj)
			obj.UID = "registry"
			obj.ResourceVersion = "7"
			if !dry {
				registry = &obj
				writes = append(writes, "save")
			}
			send(obj)
		case "GET " + kv + "virtualmachines":
			send(virt.VirtualMachineList{Items: []virt.VirtualMachine{vm}})
		case "GET " + kv + "virtualmachineinstances":
			send(virt.VirtualMachineInstanceList{Items: []virt.VirtualMachineInstance{}})
		case "GET /api/v1/pods":
			send(core.PodList{Items: []core.Pod{}})
		case "GET " + np + "networkpolicies":
			send(netv1.NetworkPolicyList{Items: policies})
		case "POST " + np + "namespaces/lab/networkpolicies":
			var obj netv1.NetworkPolicy
			decode(&obj)
			obj.UID = "policy"
			obj.ResourceVersion = "9"
			if !dry {
				policies = append(policies, obj)
				writes = append(writes, "policy")
			}
			send(obj)
		case "PATCH " + kv + "namespaces/lab/virtualmachines/guest":
			var patch virt.VirtualMachine
			decode(&patch)
			if patch.UID != vm.UID || patch.ResourceVersion != vm.ResourceVersion {
				t.Error("missing VM precondition")
			}
			updated := vm.DeepCopy()
			updated.Spec.Template.ObjectMeta.Labels = patch.Spec.Template.ObjectMeta.Labels
			if !dry {
				if rejectLabel {
					w.WriteHeader(409)
					return
				}
				vm = *updated
				writes = append(writes, "label")
			}
			send(updated)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	handler := s.Handler()
	call := func(in *client.SGChange, status int) client.SGState {
		t.Helper()
		method := "GET"
		if in != nil {
			method = "POST"
		}
		raw, _ := json.Marshal(in)
		req := httptest.NewRequest(method, "/api/v1/security-groups", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer caller")
		req.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("got %d want %d: %s", w.Code, status, w.Body.String())
		}
		var state client.SGState
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
				t.Fatal(err)
			}
		}
		return state
	}
	review := func(in client.SGChange) client.SGChange {
		t.Helper()
		state := call(&in, 200)
		in.Token = state.Token
		in.Expires = state.Expires
		in.Confirm = true
		return in
	}
	check := func(want string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if strings.Join(writes, ",") != want {
			t.Fatal(writes)
		}
	}
	t.Setenv("CLUSTERDESK_MULTUS_POLICIES", "legacy")
	legacy := call(nil, 200)
	if len(legacy.Blockers) == 0 {
		t.Fatal("legacy settings must block rollout")
	}
	t.Setenv("CLUSTERDESK_MULTUS_POLICIES", "")
	initial := call(nil, 200)
	if len(initial.Interfaces) != 2 || initial.Interfaces[1].Enforcement != "Unsupported network" || initial.Interfaces[1].Observation != "" {
		t.Fatal(initial.Interfaces)
	}
	g := testGroup()
	g.Members = []client.SGMember{initial.Interfaces[1].Member}
	call(&client.SGChange{Operation: "save", Groups: []client.SGGroup{g}}, 409)
	g.Members = []client.SGMember{initial.Interfaces[0].Member}
	save := review(client.SGChange{Operation: "save", Groups: []client.SGGroup{g}})
	check("")
	call(&save, 204)
	check("save")
	call(&save, 409)
	apply := client.SGChange{Operation: "rollout", Version: "7", Namespace: "lab"}
	stale := review(apply)
	mu.Lock()
	vm.ResourceVersion = "2"
	mu.Unlock()
	call(&stale, 409)
	check("save")
	first := review(apply)
	call(&first, 409)
	check("save,policy")
	mu.Lock()
	rejectLabel = false
	mu.Unlock()
	retry := review(apply)
	call(&retry, 204)
	check("save,policy,label")
	state := call(nil, 200)
	if len(state.Resources) != 2 || state.Resources[0].Action != "Current" || state.Resources[1].Action != "Current" || state.Interfaces[0].Status != "Awaiting instance" {
		t.Fatal(state)
	}
	mu.Lock()
	policies[0].Spec.PodSelector = meta.LabelSelector{}
	mu.Unlock()
	if len(call(nil, 200).Blockers) == 0 {
		t.Fatal("missing drift blocker")
	}
	call(&apply, 409)
}

func TestGroupPolicyUpdateAndRetirement(t *testing.T) {
	g := testGroup()
	targets := sgTargets{g.Id: {"lab": {"guest"}}}
	compile := func() *netv1.NetworkPolicy {
		return compilePolicies([]client.SGGroup{g}, targets, "owner", &client.SGState{})["lab/cd-sg-"+g.Id]
	}
	current := compile()
	current.UID = "original"
	current.ResourceVersion = "15"
	g.Revision++
	g.Egress = true
	want := compile()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/apis/networking.k8s.io/v1/namespaces/lab/networkpolicies/"+current.Name {
			t.Error(r.URL.Path)
		}
		switch r.Method {
		case "PATCH":
			var ops []struct {
				Op, Path string
				Value    json.RawMessage
			}
			if err := json.NewDecoder(r.Body).Decode(&ops); err != nil {
				t.Error(err)
				return
			}
			if r.URL.Query().Get("dryRun") != "All" || len(ops) != 5 || ops[0].Op != "test" || ops[0].Path != "/metadata/uid" || string(ops[0].Value) != `"original"` || ops[1].Op != "test" || ops[1].Path != "/metadata/resourceVersion" || string(ops[1].Value) != `"15"` {
				t.Error("missing update guards")
				return
			}
			var spec netv1.NetworkPolicySpec
			if json.Unmarshal(ops[2].Value, &spec) != nil || sgDigest(spec) != sgDigest(want.Spec) || ops[3].Path != "/metadata/annotations/security.clusterdesk.io~1revision" || ops[4].Path != "/metadata/annotations/security.clusterdesk.io~1spec-hash" {
				t.Error("incorrect policy replacement")
			}
			json.NewEncoder(w).Encode(want)
		case "DELETE":
			var options meta.DeleteOptions
			if err := json.NewDecoder(r.Body).Decode(&options); err != nil {
				t.Error(err)
				return
			}
			if !slices.Contains(options.DryRun, meta.DryRunAll) || options.Preconditions == nil || options.Preconditions.UID == nil || *options.Preconditions.UID != current.UID || options.Preconditions.ResourceVersion == nil || *options.Preconditions.ResourceVersion != current.ResourceVersion {
				t.Error("missing retirement guards")
			}
			json.NewEncoder(w).Encode(meta.Status{Status: "Success"})
		default:
			t.Error(r.Method)
			w.WriteHeader(500)
		}
	}))
	defer api.Close()
	network, err := kube.NewClients(api.URL, api.Client()).NetworkingV1()
	if err != nil {
		t.Fatal(err)
	}
	inv := sgInventory{network: network}
	for _, target := range []*netv1.NetworkPolicy{want, nil} {
		plan := sgPlan{scope: "other"}
		inv.policyStep(&plan, "owner", current, target)
		if len(plan.steps) != 0 {
			t.Fatal("wrong rollout namespace")
		}
		plan.scope = "lab"
		inv.policyStep(&plan, "owner", current, target)
		if len(plan.steps) != 1 {
			t.Fatal(plan.state)
		}
		if err := plan.steps[0].run(context.Background(), []string{meta.DryRunAll}); err != nil {
			t.Fatal(err)
		}
	}
	foreign := sgPlan{}
	inv.policyStep(&foreign, "another-registry", current, want)
	if len(foreign.steps) != 0 || len(foreign.state.Blockers) != 1 {
		t.Fatal("foreign ownership")
	}
}

func TestCombinedMigrationStagesEgressFirst(t *testing.T) {
	vm := sgTestGuest()
	g := testGroup()
	g.Egress = true
	m := client.SGMember{Namespace: "lab", Vm: "guest", UID: "original", Network: "pod"}
	g.Members = []client.SGMember{m}
	clients := kube.NewClients("http://localhost", http.DefaultClient)
	network, err := clients.NetworkingV1()
	if err != nil {
		t.Fatal(err)
	}
	inv := sgInventory{network: network, guests: map[string]*sgGuestInfo{"original": {vm: &vm}}, interfaces: map[client.SGMember]client.SGInterface{m: {Member: m, Provider: "primary"}}}
	cm := &core.ConfigMap{ObjectMeta: meta.ObjectMeta{UID: "registry"}}
	plan := func(scope string) sgPlan { return inv.plan(cm, sgRegistry{Groups: []client.SGGroup{g}}, scope) }
	old := compilePolicies([]client.SGGroup{g}, sgTargets{g.Id: {"lab": {"original"}}}, "registry", &client.SGState{})["lab/cd-sg-"+g.Id]
	old.UID = "old"
	old.ResourceVersion = "1"
	old.Spec.PolicyTypes = append(old.Spec.PolicyTypes, netv1.PolicyTypeEgress)
	old.Annotations[sgHash] = sgDigest(old.Spec)
	inv.policies = map[string]*netv1.NetworkPolicy{"lab/" + old.Name: old}
	p := plan("lab")
	if len(p.state.Blockers) > 0 || len(p.steps) != 3 || p.steps[0].resource.Name != old.Name+"-egress" || p.steps[0].resource.Action != "Create" || p.steps[1].resource.Action != "Update" || p.steps[1].resource.Name != old.Name {
		t.Fatal(p.state)
	}
	if len(plan("other").steps) != 0 {
		t.Fatal("migration crossed rollout scope")
	}
	old.Spec.PolicyTypes = []netv1.PolicyType{netv1.PolicyTypeEgress}
	old.Annotations[sgHash] = sgDigest(old.Spec)
	g.Ingress = false
	p = plan("lab")
	if len(p.state.Blockers) > 0 || len(p.steps) != 3 || p.steps[0].resource.Action != "Create" || p.steps[2].resource.Action != "Delete" {
		t.Fatal("legacy outbound-only migration", p.state)
	}
}

func TestGroupPortRanges(t *testing.T) {
	g := testGroup()
	g.Egress = true
	end := int(8445)
	r := client.SGRule{Direction: "Ingress", Protocol: "TCP", Port: 8443, EndPort: &end, Cidr: "192.0.2.0/24"}
	out := r
	out.Direction = "Egress"
	out.Protocol = "UDP"
	g.Rules = []client.SGRule{r, out}
	groups := []client.SGGroup{g}
	if err := validateGroups(groups); err != nil {
		t.Fatal(err)
	}
	targets := sgTargets{g.Id: {"east": {"vm"}}}
	state := client.SGState{}
	policies := compilePolicies(groups, targets, "owner", &state)
	key := "east/cd-sg-" + g.Id
	for _, ports := range [][]netv1.NetworkPolicyPort{policies[key].Spec.Ingress[0].Ports, policies[key+"-egress"].Spec.Egress[0].Ports} {
		if len(ports) != 1 || ports[0].Port.IntValue() != 8443 || ports[0].EndPort == nil || *ports[0].EndPort != 8445 {
			t.Fatal(ports)
		}
	}
	for _, bad := range []int{0, 8442, 8443, 65536} {
		end = bad
		if validateGroups(groups) == nil {
			t.Fatalf("accepted end %d", end)
		}
	}
	end = 65535
	if err := validateGroups(groups); err != nil {
		t.Fatal(err)
	}
	wide := compilePolicies(groups, targets, "owner", &state)
	if len(state.Blockers) != 0 || *wide[key].Spec.Ingress[0].Ports[0].EndPort != 65535 {
		t.Fatal("full native range rejected")
	}
	copyEnd := end
	duplicate := r
	duplicate.EndPort = &copyEnd
	groups[0].Rules = []client.SGRule{r, duplicate}
	if validateGroups(groups) == nil {
		t.Fatal("accepted duplicate ranges")
	}
	r.Protocol = "ICMP"
	groups[0].Rules = []client.SGRule{r}
	if validateGroups(groups) == nil {
		t.Fatal("accepted unsupported protocol")
	}
}

func TestGroupTemplatesAndRuleNotes(t *testing.T) {
	g := testGroup()
	yes := true
	g.Template = &yes
	r := client.SGRule{Direction: "Ingress", Protocol: "TCP", Port: 443, Peer: g.Id, Description: "Internal HTTPS"}
	g.Rules = []client.SGRule{r}
	valid := func(want bool, groups ...client.SGGroup) {
		t.Helper()
		err := validateGroups(groups)
		if (err == nil) != want {
			t.Fatalf("valid=%v: %v", want, err)
		}
	}
	valid(true, g)
	other := testGroup()
	other.Id = "fedcba9876543210"
	other.Name = "other"
	other.Rules = []client.SGRule{r}
	valid(false, g, other)
	g.Members = []client.SGMember{{Namespace: "lab", Vm: "example", UID: "one", Network: "pod"}}
	valid(false, g)
	g.Template = nil
	valid(true, g, other)
	g.Rules = append(g.Rules, r)
	g.Rules[1].Description = "Same allowance"
	valid(false, g)
	g.Rules = g.Rules[:1]
	for _, bad := range []string{"two\nlines", strings.Repeat("x", 241)} {
		g.Rules[0].Description = bad
		valid(false, g)
	}
}
func TestGroupObservationTracksLiveIdentity(t *testing.T) {
	m := client.SGMember{Namespace: "lab", Vm: "one", UID: "vm", Network: "default"}
	peer := client.SGMember{Namespace: "other", Vm: "two", UID: "peer", Network: "default"}
	g := testGroup()
	g.Members = []client.SGMember{m, peer}
	inv := sgInventory{guests: map[string]*sgGuestInfo{"vm": {instance: &virt.VirtualMachineInstance{ObjectMeta: meta.ObjectMeta{UID: "boot1"}}}, "peer": {instance: &virt.VirtualMachineInstance{ObjectMeta: meta.ObjectMeta{UID: "boot2"}}}}}
	plan := sgPlan{state: client.SGState{Version: "1", Groups: []client.SGGroup{g}, Interfaces: []client.SGInterface{{Member: m, Provider: "primary", Status: "Launcher matched", Policies: []string{"policy"}}}}, revisions: map[string]string{"policy/lab/policy": "1"}}
	check := func(label string) string {
		t.Helper()
		inv.describeEnforcement(&plan)
		n := plan.state.Interfaces[0]
		if n.Enforcement != label || (n.Observation != "") != (label == "Policy applied") {
			t.Fatal(n)
		}
		return n.Observation
	}
	a := check("Policy applied")
	if check("Policy applied") != a {
		t.Fatal("unstable observation")
	}
	inv.guests["peer"].instance.UID = "boot3"
	b := check("Policy applied")
	plan.revisions["policy/lab/policy"] = "2"
	if b == a || check("Policy applied") == b {
		t.Fatal("stale evidence survived peer restart or policy update")
	}
	plan.state.Resources = []client.SGResource{{Namespace: "lab", Kind: "NetworkPolicy", Group: g.Id, Name: "policy", Action: "Update"}}
	check("Pending rollout")
	plan.state.Resources[0].Action = "Blocked"
	check("Blocked")
	plan.state.Groups = nil
	check("Unassigned")
	plan.state.Interfaces[0].Provider = "multus"
	check("Unsupported network")
}

func TestSecurityJournal(t *testing.T) {
	g := testGroup()
	prev := sgRegistry{Groups: []client.SGGroup{g}}
	g.Description = "new description"
	g.Rules = []client.SGRule{{Direction: "Ingress", Protocol: "TCP", Port: 443, Cidr: "192.0.2.0/24"}}
	next, err := sgEdit(prev, client.SGChange{Operation: "save", Groups: []client.SGGroup{g}})
	if err != nil {
		t.Fatal(err)
	}
	next.record(prev, "save", "admin", 100)
	if len(next.History) != 1 || next.History[0].Actor != "admin" || !strings.Contains(next.History[0].Detail, "443") {
		t.Fatal(next.History)
	}
	undo, err := sgEdit(next, client.SGChange{Operation: "rollback"})
	if err != nil {
		t.Fatal(err)
	}
	undo.record(next, "rollback", "other", 101)
	if len(undo.History) != 2 || undo.History[0].Operation != "rollback" || !strings.Contains(undo.History[0].Detail, "Removed") {
		t.Fatal(undo.History)
	}
	for i := 0; i < 70; i++ {
		undo.record(next, "rollback", "other", 102+i)
		next.History = undo.History
	}
	if len(undo.History) != 50 {
		t.Fatal(len(undo.History))
	}
}
func TestAutomatedTrafficEvidence(t *testing.T) {
	row := client.SGInterface{Enforcement: "Policy applied", Observation: strings.Repeat("a", 64)}
	six, four, one, zero := 6, 4, 1, 0
	report := sgReport{Observation: row.Observation, At: 1000, Source: "paired fixture", Allowed: &six, Denied: &four, Replies: &six, Unexpected: &zero}
	if v := report.evaluate(row, 1001); v == nil || v.Outcome != "Verified" || v.Expires != 1900 {
		t.Fatal(v)
	}
	report.Unexpected = &one
	if v := report.evaluate(row, 1001); v == nil || v.Outcome != "Failed" {
		t.Fatal(v)
	}
	report.Unexpected = &zero
	report.Replies = &zero
	if v := report.evaluate(row, 1001); v == nil || v.Outcome != "Failed" {
		t.Fatal(v)
	}
	for _, now := range []int{999, 1900, 3000} {
		if report.evaluate(row, now) != nil {
			t.Fatal("stale or future")
		}
	}
	report.Denied = &zero
	if report.evaluate(row, 1001) != nil {
		t.Fatal("incomplete")
	}
	report.Denied = &four
	row.Observation = "changed"
	if report.evaluate(row, 1001) != nil {
		t.Fatal("wrong revision")
	}
	row.Observation = report.Observation
	row.Enforcement = "Pending rollout"
	if report.evaluate(row, 1001) != nil {
		t.Fatal("pending")
	}
}

func TestReadTrafficReports(t *testing.T) {
	key := strings.Repeat("b", 64)
	raw := `{"observation":"` + key + `","at":1000,"source":"fixture","allowed":2,"denied":1,"replies":2,"unexpected":0}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/namespaces/reports/configmaps/clusterdesk-traffic-reports" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(core.ConfigMap{Data: map[string]string{key: raw}})
	}))
	defer server.Close()
	api, err := kube.NewClients(server.URL, server.Client()).CoreV1()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLUSTERDESK_VERIFICATION_NAMESPACE", "reports")
	state := client.SGState{Interfaces: []client.SGInterface{{Observation: key, Enforcement: "Policy applied"}}}
	sgVerify(context.Background(), api, &state, 1005)
	if v := state.Interfaces[0].Verification; v == nil || v.Outcome != "Verified" {
		t.Fatal(state)
	}
	sgVerify(context.Background(), api, &state, 2000)
	if state.Interfaces[0].Verification != nil {
		t.Fatal("expired result")
	}
}

func TestScheduledRead(t *testing.T) {
	key := strings.Repeat("b", 64)
	data := map[string]string{"summary": `{"at":1000,"accepted":1,"failed":1}`, key: `{"observation":"` + key + `","at":995,"source":"guest","allowed":1,"denied":1,"replies":1,"unexpected":1}`}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/lab/configmaps/desk-verification" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(core.ConfigMap{ObjectMeta: meta.ObjectMeta{Labels: map[string]string{"security.clusterdesk.io/purpose": "verification"}}, Data: data})
	}))
	defer server.Close()
	api, err := kube.NewClients(server.URL, server.Client()).CoreV1()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLUSTERDESK_CHECK_NAMESPACE", "lab")
	t.Setenv("CLUSTERDESK_CHECK_OUTPUT", "desk-verification")
	t.Setenv("CLUSTERDESK_CHECK_INTERVAL", "5")
	for _, tc := range []struct {
		now            int
		paused, status string
		want           bool
	}{{1005, "false", "Needs attention", true}, {1421, "false", "Run overdue", false}, {1005, "true", "Suspended", false}} {
		t.Setenv("CLUSTERDESK_CHECK_SUSPENDED", tc.paused)
		state := client.SGState{Interfaces: []client.SGInterface{{Observation: key, Enforcement: "Policy applied"}, {Observation: strings.Repeat("c", 64), Enforcement: "Policy applied"}}}
		readSchedule(context.Background(), api, &state, tc.now)
		v := state.Interfaces[0].Verification
		if (state.Schedule.Matched == 1) != tc.want || state.Schedule.Status != tc.status || (v != nil) != tc.want || v != nil && (v.At != 995 || v.Outcome != "Failed") || state.Interfaces[1].Verification != nil {
			t.Fatal(state.Schedule, v)
		}
	}
}

func TestLegacySecondaryMembershipCanBeDetached(t *testing.T) {
	vm := sgTestGuest()
	vm.Spec.Template.ObjectMeta.Labels = map[string]string{sgOwner: "owner", "security.clusterdesk.io/secondary": string(vm.UID)}
	inv := sgInventory{guests: map[string]*sgGuestInfo{string(vm.UID): {vm: &vm}}}
	g := testGroup()
	g.Members = []client.SGMember{{Namespace: "lab", Vm: vm.Name, UID: string(vm.UID), Network: "lan", AttachmentUID: "legacy"}}
	reg := sgRegistry{Groups: []client.SGGroup{g}}
	g.Members = []client.SGMember{}
	next, err := sgEdit(reg, client.SGChange{Operation: "save", Groups: []client.SGGroup{g}})
	if err != nil {
		t.Fatal(err)
	}
	plan := inv.plan(&core.ConfigMap{ObjectMeta: meta.ObjectMeta{UID: "owner"}}, next, "")
	if len(plan.steps) != 0 || len(plan.state.Blockers) == 0 {
		t.Fatal("legacy labels must be preserved for explicit migration", plan.state)
	}
}
