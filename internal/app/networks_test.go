package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestVMNetworks(t *testing.T) {
	const guest = `{"metadata":{"uid":"vm","resourceVersion":"42"},"status":{"printableStatus":"Stopped"},"spec":{"runStrategy":"Manual","template":{"spec":{"networks":[{"name":"lan","multus":{"networkName":"lab/old"}},{"name":"main","pod":{}}],"domain":{"devices":{"interfaces":[{"name":"main","masquerade":{},"macAddress":"aa:bb:cc:dd:ee:ff"},{"name":"lan","bridge":{},"model":"virtio"}]}}}}}}`
	const add = `{"resourceVersion":"42","action":"add","name":"data","attachment":"blue","attachmentUID":"nad","attachmentVersion":"8"}`
	const remove = `{"resourceVersion":"42","action":"remove","name":"lan"}`
	const nad = `{"metadata":{"name":"blue","namespace":"lab","uid":"nad","resourceVersion":"8"},"spec":{"config":"private-config"}}`
	const vmBase = "/apis/kubevirt.io/v1/namespaces/lab/"
	const nets = "/apis/k8s.cni.cncf.io/v1/namespaces/lab/network-attachment-definitions"
	for _, tc := range []struct {
		name, body, old, new string
		want                 int
	}{
		{"read", "", "", "", 200},
		{"no discovery", "", "", "", 200},
		{"running inventory", "", "Stopped", "Running", 200},
		{"add", add, "", "", 204},
		{"custom adapter", strings.Replace(add, `"action"`, `"model":"virtio","macAddress":"02:aa:00:01:02:03","action"`, 1), "", "", 204},
		{"duplicate address", strings.Replace(add, `"action"`, `"macAddress":"AA:BB:CC:DD:EE:FF","action"`, 1), "", "", 409},
		{"multicast", strings.Replace(add, `"action"`, `"macAddress":"01:aa:00:01:02:03","action"`, 1), "", "", 400},
		{"unknown adapter", strings.Replace(add, `"action"`, `"model":"unknown","action"`, 1), "", "", 400},
		{"remove", remove, "", "", 204},
		{"remove existing name", strings.Replace(remove, "lan", "DATA_1", 1), "lan", "DATA_1", 204},
		{"denied patch", add, "", "", 403},
		{"denied definition", add, "", "", 403},
		{"stale definition", strings.Replace(add, "nad", "old", 1), "", "", 409},
		{"changed definition", strings.Replace(add, `"8"`, `"7"`, 1), "", "", 409},
		{"foreign definition", strings.Replace(add, "blue", "other/blue", 1), "", "", 400},
		{"stale VM", remove, "42", "43", 409},
		{"replaced VM", remove, `"vm"`, `"other"`, 409},
		{"missing UID", remove, "", "", 400},
		{"read only", add, "", "", 403},
		{"running", remove, "Stopped", "Running", 409},
		{"pending", add, `"printableStatus"`, `"stateChangeRequests":[{}],"printableStatus"`, 409},
		{"instance present", add, "", "", 409},
		{"instance denied", remove, "", "", 403},
		{"duplicate", strings.Replace(add, "data", "main", 1), "", "", 409},
		{"primary", strings.Replace(remove, "lan", "main", 1), "", "", 422},
		{"default Multus", remove, `"networkName"`, `"default":true,"networkName"`, 422},
		{"boot priority", remove, `"bridge":{}`, `"bridge":{},"bootOrder":1`, 422},
		{"custom binding", remove, `"bridge":{}`, `"binding":{"name":"custom"}`, 422},
		{"foreign network", remove, "lab/old", "other/old", 422},
		{"managed", add, `"runStrategy"`, `"preference":{},"runStrategy"`, 422},
		{"controller owner", remove, `"uid"`, `"ownerReferences":[{"controller":true}],"uid"`, 422},
		{"pool", remove, `"uid"`, `"ownerReferences":[{"kind":"VirtualMachinePool","controller":true}],"uid"`, 422},
		{"Flux", remove, `"uid"`, `"labels":{"kustomize.toolkit.fluxcd.io/name":"demo"},"uid"`, 422},
		{"Helm", remove, `"uid"`, `"annotations":{"meta.helm.sh/release-name":"demo"},"uid"`, 422},
		{"controller", remove, `"uid"`, `"ownerReferences":[{"controller":true}],"uid"`, 422},
		{"mismatch", add, "lan", "missing", 422},
		{"invalid name", strings.Replace(add, "data", "x/y", 1), "", "", 400},
		{"arbitrary field", strings.Replace(remove, `"lan"`, `"lan","patch":[]`, 1), "", "", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var patch any
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer caller" {
					t.Error("missing caller")
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET " + vmBase + "virtualmachines/guest":
					io.WriteString(w, func() string {
						if tc.name == "remove existing name" {
							return strings.ReplaceAll(guest, "lan", "DATA_1")
						}
						return strings.Replace(guest, tc.old, tc.new, 1)
					}())
				case "GET " + vmBase + "virtualmachineinstances/guest":
					if tc.name == "instance present" {
						io.WriteString(w, "{}")
						return
					}
					if tc.name == "instance denied" {
						w.WriteHeader(403)
						return
					}
					w.WriteHeader(404)
				case "GET " + nets:
					if tc.name == "no discovery" {
						w.WriteHeader(403)
						return
					}
					io.WriteString(w, `{"items":[`+nad+`]}`)
				case "GET " + nets + "/blue":
					if tc.name == "denied definition" {
						w.WriteHeader(403)
						return
					}
					io.WriteString(w, nad)
				case "PATCH " + vmBase + "virtualmachines/guest":
					if r.Header.Get("Content-Type") != "application/json-patch+json" {
						t.Error("wrong media type")
					}
					if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
						t.Error(err)
					}
					if tc.name == "denied patch" {
						w.WriteHeader(403)
					}
					w.Write([]byte(`{"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1"}`))
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL)
				}
			}))
			s := Server{Mode: "cluster", Writes: tc.name != "read only", Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
			method := "PATCH"
			if tc.body == "" {
				method = "GET"
			}
			r := httptest.NewRequest(method, "/api/v1/namespaces/lab/vms/guest/networks", strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer caller")
			r.Header.Set("X-ClusterDesk-Request", "1")
			if tc.name != "missing UID" {
				r.Header.Set("X-ClusterDesk-VM-UID", "vm")
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			upstream.Close()
			if w.Code != tc.want {
				t.Fatalf("got %d %s, want %d", w.Code, w.Body, tc.want)
			}
			if method == "GET" {
				var got struct {
					Interfaces []struct {
						Name, Binding, MacAddress string
						Primary, Removable        bool
					}
					Attachments                      []struct{ UID string }
					DiscoveryWarning, ReadOnlyReason string
				}
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if len(got.Interfaces) != 2 || !got.Interfaces[0].Primary || got.Interfaces[0].Removable || got.Interfaces[0].MacAddress == "" || got.Interfaces[1].Binding != "bridge" || !got.Interfaces[1].Removable || strings.Contains(w.Body.String(), "private-config") {
					t.Fatal(w.Body)
				}
				if tc.name == "no discovery" {
					if got.DiscoveryWarning == "" || len(got.Attachments) != 0 {
						t.Fatal(w.Body)
					}
				} else if len(got.Attachments) != 1 || got.Attachments[0].UID != "nad" {
					t.Fatal(w.Body)
				}
				if (tc.name == "running inventory") != (got.ReadOnlyReason != "") {
					t.Fatal(w.Body)
				}
			}
			if tc.want != 204 && tc.name != "denied patch" {
				if patch != nil {
					t.Fatalf("unexpected patch %v", patch)
				}
				return
			}
			ops := `[{"op":"test","path":"/metadata/uid","value":"vm"},{"op":"test","path":"/metadata/resourceVersion","value":"42"},`
			if strings.HasPrefix(tc.name, "remove") {
				ops += `{"op":"remove","path":"/spec/template/spec/networks/0"},{"op":"remove","path":"/spec/template/spec/domain/devices/interfaces/1"}]`
			} else {
				ops += `{"op":"add","path":"/spec/template/spec/networks/-","value":{"name":"data","multus":{"networkName":"blue"}}},{"op":"add","path":"/spec/template/spec/domain/devices/interfaces/-","value":{"name":"data","bridge":{}}}]`
			}
			if tc.name == "custom adapter" {
				ops = strings.Replace(ops, `"bridge":{}`, `"bridge":{},"model":"virtio","macAddress":"02:aa:00:01:02:03"`, 1)
			}
			var want any
			if err := json.Unmarshal([]byte(ops), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(patch, want) {
				t.Fatalf("patch %v", patch)
			}
		})
	}
}

func TestNetworkDefaults(t *testing.T) {
	var vm networkVM
	got, _ := vm.inventory("lab")
	if got.ReadOnlyReason == "" || len(got.Interfaces) != 1 || !got.Interfaces[0].Primary || got.Interfaces[0].Removable {
		t.Fatalf("implicit pod network: %+v", got)
	}
	disabled := false
	vm.Spec.Template.Spec.Domain.Devices.AutoattachPodInterface = &disabled
	got, _ = vm.inventory("lab")
	if got.ReadOnlyReason == "" || len(got.Interfaces) != 0 {
		t.Fatalf("disabled pod network: %+v", got)
	}
	spec := &vm.Spec.Template.Spec
	spec.Networks = []map[string]any{{"name": "uplink", "multus": map[string]any{"networkName": "red", "default": true}}}
	spec.Domain.Devices.Interfaces = []map[string]any{{"name": "uplink", "bridge": map[string]any{}}}
	got, _ = vm.inventory("lab")
	if got.ReadOnlyReason != "" || len(got.Interfaces) != 1 || !got.Interfaces[0].Primary || got.Interfaces[0].Removable || got.Interfaces[0].Network != "lab/red" {
		t.Fatalf("explicit Multus default: %+v", got)
	}
}

func TestNetworkPluginSummary(t *testing.T) {
	for _, tc := range []struct{ config, plugin, ipam string }{
		{`{"type":"bridge","ipam":{"type":"host-local","password":"private"}}`, "bridge", "host-local"},
		{`{"plugins":[{"type":"macvlan","ipam":{"type":"whereabouts"}},{"type":"tuning"}]}`, "macvlan", "whereabouts"},
		{"bad config", "", ""},
		{`{"type":"embedded private config","ipam":{"type":"bad/value"}}`, "", ""},
	} {
		p, i := pluginSummary(tc.config)
		if p != tc.plugin || i != tc.ipam {
			t.Errorf("got %q %q", p, i)
		}
	}
}
