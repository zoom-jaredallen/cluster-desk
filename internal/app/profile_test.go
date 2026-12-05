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
	if err := registry.Disable("vms,disks,workloads,certificates"); err != nil {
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
	}{{"POST", "operations/node-scheduling", 404}, {"GET", "storage/claims", 404}, {"GET", "storage/snapshots", 404}, {"GET", "storage/longhorn", 404}, {"GET", "load-balancers", 404}, {"GET", "ingresses", 404}, {"GET", "certificates", 404}, {"POST", "namespaces/lab/ingresses", 404}, {"POST", "namespaces/lab/certificates", 404}, {"GET", "inventory", 200}, {"GET", "modules/workloads", 404}, {"POST", "namespaces/lab/vms/demo/stop", 404}, {"GET", "namespaces/lab/pods/helper/logs", 404}, {"POST", "namespaces/lab/uploads", 404}} {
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

// Container publication and plain HTTP routing must work on stock K3s.
// Unexpected discovery is a failure even if a handler downgrades it to a warning.
func TestContainerNetworkingWithoutGuestOrCertificateAPIs(t *testing.T) {
	registry, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	if err = registry.Disable("vms,disks,certificates"); err != nil {
		t.Fatal(err)
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || strings.Contains(r.URL.Path, "kubevirt") || strings.Contains(r.URL.Path, "cert-manager") || strings.Contains(r.URL.Path, "/secrets") {
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer backend.Close()
	s := Server{Mode: "cluster", Writes: true, Modules: registry, Cluster: &kube.Connection{Base: backend.URL, Transport: backend.Client().Transport}}
	h := s.Handler()
	for _, path := range []string{"load-balancers", "namespaces/lab/load-balancer-targets", "ingresses", "namespaces/lab/ingress-options"} {
		r := httptest.NewRequest("GET", "/api/v1/"+path, nil)
		r.Header.Set("Authorization", "Bearer scoped")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if strings.HasSuffix(path, "ingress-options") && !strings.Contains(w.Body.String(), `"certificateEnabled":false`) {
			t.Errorf("missing certificate capability: %s", w.Body.String())
		}
	}
}
