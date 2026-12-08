package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

func TestRoutingAndIdentityBoundary(t *testing.T) {
	registry, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("upstream caller credential missing")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"items":[]}`))
	}))
	defer upstream.Close()
	s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}, Modules: registry}
	h := s.Handler()
	request := func(method, path, host, token, origin, csrf string) int {
		r := httptest.NewRequest(method, path, strings.NewReader("{}"))
		r.Host = host
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Origin", origin)
		r.Header.Set("X-ClusterDesk-Request", csrf)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if got := request("GET", "/api/v1/inventory", "example.test", "", "", ""); got != 401 {
		t.Fatal(got)
	}
	if got := request("POST", "/api/v1/namespaces/lab/vms", "example.test", "caller", "", "1"); got != 403 {
		t.Fatal(got)
	}
	if hits.Load() != 0 {
		t.Fatal("unexpected upstream call")
	}
	if got := request("GET", "/api/v1/modules/not-installed", "example.test", "caller", "", ""); got != 404 {
		t.Fatal(got)
	}
	s.Mode = "local"
	s.Writes = true
	h = s.Handler()
	if got := request("GET", "/api/v1/inventory", "foreign.test", "", "", ""); got != 403 {
		t.Fatal(got)
	}
	if got := request("POST", "/api/v1/namespaces/lab/vms", "localhost:8077", "", "https://foreign.test", "1"); got != 403 {
		t.Fatal(got)
	}
	if got := request("POST", "/api/v1/namespaces/lab/vms", "localhost:8077", "", "", ""); got != 403 {
		t.Fatal(got)
	}
	s.Mode = "cluster"
	h = s.Handler()
	if got := request("GET", "/api/v1/inventory", "example.test", "caller", "", ""); got != 200 {
		t.Fatal(got)
	}
}

func TestCrossSiteOIDCReturn(t *testing.T) {
	s := Server{Mode: "cluster", Files: fstest.MapFS{"index.html": {Data: []byte("shell")}}}
	h := s.Handler()
	for _, tc := range []struct {
		path string
		want int
	}{{"/", 200}, {"/api/v1/session", 403}} {
		r := httptest.NewRequest("GET", tc.path, nil)
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
	}
}

func TestKubeVirtLifecycleAcceptsEmptyResponse(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines/guest" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"metadata":{"uid":"vm"}}`))
			return
		}
		// KubeVirt v1.9.1 advertises no response representation on these PUTs.
		if r.Method != http.MethodPut || r.Header.Get("Accept") != "*/*" {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer upstream.Close()
	s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	handler := s.Handler()
	for _, operation := range []string{"start", "stop"} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/namespaces/lab/vms/guest/"+operation, nil)
		r.Header.Set("Authorization", "Bearer caller")
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusAccepted {
			t.Errorf("%s: got %d %s", operation, w.Code, w.Body.String())
		}
	}
}

func TestOnlyConsoleAllowsSameOriginEmbedding(t *testing.T) {
	registry, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	h := (&Server{Mode: "cluster", Modules: registry}).Handler()
	for path, want := range map[string]string{"/console.html?mode=serial": "frame-ancestors 'self'", "/": "frame-ancestors 'none'", "/api/v1/session": "frame-ancestors 'none'"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		policy := w.Header().Get("Content-Security-Policy")
		if !strings.Contains(policy, want) || !strings.Contains(policy, "connect-src 'self'") {
			t.Errorf("%s: %s", path, policy)
		}
	}
}
