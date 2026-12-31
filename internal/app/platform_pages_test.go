package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

func TestManagedDirectoryBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name       string
		last, code int
		repeat     bool
	}{
		{"exact bound", 1, 200, false},
		{"overflow at final page", 2, 413, false},
		{"repeated continuation", 0, 502, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads, reviews atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews") {
					reviews.Add(1)
					fmt.Fprint(w, `{"status":{"allowed":true}}`)
					return
				}
				if r.Method != "GET" || r.URL.Path != "/api/v1/namespaces/lab/configmaps" || r.URL.Query().Get("limit") != "50" {
					t.Error("unexpected request")
					w.WriteHeader(400)
					return
				}
				page := reads.Add(1)
				if page > 41 || (tc.repeat && page > 2) {
					w.WriteHeader(400)
					return
				}
				n, next := 50, fmt.Sprint(page)
				if page == 1 {
					n = 49
				}
				if page == 41 {
					n, next = tc.last, ""
				}
				if tc.repeat {
					n, next = 0, "stalled"
				}
				fmt.Fprintf(w, `{"apiVersion":"v1","kind":"ConfigMapList","metadata":{"continue":%q},"items":[`, next)
				for i := range n {
					if i > 0 {
						fmt.Fprint(w, ",")
					}
					fmt.Fprintf(w, `{"metadata":{"name":"config-%d-%d"}}`, page, i)
				}
				fmt.Fprint(w, "]}")
			}))
			defer up.Close()
			reg, _ := modules.New("")
			s := Server{Mode: "cluster", Writes: true, Modules: reg, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
			r := httptest.NewRequest("GET", "/api/v1/namespaces/lab/management/configmaps", nil)
			r.Header.Set("Authorization", "Bearer caller")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != tc.code || reviews.Load() != 3 || (tc.repeat && reads.Load() != 2) || (tc.code != 200 && strings.Contains(w.Body.String(), "config-1-0")) {
				t.Fatalf("status=%d reviews=%d reads=%d", w.Code, reviews.Load(), reads.Load())
			}
		})
	}
}
