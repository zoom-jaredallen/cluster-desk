package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestBridgeWorkflow(t *testing.T) {
	const collection = "/apis/k8s.cni.cncf.io/v1/namespaces/lab/network-attachment-definitions"
	const add = `{"name":"tenant","bridge":"br-lab","confirmNamespace":"lab","acknowledge":true}`
	const drop = `{"name":"tenant","uid":"one","resourceVersion":"7","confirmName":"tenant","acknowledge":true}`
	var saved map[string]any
	var scenario string
	var creates, deletes int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user" {
			t.Error("wrong upstream identity")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST " + collection:
			creates++
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Error(err)
				return
			}
			m := saved["metadata"].(map[string]any)
			m["managedFields"] = []any{map[string]any{"manager": r.URL.Query().Get("fieldManager")}}
			m["uid"] = "one"
			m["resourceVersion"] = "7"
			cfg := saved["spec"].(map[string]any)["config"].(string)
			var c map[string]any
			if json.Unmarshal([]byte(cfg), &c) != nil || c["bridge"] != "br-lab" || c["type"] != "bridge" || c["isGateway"] != nil {
				t.Error(cfg)
			}
			json.NewEncoder(w).Encode(saved)
		case "GET " + collection:
			if scenario == "absent" {
				w.WriteHeader(404)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"items": []any{saved, map[string]any{"metadata": map[string]any{"namespace": "lab", "name": "external", "uid": "two", "resourceVersion": "1"}, "spec": map[string]any{"config": `{"type":"other","token":"hidden-value"}`}}}})
		case "GET " + collection + "/tenant":
			if scenario == "modified" {
				saved["spec"].(map[string]any)["config"] = `{"type":"bridge","bridge":"br-lab","plugin":"unexpected"}`
			}
			json.NewEncoder(w).Encode(saved)
		case "DELETE " + collection + "/tenant":
			deletes++
			var d struct {
				Preconditions struct{ UID, ResourceVersion string }
			}
			json.NewDecoder(r.Body).Decode(&d)
			if d.Preconditions.UID != "one" || d.Preconditions.ResourceVersion != "7" {
				t.Error("unconditional delete")
			}
			io.WriteString(w, `{}`)
		default:
			if r.Method != "GET" {
				t.Errorf("unexpected mutation %s", r.URL.Path)
				w.WriteHeader(500)
				return
			}
			if r.URL.Path == "/api/v1/pods" {
				switch scenario {
				case "denied":
					w.WriteHeader(403)
					return
				case "partial":
					io.WriteString(w, `{}`)
					return
				case "pod":
					if r.URL.Query().Get("continue") == "" {
						io.WriteString(w, `{"metadata":{"continue":"next"},"items":[]}`)
						return
					}
					io.WriteString(w, `{"items":[{"metadata":{"namespace":"other","annotations":{"k8s.v1.cni.cncf.io/networks":"lab/tenant@eth1"}}}]}`)
					return
				case "unknown":
					io.WriteString(w, `{"items":[{"metadata":{"namespace":"other","annotations":{"k8s.v1.cni.cncf.io/networks":"["}}}]}`)
					return
				}
			}
			if strings.HasSuffix(r.URL.Path, "/virtualmachines") && scenario == "vm" {
				io.WriteString(w, `{"items":[{"metadata":{"namespace":"other"},"spec":{"template":{"spec":{"networks":[{"multus":{"networkName":"lab/tenant"}}]}}}}]}`)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/deployments") && scenario == "workload" {
				io.WriteString(w, `{"items":[{"metadata":{"namespace":"lab"},"spec":{"template":{"metadata":{"annotations":{"k8s.v1.cni.cncf.io/networks":"[{\"name\":\"tenant\"}]"}}}}}]}`)
				return
			}
			io.WriteString(w, `{"items":[]}`)
		}
	}))
	defer upstream.Close()
	s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	h := s.Handler()
	call := func(method, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/namespaces/lab/bridge-networks", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer user")
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d %s", scenario, method, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	scenario = "absent"
	if !strings.Contains(call("GET", "", 200), `"available":false`) {
		t.Error("missing API not reported")
	}
	scenario = ""
	call("POST", strings.Replace(add, "br-lab", "../root", 1), 400)
	call("POST", strings.Replace(add, "true", "false", 1), 400)
	call("POST", strings.Replace(add, `"name"`, `"config":{},"name"`, 1), 400)
	call("POST", add, 201)
	if result := call("GET", "", 200); !strings.Contains(result, "br-lab") || strings.Contains(result, "hidden-value") {
		t.Error(result)
	}
	call("DELETE", strings.Replace(drop, `"7"`, `"8"`, 1), 409)
	for _, reason := range []string{"vm", "pod", "unknown", "workload", "denied", "partial"} {
		scenario = reason
		call("DELETE", drop, 409)
	}
	scenario = ""
	call("DELETE", drop, 202)
	scenario = "modified"
	call("DELETE", drop, 409)
	if creates != 1 || deletes != 1 {
		t.Fatalf("writes %d/%d", creates, deletes)
	}
}

func TestBridgeReferenceForms(t *testing.T) {
	for _, tc := range []struct {
		value, local string
		blocked      bool
	}{
		{"tenant", "lab", true}, {"tenant", "other", false}, {"lab/tenant@net1,other/public", "other", true},
		{`[{"name":"tenant","namespace":"lab","interface":"net2"}]`, "other", true},
		{`{"name":"other/tenant"}`, "lab", false}, {`[{"interface":"net2"}]`, "lab", true}, {"[", "lab", true},
	} {
		if got := referencesNetwork(tc.value, tc.local, "lab", "tenant"); got != tc.blocked {
			t.Errorf("%q from %s blocked=%v", tc.value, tc.local, got)
		}
	}
	var pool bridgeConsumer
	if err := json.Unmarshal([]byte(`{"metadata":{"namespace":"other"},"spec":{"virtualMachineTemplate":{"spec":{"template":{"spec":{"networks":[{"multus":{"networkName":"lab/tenant"}}]}}}}}}`), &pool); err != nil {
		t.Fatal(err)
	}
	if !pool.blocks("other", "lab", "tenant", 2) || pool.blocks("other", "lab", "different", 2) {
		t.Fatal("pool template reference mismatch")
	}
	if bridgeConfig("a-b", "c", "br0") == bridgeConfig("a", "b-c", "br0") {
		t.Fatal("CNI names collide across namespaces")
	}
}

func TestManagedBridgeRole(t *testing.T) {
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	for _, tc := range []struct {
		role, namespace string
		want            bool
	}{{"administrator", "lab", true}, {"operator", "lab", false}, {"viewer", "lab", false}, {"administrator", "other", false}} {
		r := httptest.NewRequest("POST", "/", nil)
		r.SetPathValue("ns", tc.namespace)
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "test", role: tc.role}))
		if s.permitWrite(r, "POST /api/v1/namespaces/{ns}/bridge-networks") != tc.want {
			t.Errorf("wrong access for %+v", tc)
		}
	}
}

func TestNetworkDirectoryAndGitPreview(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/apis/k8s.cni.cncf.io/v1/network-attachment-definitions" || r.Header.Get("Authorization") != "Bearer user" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(403)
			return
		}
		io.WriteString(w, `{"items":[{"metadata":{"namespace":"lab","name":"lan","uid":"id","resourceVersion":"4","labels":{"kustomize.toolkit.fluxcd.io/name":"lab","kustomize.toolkit.fluxcd.io/namespace":"flux-system"}},"spec":{"config":"{\"plugins\":[{\"type\":\"bridge\",\"bridge\":\"br0\",\"vlan\":50,\"secret\":\"private-value\"}]}"}}]}`)
	}))
	defer api.Close()
	s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: api.URL, Transport: api.Client().Transport}}
	h := s.Handler()
	call := func(method, path, body string, status int) string {
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer user")
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	result := call("GET", "bridge-networks", "", 200)
	if !strings.Contains(result, "flux-system/lab") || !strings.Contains(result, "br0") || !strings.Contains(result, `"vlan":50`) || strings.Contains(result, "private-value") || strings.Contains(result, `"managed":true`) {
		t.Fatal(result)
	}
	const path = "namespaces/lab/bridge-networks/manifest"
	const body = `{"name":"lan","bridge":"br0","vlan":50,"hosts":["worker"],"subnet":"192.168.50.0/23","confirmNamespace":"lab","acknowledge":true}`
	result = call("POST", path, body, 200)
	if !strings.Contains(result, "bridge-hosts") || !strings.Contains(result, "disableContainerInterface") || strings.Contains(result, bridgeOwner) {
		t.Fatal(result)
	}
	call("POST", path, strings.Replace(body, "50,", "4095,", 1), 400)
	call("POST", path, strings.Replace(body, ".0/", ".1/", 1), 400)
	call("POST", path, strings.Replace(body, "worker", "bad/name", 1), 400)
}

func TestLANOnlyKeepsFirstInterfaceAndProtectsFlux(t *testing.T) {
	var vm networkVM
	spec := &vm.Spec.Template.Spec
	for _, name := range []string{"lan", "management"} {
		spec.Networks = append(spec.Networks, map[string]any{"name": name, "multus": map[string]any{"networkName": name}})
		spec.Domain.Devices.Interfaces = append(spec.Domain.Devices.Interfaces, map[string]any{"name": name, "bridge": map[string]any{}})
	}
	row, _ := vm.inventory("lab")
	if row.ReadOnlyReason != "" || row.Interfaces[0].Removable || !row.Interfaces[1].Removable {
		t.Fatal(row)
	}
	vm.Metadata.Labels = map[string]string{"kustomize.toolkit.fluxcd.io/name": "lab"}
	row, _ = vm.inventory("lab")
	if !strings.Contains(row.ReadOnlyReason, "Flux") {
		t.Fatal(row)
	}
}
