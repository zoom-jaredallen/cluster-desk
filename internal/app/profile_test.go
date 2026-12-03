package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDisabledFeaturesHaveNoReadsWatchesOrActions(t *testing.T) {
	registry, _ := modules.New("")
	if err := registry.Disable("vms,disks,workloads"); err != nil {
		t.Fatal(err)
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/nodes") {
			t.Errorf("disabled feature read: %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer backend.Close()
	s := Server{Mode: "cluster", Writes: true, Modules: registry, Cluster: &kube.Connection{Base: backend.URL, Transport: backend.Client().Transport}}
	h := s.Handler()
	for _, tc := range []struct {
		method, path string
		code         int
	}{{"GET", "inventory", 200}, {"GET", "modules/workloads", 404}, {"POST", "namespaces/lab/vms/demo/stop", 404}, {"GET", "namespaces/lab/pods/helper/logs", 404}, {"POST", "namespaces/lab/uploads", 404}} {
		r := httptest.NewRequest(tc.method, "/api/v1/"+tc.path, nil)
		r.Header.Set("Authorization", "Bearer scoped")
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc.path, w.Code)
		}
	}
}
