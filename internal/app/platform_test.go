package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"context"
	"encoding/json"
	"fmt"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlatformSecretBoundary(t *testing.T) {
	var writes int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews") {
			fmt.Fprint(w, `{"status":{"allowed":true}}`)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/v1/namespaces/lab/secrets") {
			t.Error(r.URL.Path)
			w.WriteHeader(404)
			return
		}
		if r.Method == "GET" {
			if !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadata") {
				t.Error("expected metadata only")
			}
			fmt.Fprint(w, `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadataList","items":[{"metadata":{"name":"sample","uid":"u","resourceVersion":"1","annotations":{"note":"private-marker"}}}]}`)
			return
		}
		writes++
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"Secret","metadata":{"name":"sample","uid":"u","resourceVersion":"1"},"data":{"key":"private-marker"}}`)
	}))
	defer up.Close()
	reg, _ := modules.New("")
	s := Server{Mode: "cluster", Writes: true, Modules: reg, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
	h := s.Handler()
	for _, tc := range []struct {
		method, body string
		code         int
	}{{"GET", "", 200}, {"POST", `{"action":"create","name":"sample","data":{"key":"private-marker"}}`, 202}, {"POST", `{"action":"create","name":"sample","data":{"bad/key":"x"}}`, 400}} {
		r := httptest.NewRequest(tc.method, "/api/v1/namespaces/lab/management/secrets", strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer caller")
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code || strings.Contains(w.Body.String(), "private-marker") || !json.Valid(w.Body.Bytes()) {
			t.Errorf("unexpected response %d", w.Code)
		}
	}
	if writes != 1 {
		t.Fatal(writes)
	}
}
func TestPlatformRoles(t *testing.T) {
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	for _, role := range []string{"viewer", "operator", "administrator"} {
		r := httptest.NewRequest("POST", "/", nil)
		r.SetPathValue("ns", "lab")
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "user", role: role}))
		if s.permitWrite(r, "POST /api/v1/namespaces/{ns}/management/{kind}") != (role == "administrator") {
			t.Error(role)
		}
		r.SetPathValue("ns", "default")
		if s.permitWrite(r, "POST /api/v1/namespaces/{ns}/management/{kind}") {
			t.Error("scope")
		}
	}
}

func TestAdvancedTemplate(t *testing.T) {
	pod := object{"containers": []any{object{"name": "main", "image": "example:1", "args": []any{"keep"}}}}
	for _, bad := range []string{`{"hostNetwork":true}`, `{"container":{"securityContext":{"privileged":true}}}`, `{"volumes":[{"name":"v","hostPath":{"path":"/"}}]}`, `{"container":{"readinessProbe":{"httpGet":{"host":"elsewhere","port":80}}}}`, `{"sidecars":[{"name":"main","image":"other"}]}`} {
		if configurePod(pod, "main", bad) == nil {
			t.Fatal("accepted unsupported fields")
		}
	}
	if err := configurePod(pod, "main", `{"container":{"env":[{"name":"MODE","valueFrom":{"configMapKeyRef":{"name":"settings","key":"mode"}}}],"readinessProbe":{"tcpSocket":{"port":80}}},"sidecars":[{"name":"helper","image":"busybox:1"}],"volumes":[{"name":"scratch","emptyDir":{}}]}`); err != nil {
		t.Fatal(err)
	}
	list := pod["containers"].([]any)
	if len(list) != 2 || list[0].(object)["args"] == nil || list[1].(object)["securityContext"] == nil {
		t.Fatal("lost configuration")
	}
}

func TestNamespaceAdministrationRequiresSeparateOptIn(t *testing.T) {
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	for _, enabled := range []string{"", "true"} {
		t.Setenv("CLUSTERDESK_NAMESPACE_ADMIN", enabled)
		for _, role := range []string{"viewer", "operator", "administrator"} {
			r := httptest.NewRequest("POST", "/", nil)
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "user", role: role}))
			if s.permitWrite(r, "POST /api/v1/managed-namespaces") != (enabled == "true" && role == "administrator") {
				t.Fatal(role, enabled)
			}
		}
	}
}
func TestFluxReleaseScopeAndRestore(t *testing.T) {
	in := client.ManagedChange{Name: "desk-web", Chart: "podinfo", Source: "flux-system/approved", Version: "6.9.2", Values: "settings"}
	fields, err := helmFields("lab", in, nil)
	if err != nil {
		t.Fatal(err)
	}
	spec := fields["spec"].(object)
	if field(spec, "serviceAccountName") != "cluster-desk-helm" || field(spec, "targetNamespace") != "lab" || field(spec, "storageNamespace") != "lab" {
		t.Fatal("incorrect release identity")
	}
	o := &u.Unstructured{Object: object{"metadata": object{"name": in.Name, "labels": object{ownerKey: "true"}}, "spec": spec, "status": object{"history": []any{object{"chartVersion": "6.9.1"}}}}}
	in.Action = "rollback"
	if _, err = helmFields("lab", in, o); err == nil {
		t.Fatal("accepted absent revision")
	}
	in.Version = "6.9.1"
	patch, err := helmFields("lab", in, o)
	if err != nil || len(patch) != 1 || patch["spec/chart/spec/version"] != in.Version {
		t.Fatal("restore must only change version")
	}
	spec["serviceAccountName"] = "other"
	if len(managedSummary("helmreleases", o, true).Actions) != 0 {
		t.Fatal("external installer editable")
	}
	in.Source = "other/repo"
	if _, err = helmFields("lab", in, nil); err == nil {
		t.Fatal("unexpected repository scope")
	}
	in.Source = "lab/repo"
	in.Version = "*"
	if _, err = helmFields("lab", in, nil); err == nil {
		t.Fatal("unbounded chart version")
	}
}

func TestReviewedFluxDisablesLegacyReconcile(t *testing.T) {
	o := &u.Unstructured{Object: object{"metadata": object{"name": "desk-web"}}}
	in := client.ManagedChange{Name: "desk-web", Action: "reconcile"}
	for _, enabled := range []string{"false", "true"} {
		t.Setenv("CLUSTERDESK_FLUX_RECONCILE", enabled)
		_, err := helmFields("lab", in, o)
		if (err != nil) != (enabled == "true") {
			t.Fatalf("legacy reconcile with review %s: %v", enabled, err)
		}
	}
}
