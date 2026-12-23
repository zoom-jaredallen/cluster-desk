package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const poolAPI = "/apis/pool.kubevirt.io/v1beta1/namespaces/lab/virtualmachinepools"
const poolCreate = `{"name":"workers","image":"quay.io/example/guest:1.0","architecture":"arm64","cpu":2,"memoryMiB":512,"replicas":0}`
const poolIdentity = `"uid":"pool","resourceVersion":"5","confirmName":"workers"`

func advancedCall(t *testing.T, upstream http.HandlerFunc, method, path, body string, want int) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("lost caller")
		}
		w.Header().Set("Content-Type", "application/json")
		upstream(w, r)
	}))
	defer server.Close()
	s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: server.URL, Transport: http.DefaultTransport}}
	r := httptest.NewRequest(method, "/api/v1/namespaces/lab/"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer caller")
	r.Header.Set("X-ClusterDesk-VM-UID", "vm")
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s got %d %s want %d", method, path, w.Code, w.Body.String(), want)
	}
	return w.Body.String()
}

func TestPoolWorkflow(t *testing.T) {
	var pool map[string]any
	duplicate := false
	external := false
	writes := 0
	services := "[]"
	members, claims, volumes := "[]", "[]", "[]"
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST " + poolAPI:
			if err := json.NewDecoder(r.Body).Decode(&pool); err != nil {
				t.Error(err)
				return
			}
			m := pool["metadata"].(map[string]any)
			m["uid"] = "pool"
			m["resourceVersion"] = "5"
			raw, _ := json.Marshal(pool)
			for _, want := range []string{`"replicas":0`, `"architecture":"arm64"`, `"kubernetes.io/arch":"arm64"`, `"containerDisk"`, `"quay.io/example/guest:1.0"`, `"runStrategy":"Always"`, `"512Mi"`} {
				if !strings.Contains(string(raw), want) {
					t.Error("missing", want, string(raw))
				}
			}
			json.NewEncoder(w).Encode(pool)
		case "GET " + poolAPI:
			items := []any{pool}
			if duplicate {
				labels := pool["metadata"].(map[string]any)["labels"]
				if external {
					labels = nil
				}
				items = append(items, map[string]any{"metadata": map[string]any{"name": "other", "uid": "other", "resourceVersion": "10", "labels": labels}, "spec": pool["spec"]})
			}
			json.NewEncoder(w).Encode(map[string]any{"items": items})
		case "GET " + poolAPI + "/workers":
			json.NewEncoder(w).Encode(pool)
		case "GET " + rtCore + "services":
			io.WriteString(w, `{"items":`+services+`}`)
		case "GET " + rtCore + "persistentvolumeclaims":
			io.WriteString(w, `{"items":`+claims+`}`)
		case "GET " + rtDV:
			io.WriteString(w, `{"items":`+volumes+`}`)
		case "GET " + rtVirt + "virtualmachineinstances":
			io.WriteString(w, `{"items":[]}`)
		case "GET " + rtVirt + "virtualmachines":
			io.WriteString(w, `{"items":`+members+`}`)
		case "PATCH " + poolAPI + "/workers", "DELETE " + poolAPI + "/workers":
			writes++
			raw, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(raw), `"uid":"pool"`) || !strings.Contains(string(raw), `"resourceVersion":"5"`) {
				t.Error("missing preconditions", string(raw))
			}
			if r.Method == "DELETE" && !strings.Contains(string(raw), "Orphan") {
				t.Error("must orphan")
			}
			json.NewEncoder(w).Encode(pool)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(500)
		}
	}
	advancedCall(t, handler, "POST", "pools", poolCreate, 201)
	got := advancedCall(t, handler, "GET", "pools", "", 200)
	if !strings.Contains(got, `"name":"workers"`) || !strings.Contains(got, `"manageable":true`) {
		t.Fatal(got)
	}
	patch := `{` + poolIdentity + `,"replicas":2}`
	advancedCall(t, handler, "PATCH", "pools/workers", patch, 202)
	advancedCall(t, handler, "PATCH", "pools/workers", `{`+poolIdentity+`,"paused":true}`, 202)
	advancedCall(t, handler, "PATCH", "pools/workers", strings.Replace(patch, "pool", "old", 1), 409)
	advancedCall(t, handler, "PATCH", "pools/workers", strings.Replace(patch, `"5"`, `"4"`, 1), 409)
	advancedCall(t, handler, "PATCH", "pools/workers", strings.Replace(patch, "workers", "other", 1), 400)
	advancedCall(t, handler, "PATCH", "pools/workers", strings.Replace(patch, ":2}", ":17}", 1), 400)
	services = `[{"metadata":{"name":"published","namespace":"lab","ownerReferences":[{"kind":"VirtualMachinePool","uid":"pool","name":"workers"}]}}]`
	advancedCall(t, handler, "DELETE", "pools/workers", `{`+poolIdentity+`}`, 409)
	services = "[]"
	advancedCall(t, handler, "DELETE", "pools/workers", `{`+poolIdentity+`}`, 202)
	members = `[{"metadata":{"name":"workers-0","ownerReferences":[{"apiVersion":"pool.kubevirt.io/v1beta1","kind":"VirtualMachinePool","name":"workers","uid":"pool","controller":true}]},"spec":{"template":{"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"data"}}]}}}}]`
	advancedCall(t, handler, "PATCH", "pools/workers", patch, 409)
	advancedCall(t, handler, "DELETE", "pools/workers", `{`+poolIdentity+`}`, 409)
	template := pool["spec"].(map[string]any)["virtualMachineTemplate"].(map[string]any)
	member := map[string]any{"metadata": map[string]any{"name": "workers-0", "uid": "guest-id", "labels": template["metadata"].(map[string]any)["labels"], "ownerReferences": []any{map[string]any{"apiVersion": "pool.kubevirt.io/v1beta1", "kind": "VirtualMachinePool", "name": "workers", "uid": "pool", "controller": true}}}, "spec": template["spec"]}
	raw, _ := json.Marshal([]any{member})
	members = string(raw)
	zero := `{` + poolIdentity + `,"replicas":0}`
	owned := `[{"metadata":{"ownerReferences":[{"uid":"guest-id"}]}}]`
	claims = owned
	advancedCall(t, handler, "PATCH", "pools/workers", zero, 409)
	claims, volumes = "[]", owned
	advancedCall(t, handler, "PATCH", "pools/workers", zero, 409)
	volumes = "[]"
	advancedCall(t, handler, "PATCH", "pools/workers", zero, 202)
	advancedCall(t, handler, "DELETE", "pools/workers", `{`+poolIdentity+`}`, 409)
	members = "[]"
	duplicate = true
	got = advancedCall(t, handler, "GET", "pools", "", 200)
	if strings.Contains(got, `"manageable":true`) {
		t.Fatal("duplicate selector offered for management")
	}
	advancedCall(t, handler, "PATCH", "pools/workers", patch, 409)
	advancedCall(t, handler, "DELETE", "pools/workers", `{`+poolIdentity+`}`, 409)
	external = true
	advancedCall(t, handler, "PATCH", "pools/workers", patch, 409)
	duplicate = false
	delete(pool["metadata"].(map[string]any), "labels")
	advancedCall(t, handler, "PATCH", "pools/workers", patch, 409)
	if writes != 4 {
		t.Fatalf("unexpected write count %d", writes)
	}
}

func TestPoolRejectInputsAndMissingAPI(t *testing.T) {
	for _, bad := range []string{strings.Replace(poolCreate, "arm64", "mips", 1), strings.Replace(poolCreate, "quay.io", "https://user:pw@host", 1), strings.Replace(poolCreate, "guest:1.0", "guest", 1), strings.Replace(poolCreate, `"replicas":0`, `"replicas":-1`, 1), strings.Replace(poolCreate, `,"replicas":0`, "", 1)} {
		advancedCall(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected upstream call") }, "POST", "pools", bad, 400)
	}
	got := advancedCall(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }, "GET", "pools", "", 200)
	if !strings.Contains(got, `"available":false`) {
		t.Fatal(got)
	}
}

func TestPoolReviewedPlacement(t *testing.T) {
	const placement = `,"placement":{"node":"arm","expectedNodeUID":"host","architecture":"arm64","tolerations":[{"key":"dedicated","value":"lab","effect":"NoSchedule","operator":"Equal"}]}}`
	create := strings.TrimSuffix(poolCreate, "}") + placement
	writes := 0
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/nodes/arm":
			io.WriteString(w, `{"metadata":{"name":"arm","uid":"host","labels":{"kubernetes.io/arch":"arm64","kubevirt.io/schedulable":"true"}},"spec":{"taints":[{"key":"dedicated","value":"lab","effect":"NoSchedule"}]},"status":{"nodeInfo":{"architecture":"arm64","operatingSystem":"linux"},"conditions":[{"type":"Ready","status":"True"}]}}`)
		case "POST " + poolAPI:
			writes++
			b, _ := io.ReadAll(r.Body)
			for _, want := range []string{`"metadata.name"`, `"values":["arm"]`, `"key":"dedicated"`, `"effect":"NoSchedule"`} {
				if !strings.Contains(string(b), want) {
					t.Error("missing", want)
				}
			}
			w.Write(b)
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}
	advancedCall(t, handler, "POST", "pools", create, 201)
	advancedCall(t, handler, "POST", "pools", strings.Replace(create, "host", "old", 1), 409)
	advancedCall(t, handler, "POST", "pools", strings.Replace(create, "arm64", "amd64", 1), 409)
	advancedCall(t, handler, "POST", "pools", strings.Replace(create, "dedicated", "other", 1), 409)
	if writes != 1 {
		t.Error(writes)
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
func TestPoolReadiness(t *testing.T) {
	p := client.PoolProbe{Kind: "HTTP", Port: 8080, Path: "/health", Delay: 20, Period: 5, Timeout: 2, Failures: 2}
	got, e := poolReadiness(&p)
	if e != nil || got.HTTPGet == nil || got.HTTPGet.Path != "/health" || got.FailureThreshold != 2 {
		t.Fatal(got, e)
	}
	p.Path = "//external"
	if _, e = poolReadiness(&p); e == nil {
		t.Fatal("accepted authority")
	}
	p.Kind = "TCP"
	p.Path = ""
	got, e = poolReadiness(&p)
	if e != nil || got.TCPSocket == nil || got.HTTPGet != nil {
		t.Fatal(got, e)
	}
	p.Timeout = 9
	if _, e = poolReadiness(&p); e == nil {
		t.Fatal("timeout exceeds interval")
	}
}
