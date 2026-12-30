package app

import (
	"net/http/httptest"
	"testing"

	"clusterdesk.local/clusterdesk/internal/modules"
)

func TestRouteDenialsBeforeDispatch(t *testing.T) {
	// No cluster client. Reaching the backend would panic before any request.
	const base = "/api/v1/namespaces/lab/"
	for _, tc := range []struct {
		method, path, mode, disabled string
		writes                       bool
		status                       int
	}{
		{"HEAD", "load-balancers/demo", "local", "", true, 405},
		{"HEAD", "workload-proposals/id", "local", "", true, 405},
		{"GET", "load-balancer-targets", "cluster", "", true, 401},
		{"POST", "workload-proposals/apply", "cluster", "", true, 401},
		{"DELETE", "load-balancers/demo", "local", "", false, 403},
		{"PATCH", "load-balancers/demo", "local", "", false, 403},
		{"POST", "load-balancers", "local", "", false, 403},
		{"POST", "workload-proposals/review", "local", "", false, 403},
		{"POST", "workload-proposals/apply", "local", "", false, 403},
		{"POST", "workload-proposals/apply", "local", "workloads", true, 404},
		{"GET", "load-balancer-targets", "local", "vms,workloads", true, 404},
		{"GET", "load-balancers/bad!", "local", "", true, 400},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			reg, err := modules.New("")
			if err != nil {
				t.Fatal(err)
			}
			if tc.disabled != "" {
				if err := reg.Disable(tc.disabled); err != nil {
					t.Fatal(err)
				}
			}
			s := &Server{Mode: tc.mode, Modules: reg, Writes: tc.writes}
			r := httptest.NewRequest(tc.method, "http://localhost"+base+tc.path, nil)
			r.Header.Set("X-ClusterDesk-Request", "1")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("got %d, want %d", w.Code, tc.status)
			}
		})
	}
}
