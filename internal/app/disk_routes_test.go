package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
)

func TestTransferAdmissionAcrossDiskRoutes(t *testing.T) {
	for _, method := range []string{"POST", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("unexpected method %s", r.Method)
				}
				close(entered)
				<-release
				w.WriteHeader(http.StatusNotFound)
			}))
			defer upstream.Close()
			defer unblock()
			server := &Server{Cluster: &kube.Connection{Base: upstream.URL}, Proxy: &storage.Proxy{}}
			actions := make(map[string]apiAction)
			server.registerDiskTransfers(func(pattern string, write bool, action apiAction) {
				if write {
					actions[pattern] = action
				}
			}, func(string, bool, apiAction) {})
			const path = "/api/v1/namespaces/{ns}/uploads/{name}"
			run := func(method, suffix string, uid bool) int {
				req := httptest.NewRequest(method, "/api/v1/namespaces/lab/uploads/disk"+suffix, nil)
				req.SetPathValue("ns", "lab")
				req.SetPathValue("name", "disk")
				if uid {
					req.Header.Set("X-ClusterDesk-Disk-UID", "disk-id")
				}
				err := actions[method+" "+path+suffix](httptest.NewRecorder(), req, upstream.Client())
				var failure *kube.Error
				if errors.As(err, &failure) {
					return failure.Code
				}
				return 0
			}
			suffix := ""
			if method == "POST" {
				suffix = "/content"
			}
			done := make(chan int, 1)
			go func() { done <- run(method, suffix, true) }()
			select {
			case <-entered:
			case code := <-done:
				t.Fatalf("first request stopped early with %d", code)
			}
			if run("DELETE", "", false) != 409 || run("POST", "/content", false) != 429 {
				t.Fatal("conflicting transfer was admitted")
			}
			unblock()
			if code := <-done; code != 404 {
				t.Fatalf("upstream failure returned %d", code)
			}
			if run("DELETE", "", false) != 400 {
				t.Fatal("failed transfer retained the slot")
			}
		})
	}
}
