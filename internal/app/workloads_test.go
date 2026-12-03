package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

func TestWorkloadLifecycle(t *testing.T) {
	var writes []string
	owned, denied := false, false
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("caller identity lost")
		}
		if strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews") {
			fmt.Fprintf(w, `{"status":{"allowed":%t}}`, !denied)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/replicasets") {
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"ReplicaSetList","items":[]}`)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/apis/apps/v1/namespaces/lab/deployments") {
			t.Error(r.URL)
			w.WriteHeader(404)
			return
		}
		if r.Method != "GET" {
			var body json.RawMessage
			json.NewDecoder(r.Body).Decode(&body)
			writes = append(writes, r.Method+" "+string(body))
		}
		labels := "{}"
		if owned {
			labels = `{"kustomize.toolkit.fluxcd.io/name":"git"}`
		}
		fmt.Fprintf(w, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"demo","namespace":"lab","uid":"original","resourceVersion":"17","labels":%s},"spec":{"replicas":1,"template":{"spec":{"containers":[{"name":"web","image":"nginx:1.27","env":[{"name":"PRIVATE","value":"never-return"}]}]}}}}`, labels)
	}))
	defer up.Close()
	reg, _ := modules.New("")
	s := Server{Mode: "cluster", Writes: true, Modules: reg, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
	h := s.Handler()
	call := func(method, path, body string, code int) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/namespaces/lab/workloads/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer caller")
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code || strings.Contains(w.Body.String(), "never-return") {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
	}
	call("GET", "secrets", "", 404)
	call("GET", "deployments/demo", "", 200)
	call("POST", "deployments", `{"name":"demo","image":"nginx:1.27","architecture":"arm64","replicas":2}`, 201)
	if len(writes) != 1 || !strings.Contains(writes[0], `"kubernetes.io/arch":"arm64"`) || !strings.Contains(writes[0], `"automountServiceAccountToken":false`) {
		t.Fatal(writes)
	}
	path := "deployments/demo/actions"
	scale := `{"uid":"original","resourceVersion":"17","confirmName":"demo","action":"scale","replicas":0}`
	call("POST", path, strings.Replace(scale, "17", "16", 1), 409)
	call("POST", path, strings.Replace(scale, "original", "replacement", 1), 409)
	call("POST", path, strings.Replace(scale, "demo", "wrong", 1), 400)
	owned = true
	call("POST", path, scale, 409)
	owned = false
	denied = true
	call("POST", path, scale, 403)
	denied = false
	call("POST", path, scale, 202)
	call("POST", path, `{"uid":"original","resourceVersion":"17","confirmName":"demo","action":"delete"}`, 202)
	if len(writes) != 3 || !strings.HasPrefix(writes[1], "PATCH") || !strings.Contains(writes[1], "/metadata/resourceVersion") || !strings.Contains(writes[1], "/spec/replicas") || !strings.Contains(writes[2], "preconditions") {
		t.Fatal(writes)
	}
}

func TestManagedWorkloadScope(t *testing.T) {
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	for _, role := range []string{"viewer", "operator", "administrator"} {
		for _, ns := range []string{"lab", "other"} {
			for _, pattern := range []string{"POST /api/v1/namespaces/{ns}/workloads/{kind}", "POST /api/v1/namespaces/{ns}/workloads/{kind}/{name}/actions", "POST /api/v1/namespaces/{ns}/pods/{name}/terminal/tickets", "GET /api/v1/namespaces/{ns}/pods/{name}/terminal/stream"} {
				r := httptest.NewRequest(strings.Fields(pattern)[0], "/", nil)
				r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "user", role: role}))
				r.SetPathValue("ns", ns)
				if s.permitWrite(r, pattern) != (role == "administrator" && ns == "lab") {
					t.Errorf("unexpected access %s %s %s", role, ns, pattern)
				}
			}
		}
	}
}
