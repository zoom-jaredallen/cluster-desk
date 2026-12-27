package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func setupRoutes(s *Server) http.Handler {
	mux := http.NewServeMux()
	s.registerNamespaceProfiles(func(pattern string, _ bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(&activityWriter{ResponseWriter: w}, r, s.Cluster.Client("")); err != nil {
				fail(w, err)
			}
		})
	})
	return mux
}

func setupCall(t *testing.T, mux http.Handler, path string, in any, code int, out any) {
	t.Helper()
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	method := "POST"
	if in == nil {
		method = "GET"
	}
	r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(string(b)))
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "owner", role: "administrator"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != code || strings.Contains(w.Body.String(), "PRIVATE") {
		t.Fatalf("%s expected %d got %d %s", path, code, w.Code, w.Body)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNamespaceProfilesPresets(t *testing.T) {
	s := &Server{Mode: "local", Writes: true, Cluster: &kube.Connection{}}
	mux := setupRoutes(s)
	var out client.NamespaceProfileList
	setupCall(t, mux, "namespace-profiles", nil, 200, &out)
	if len(out.Items) != 2 || out.Items[0].Quota["services.loadbalancers"] != "0" || len(out.Items[1].DefaultRequest) > 0 {
		t.Fatal(out)
	}
	s.NamespaceProfileDir = t.TempDir()
	for _, p := range []string{
		`{"quota":{"requests.memory":"-1"}}`,
		`{"quota":{"requests.cpu":"3"},"defaultRequest":{"cpu":"2"},"defaultLimit":{"cpu":"1"}}`,
		`{"quota":{"bad_class.storageclass.storage.k8s.io/requests.storage":"1Gi"}}`,
		`{"quota":{"requests.cpu":"1"},"quota":{"requests.cpu":"2"}}`,
		`{"quota":{"services.loadbalancers":"1.5"}}`,
		`{"quota":{"requests.memory":"1Gi"},"secret":"PRIVATE"}`,
	} {
		raw := `[{"id":"dev","name":"Dev","version":"v1",` + p[1:] + "]"
		if err := os.WriteFile(filepath.Join(s.NamespaceProfileDir, "profiles.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		setupCall(t, mux, "namespace-profiles", nil, 503, nil)
	}
}
