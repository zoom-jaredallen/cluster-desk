package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

func TestApplicationPlanBoundary(t *testing.T) {
	var calls atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer backend.Close()
	const body = `{"action":"install","name":"desk-app","package":{"publisher":"lab","repository":"apps","id":"demo","version":"1.0.0","digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"profile":"private","access":[],"answers":{}}`
	for _, c := range []struct {
		ns     string
		write  bool
		body   string
		status int
	}{
		{"media", false, body, 403}, {"kube-system", true, body, 403}, {"default", true, body, 403},
		{"media", true, body, 404}, {"media", true, strings.Replace(body, "{", `{"action":"install",`, 1), 400},
		{"media", true, strings.Replace(body, "{}", `{"credential":{"password":"never-return"}}`, 1), 400},
		{"media", true, strings.Replace(body, "{}", `{"config":{"name":"other/claim","uid":"x"}}`, 1), 400},
	} {
		s := Server{Mode: "local", Writes: c.write, Cluster: &kube.Connection{Base: backend.URL, Transport: http.DefaultTransport}}
		req := httptest.NewRequest("POST", "http://localhost/api/v1/namespaces/"+c.ns+"/management/app-installs/plan", strings.NewReader(c.body))
		req.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != c.status || strings.Contains(w.Body.String(), "never-return") || strings.Contains(w.Body.String(), "reviewToken") {
			t.Errorf("expected %d got %d %s", c.status, w.Code, w.Body.String())
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unexpected query before validation")
	}
}

func TestApplicationPlanDisabled(t *testing.T) {
	reg, e := modules.New("")
	if e != nil {
		t.Fatal(e)
	}
	if e = reg.Disable("workloads"); e != nil {
		t.Fatal(e)
	}
	s := Server{Mode: "local", Writes: true, Modules: reg, Cluster: &kube.Connection{Transport: http.DefaultTransport}}
	req := httptest.NewRequest("POST", "http://localhost/api/v1/namespaces/media/management/app-installs/plan", nil)
	req.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != 404 || !strings.Contains(w.Body.String(), "Feature disabled") {
		t.Fatal(w.Code, w.Body.String())
	}
}
