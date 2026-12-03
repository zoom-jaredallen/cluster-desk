package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

func TestProxyViewer(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("X-ClusterDesk-User") != "" {
			t.Error("unexpected caller credentials or mutation")
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer backend.Close()
	reg, _ := modules.New("")
	s := Server{Mode: "proxy-viewer", ViewerUser: "operator", PublicURL: "https://desk.example", Modules: reg, Cluster: &kube.Connection{Base: backend.URL, Transport: backend.Client().Transport}}
	h := s.Handler()
	for _, tc := range []struct {
		method, path string
		user         bool
		status       int
	}{
		{"GET", "/healthz", false, 200},
		{"GET", "/api/v1/session", false, 401},
		{"GET", "/api/v1/events", false, 401},
		{"GET", "/api/v1/inventory", false, 401},
		{"GET", "/api/v1/session", true, 200},
		{"GET", "/api/v1/inventory", true, 200},
		{"POST", "/api/v1/namespaces/lab/vms/demo/start", true, 403},
	} {
		r := httptest.NewRequest(tc.method, "https://desk.example"+tc.path, nil)
		if tc.user {
			r.Header.Set("X-ClusterDesk-User", "operator")
		}
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s got %d want %d", tc.path, w.Code, tc.status)
		}
		if tc.user && tc.path == "/api/v1/session" {
			var session struct {
				Authenticated, Writable bool
				LoginURL                string
			}
			if json.Unmarshal(w.Body.Bytes(), &session) != nil || !session.Authenticated || session.Writable || session.LoginURL != "" {
				t.Fatal("incorrect viewer session")
			}
		}
	}
}
