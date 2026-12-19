package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDNSMarketplaceDigestRequired(t *testing.T) {
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("write before verification")
		}
		w.WriteHeader(404)
	}))
	defer u.Close()
	s := (&Server{Writes: true, Mode: "local", Cluster: &kube.Connection{Base: u.URL}}).Handler()
	for _, path := range []string{"/api/v1/marketplace/external-dns", "/api/v1/dns/setup"} {
		r := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(`{"action":"install"}`))
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 409 {
			t.Error(path, w.Code)
		}
	}
}

func TestDNSMarketplaceRecognizesPreviousRelease(t *testing.T) {
	const prior = "sha256:f715a7545b7b0188b98ed391162562a26e1ca9ac9b604fa86ea084ed56aec67b"
	stored := prior
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"apiVersion":"v1","kind":"ConfigMap","metadata":{"uid":"a","resourceVersion":"9","name":"clusterdesk-dns-profiles","labels":{"clusterdesk.local/dns-registry":"v1"}},"data":{"package":"` + stored + `","schema":"v1"}}`))
	}))
	defer u.Close()
	h := (&Server{Writes: true, Mode: "local", Cluster: &kube.Connection{Base: u.URL}}).Handler()
	for _, digest := range []string{prior, "sha256:" + strings.Repeat("0", 64)} {
		stored = digest
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+dnsMarketPath, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"installed":true`) || strings.Contains(w.Body.String(), `"installedVersion":"1.0.2"`) != (digest == prior) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
