package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func TestWebPolicyStatus(t *testing.T) {
	pod := &core.Pod{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Labels: map[string]string{"role": "web"}}, Spec: core.PodSpec{Containers: []core.Container{{Ports: []core.ContainerPort{{Name: "http", ContainerPort: 4466}}}}}}
	replica := pod.DeepCopy()
	replica.Labels["role"] = "other"
	deny := netv1.NetworkPolicy{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "isolate"}}
	egress := deny
	egress.Spec.PolicyTypes = []netv1.PolicyType{netv1.PolicyTypeEgress}
	selected := deny
	selected.Spec.PodSelector.MatchExpressions = []meta.LabelSelectorRequirement{{Key: "role", Operator: meta.LabelSelectorOpIn, Values: []string{"web"}}}
	invalid := deny
	invalid.Spec.PodSelector.MatchExpressions = []meta.LabelSelectorRequirement{{Key: "x", Operator: "bad"}}
	foreign := deny
	foreign.Namespace = "elsewhere"
	allow := func(port netv1.NetworkPolicyPort, limited bool) netv1.NetworkPolicy {
		p := deny
		p.Name = "permit"
		rule := netv1.NetworkPolicyIngressRule{Ports: []netv1.NetworkPolicyPort{port}}
		if limited {
			rule.From = []netv1.NetworkPolicyPeer{{PodSelector: &meta.LabelSelector{}}}
		}
		p.Spec.Ingress = []netv1.NetworkPolicyIngressRule{rule}
		return p
	}
	named, listener, start := intstr.FromString("http"), intstr.FromInt(80), intstr.FromInt(4400)
	end, udp := int32(4466), core.ProtocolUDP
	all := allow(netv1.NetworkPolicyPort{}, false)
	all.Spec.Ingress[0].Ports = nil
	limited := allow(netv1.NetworkPolicyPort{Port: &named}, true)
	for _, tc := range []struct {
		name, want string
		policies   []netv1.NetworkPolicy
	}{
		{"empty", "unrestricted", nil},
		{"egress only", "unrestricted", []netv1.NetworkPolicy{egress}},
		{"default deny", "noMatchingRule", []netv1.NetworkPolicy{deny}},
		{"named port and pod peer", "restrictedSources", []netv1.NetworkPolicy{limited}},
		{"service port is not target", "noMatchingRule", []netv1.NetworkPolicy{allow(netv1.NetworkPolicyPort{Port: &listener}, false)}},
		{"other protocol", "noMatchingRule", []netv1.NetworkPolicy{allow(netv1.NetworkPolicyPort{Protocol: &udp}, false)}},
		{"range inclusive", "unrestricted", []netv1.NetworkPolicy{deny, allow(netv1.NetworkPolicyPort{Port: &start, EndPort: &end}, false)}},
		{"additive allow all", "unrestricted", []netv1.NetworkPolicy{limited, all, deny}},
		{"one isolated replica", "noMatchingRule", []netv1.NetworkPolicy{selected}},
		{"invalid selector", "unknown", []netv1.NetworkPolicy{invalid}},
		{"wrong namespace", "unknown", []netv1.NetworkPolicy{foreign}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, example := webPolicyStatus("lab", []*core.Pod{replica, pod}, 4466, tc.policies)
			if got != tc.want || (example != "") != (got == "restrictedSources" || got == "noMatchingRule") {
				t.Fatalf("got %q %q", got, example)
			}
		})
	}
	if got, _ := webPolicyStatus("lab", []*core.Pod{replica}, 4466, []netv1.NetworkPolicy{selected}); got != "unrestricted" {
		t.Fatal(got)
	}
}

func TestCheckWebPolicy(t *testing.T) {
	for _, test := range []struct {
		mode, want string
		calls      int32
	}{
		{"paged", "unrestricted", 2}, {"denied", "unknown", 1}, {"incomplete", "unknown", 4}, {"canceled", "unknown", 0},
	} {
		t.Run(test.mode, func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != "GET" || r.URL.Path != "/apis/networking.k8s.io/v1/namespaces/lab/networkpolicies" || r.URL.Query().Get("limit") != "100" {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
				}
				if test.mode == "denied" {
					http.Error(w, "sensitive", 403)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				list := netv1.NetworkPolicyList{}
				p := netv1.NetworkPolicy{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "deny"}}
				if test.mode == "incomplete" || r.URL.Query().Get("continue") == "" {
					list.Continue = "more"
				} else {
					p.Name = "permit"
					p.Spec.Ingress = []netv1.NetworkPolicyIngressRule{{}}
				}
				list.Items = []netv1.NetworkPolicy{p}
				json.NewEncoder(w).Encode(list)
			}))
			defer srv.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if test.mode == "canceled" {
				cancel()
			}
			target := 4466
			web := &client.ApplicationWebBackend{TargetPort: &target, NetworkPolicy: "restrictedSources", PolicyExample: "old"}
			checkWebPolicy(ctx, kube.NewClients(srv.URL, srv.Client()), "lab", []*core.Pod{{ObjectMeta: meta.ObjectMeta{Namespace: "lab"}}}, web, client.ApplicationOperation{})
			if web.NetworkPolicy != test.want || web.PolicyExample != "" || requests.Load() != test.calls {
				t.Fatalf("unexpected assessment %+v, requests %d", web, requests.Load())
			}
		})
	}
}

func TestAccessSource(t *testing.T) {
	for _, invalid := range []string{"", "0.0.0.0/0", "::/0", "::ffff:192.0.2.1", "127.0.0.1", "10.1.1.1/8", "fe80::1%eth0", "224.0.0.1", "kube-system", "169.254.169.254"} {
		if _, _, err := accessPeer(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
	for input, want := range map[string]string{"192.0.2.25": "192.0.2.25/32", "2001:db8::1": "2001:db8::1/128"} {
		peer, source, err := accessPeer(input)
		if err != nil || source != want || peer.IPBlock == nil || peer.IPBlock.CIDR != want {
			t.Error(input, peer, err)
		}
	}
}

func TestAccessSourceController(t *testing.T) {
	peer, source, err := accessPeer("traefik")
	if err != nil || peer.IPBlock != nil || peer.NamespaceSelector == nil || peer.PodSelector == nil ||
		peer.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != "kube-system" ||
		peer.PodSelector.MatchLabels["app.kubernetes.io/name"] != "traefik" ||
		peer.PodSelector.MatchLabels["app.kubernetes.io/instance"] != "traefik-kube-system" {
		t.Fatal("controller must match namespace and pod labels in one peer")
	}
	target := 4466
	web := client.ApplicationWebBackend{Kind: "Deployment", Name: "web", UID: "workload", TargetPort: &target}
	op := client.ApplicationOperation{Id: "test", Name: "web", Namespace: "lab"}
	p := accessPolicy(op, &web, map[string]string{"app": "web"}, source, peer)
	p.UID, p.ResourceVersion = "policy", "2"
	if len(p.Spec.Ingress) != 1 || len(p.Spec.Ingress[0].From) != 1 || len(p.Spec.Egress) != 0 || ownedSource(&p, op, &web) != source {
		t.Fatal("invalid controller allowance")
	}
	p.ManagedFields = []meta.ManagedFieldsEntry{{Manager: "kustomize-controller"}}
	if ownedSource(&p, op, &web) != "" {
		t.Fatal("externally managed allowance advertised for removal")
	}
}
