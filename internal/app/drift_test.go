package app

import (
	"bytes"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const driftManifest = `apiVersion: apps/v1
kind: Deployment
metadata: {name: web, namespace: lab}
spec:
  replicas: 3
  template:
    spec:
      containers:
        - name: web
          image: example.test/app:v2
          env: [{name: PRIVATE, value: PRIVATE}]
`

func TestDriftEvidenceAndScope(t *testing.T) {
	var reads []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads = append(reads, r.URL.Path)
		if r.Method != "GET" {
			t.Error("drift performed mutation")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/kustomize.toolkit.fluxcd.io/v1/namespaces/lab/kustomizations/site":
			fmt.Fprint(w, `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"namespace":"lab","name":"site","uid":"owner","resourceVersion":"1"},"status":{"lastAppliedRevision":"https://user:PRIVATE@example.test/git","inventory":{"entries":[{"id":"lab_web_apps_Deployment","v":"v1"},{"id":"lab_lost_apps_Deployment","v":"v1"},{"id":"other_foreign_apps_Deployment","v":"v1"},{"id":"lab_hidden__Secret","v":"v1"}]}}}`)
		case "/apis/apps/v1/namespaces/lab/deployments/web":
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"namespace":"lab","name":"web","uid":"live","resourceVersion":"2","labels":{"kustomize.toolkit.fluxcd.io/name":"another","kustomize.toolkit.fluxcd.io/namespace":"lab"}},"spec":{"replicas":2,"template":{"spec":{"containers":[{"name":"sidecar","image":"PRIVATE"},{"name":"web","image":"example.test/app:v2","env":[{"name":"PRIVATE","value":"PRIVATE"}]}]}}}}`)
		case "/apis/apps/v1/namespaces/lab/deployments/lost":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":404,"reason":"NotFound","message":"PRIVATE"}`)
		default:
			t.Errorf("unexpected read %s", r.URL.Path)
			w.WriteHeader(403)
		}
	}))
	defer server.Close()
	s := Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}, Cluster: &kube.Connection{Base: server.URL}}
	mux := http.NewServeMux()
	s.registerDrift(func(path string, write bool, fn func(http.ResponseWriter, *http.Request, *http.Client) error) {
		if write {
			t.Fatal("comparison should be read only")
		}
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if err := fn(w, r, server.Client()); err != nil {
				fail(w, err)
			}
		})
	})
	call := func(method, path string, body any, code int) string {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/api/v1/drift/"+path, bytes.NewReader(data))
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{role: "administrator"}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != code || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatalf("status %d invalid or sensitive response", w.Code)
		}
		return w.Body.String()
	}
	got := call("GET", "inventory?namespace=lab&name=site&uid=owner", nil, 200)
	for _, v := range []string{"owner-changed", "missing", "out-of-scope", "unsupported"} {
		if !strings.Contains(got, v) {
			t.Errorf("missing %s in %s", v, got)
		}
	}
	call("GET", "inventory?namespace=lab&name=site&uid=other", nil, 409)
	call("GET", "inventory?namespace=other&name=site", nil, 403)
	got = call("POST", "compare", map[string]string{"manifest": driftManifest, "uid": "live"}, 200)
	if !strings.Contains(got, `"different":1`) || !strings.Contains(got, `"matched":1`) || !strings.Contains(got, `"path":"spec.replicas"`) {
		t.Fatal(got)
	}
	call("POST", "compare", map[string]string{"manifest": driftManifest, "uid": "old"}, 409)
	n := len(reads)
	for _, m := range []string{driftManifest + "\n---\n" + driftManifest, strings.Replace(driftManifest, "replicas: 3", "replicas: &a [*a]", 1), "kind: Secret", strings.Replace(driftManifest, "apps/v1", "malicious/v1", 1), strings.Replace(driftManifest, "replicas: 3", "replicas: 2\n  replicas: 1", 1)} {
		call("POST", "compare", map[string]string{"manifest": m}, 400)
	}
	call("POST", "compare", map[string]string{"manifest": strings.Replace(driftManifest, "namespace: lab", "namespace: other", 1)}, 403)
	if len(reads) != n {
		t.Fatal("invalid input reached Kubernetes")
	}
}
func TestDeliveryGates(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("ns", "lab")
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{role: "administrator"}))
	const route = "POST /api/v1/namespaces/{ns}/delivery/{kind}/{name}/reconcile"
	t.Setenv("CLUSTERDESK_FLUX_RECONCILE", "false")
	if s.permitWrite(r, route) || s.sharedObservability(r) {
		t.Fatal("unexpected privilege")
	}
	t.Setenv("CLUSTERDESK_FLUX_RECONCILE", "true")
	if !s.permitWrite(r, route) {
		t.Fatal("missing scoped reconcile")
	}
	r.SetPathValue("ns", "other")
	if s.permitWrite(r, route) {
		t.Fatal("cross-scope grant")
	}
	s.Managed.allAdmins = true
	if !s.sharedObservability(r) {
		t.Fatal("missing trusted provider")
	}
	for _, mode := range []string{"cluster", "proxy-viewer"} {
		s.Mode = mode
		if s.sharedObservability(r) {
			t.Fatal("shared provider exposed")
		}
	}
}

func TestDriftQuantitiesAndPaths(t *testing.T) {
	project := func(q string) (string, error) {
		values, _, err := driftProjection(map[string]any{"kind": "PersistentVolumeClaim", "spec": map[string]any{"resources": map[string]any{"requests": map[string]any{"storage": q}}}})
		return values["spec.resources.requests.storage"], err
	}
	for _, q := range []string{"1Ki", "1.024E3", "1024000m", "1024.0"} {
		if got, e := project(q); e != nil || got != "1024" {
			t.Errorf("%s produced %s, %v", q, got, e)
		}
	}
	for _, q := range []string{"1e999999999", "-1", "NaN"} {
		if _, e := project(q); e == nil {
			t.Errorf("accepted %s", q)
		}
	}
	_, _, err := driftProjection(map[string]any{"kind": "Deployment", "spec": map[string]any{"template": map[string]any{"spec": map[string]any{"containers": map[string]any{"*": map[string]any{"image": "bad"}}}}}})
	if err == nil {
		t.Fatal("accepted a mapping in place of containers")
	}
}
