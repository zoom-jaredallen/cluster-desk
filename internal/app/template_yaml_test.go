package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTemplateReview(t *testing.T) {
	const vm = `{"metadata":{"uid":"a","resourceVersion":"7"},"status":{"printableStatus":"Stopped"},"spec":{"runStrategy":"Halted","template":{"spec":{"architecture":"arm64","domain":{"cpu":{"cores":1},"future":"yes"},"volumes":[{"cloudInitNoCloud":{"userData":"private-seed"}}]}}}}`
	var writes, drys, mutation atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("wrong caller")
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "virtualmachineinstances") {
			w.WriteHeader(404)
			return
		}
		if r.Method == "GET" {
			if mutation.Load() == 3 {
				io.WriteString(w, strings.Replace(vm, `"uid"`, `"labels":{"app.kubernetes.io/managed-by":"Helm"},"uid"`, 1))
				return
			}
			io.WriteString(w, vm)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		if r.Method != "PATCH" || r.Header.Get("Content-Type") != "application/json-patch+json" || !strings.Contains(string(raw), "/metadata/uid") || !strings.Contains(string(raw), "/metadata/resourceVersion") || strings.Contains(string(raw), "private-seed") || r.URL.Query().Get("fieldValidation") != "Strict" {
			t.Errorf("bad patch %s %s", r.URL, raw)
		}
		if r.URL.Query().Get("dryRun") == "All" {
			drys.Add(1)
		} else {
			writes.Add(1)
		}
		response := strings.Replace(vm, `"cores":1`, `"cores":2`, 1)
		switch mutation.Load() {
		case 1:
			response = strings.Replace(response, "private-seed", "replacement", 1)
		case 2:
			response = strings.Replace(response, "arm64", "amd64", 1)
		}
		io.WriteString(w, response)
	}))
	defer up.Close()
	server := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: up.URL, Transport: up.Client().Transport}}
	h := server.Handler()
	call := func(method, uid, version, doc, review string, want int) map[string]any {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"resourceVersion": version, "document": doc, "review": review})
		req := httptest.NewRequest(method, "/api/v1/namespaces/lab/vms/guest/template-yaml", strings.NewReader(string(b)))
		req.Header.Set("Authorization", "Bearer caller")
		req.Header.Set("X-ClusterDesk-Request", "1")
		req.Header.Set("X-ClusterDesk-VM-UID", uid)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want || strings.Contains(w.Body.String(), "private-seed") {
			t.Fatalf("%s got %d %s want %d", method, w.Code, w.Body.String(), want)
		}
		var result map[string]any
		json.Unmarshal(w.Body.Bytes(), &result)
		return result
	}
	call("GET", "old", "", "", "", 409)
	data := call("GET", "a", "", "", "", 200)
	doc := strings.Replace(fmt.Sprint(data["document"]), "cores: 1", "cores: 2", 1)
	call("POST", "a", "6", doc, "", 409)
	for _, bad := range []string{"x: [", "x: 1\\nx: 2", "---\\na: b\\n---\\nc: d", "x: &a 1\\ny: *a", "[1,2]"} {
		call("POST", "a", "7", strings.ReplaceAll(bad, "\\n", "\n"), "", 400)
	}
	call("POST", "a", "7", doc+"volumes: []\n", "", 400)
	preview := call("POST", "a", "7", doc, "", 200)
	key, _ := preview["review"].(string)
	if key == "" || !strings.Contains(fmt.Sprint(preview["changes"]), "/domain/cpu/cores") || writes.Load() != 0 || drys.Load() != 1 {
		t.Fatal(preview)
	}
	mutation.Store(3)
	call("PATCH", "a", "7", doc, key, 409)
	if drys.Load() != 1 || writes.Load() != 0 {
		t.Fatal("managed template reached admission")
	}
	mutation.Store(1)
	call("PATCH", "a", "7", doc, key, 409)
	mutation.Store(2)
	call("POST", "a", "7", doc, "", 409)
	mutation.Store(0)
	call("PATCH", "a", "7", doc, "wrong", 409)
	call("PATCH", "a", "7", doc, key, 204)
	if writes.Load() != 1 {
		t.Fatal("unexpected writes")
	}
}
