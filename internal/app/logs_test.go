package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestBoundedCallerPodLogs(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/lab/pods/worker/log" || r.URL.Query().Get("container") != "main" || r.URL.Query().Get("follow") != "true" {
			t.Error(r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer allowed" {
			http.Error(w, "sensitive upstream detail", 403)
			return
		}
		w.Write([]byte(strings.Repeat("x", logLimit+64)))
	}))
	defer upstream.Close()
	h := (&Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}).Handler()
	for _, tc := range []struct {
		token, container string
		status           int
	}{{"allowed", "main", 200}, {"denied", "main", 403}, {"allowed", "../bad", 400}, {"", "main", 401}} {
		r := httptest.NewRequest("GET", "/api/v1/namespaces/lab/pods/worker/logs?container="+tc.container, nil)
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "sensitive upstream detail") || w.Code == 200 && w.Body.Len() != logLimit {
			t.Fatalf("log status %d size %d", w.Code, w.Body.Len())
		}
	}
}
