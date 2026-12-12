package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"sigs.k8s.io/yaml"
)

func TestCatalogGitAccess(t *testing.T) {
	reg, e := modules.New("")
	if e != nil {
		t.Fatal(e)
	}
	s := Server{Writes: true, Mode: "managed", Managed: &Managed{allAdmins: true}, Modules: reg}
	for _, role := range []string{"administrator", "operator", "viewer"} {
		r := httptest.NewRequest("POST", "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{"user", role}))
		if s.permitWrite(r, catalogGitRoute) != (role == "administrator") {
			t.Error(role)
		}
		s.Managed.allAdmins = false
		if s.permitWrite(r, catalogGitRoute) {
			t.Error("scoped writer")
		}
		s.Managed.allAdmins = true
		r.Header.Set("Authorization", "Bearer caller")
		if s.permitWrite(r, catalogGitRoute) {
			t.Error("caller credential accepted")
		}
	}
}

func TestCatalogGitReview(t *testing.T) {
	current, err := os.ReadFile("../catalog/curated/cert-manager.yaml")
	if err != nil {
		t.Fatal(err)
	}
	original := string(current)
	previous, _, _, err := catalog.GitPins(original, "rollback")
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("a", 40)
	applied := "main@sha1:" + head
	resources := map[string]string{}
	for group, name := range map[string]string{"source.toolkit.fluxcd.io/v1": "gitrepositories", "helm.toolkit.fluxcd.io/v2": "helmreleases", "kustomize.toolkit.fluxcd.io/v1": "kustomizations", "cert-manager.io/v1": "certificates"} {
		resources["/apis/"+group] = `{"groupVersion":"` + group + `","resources":[{"name":"` + name + `"}]}`
	}
	for _, name := range []string{"certificates", "certificaterequests", "issuers", "clusterissuers", "orders", "challenges"} {
		group := "cert-manager.io"
		if name == "orders" || name == "challenges" {
			group = "acme.cert-manager.io"
		}
		resources["/apis/"+group+"/v1/"+name] = `{"items":[]}`
	}
	k := "/apis/kustomize.toolkit.fluxcd.io/v1/namespaces/flux-system/kustomizations/certs"
	src := "/apis/source.toolkit.fluxcd.io/v1/namespaces/flux-system/gitrepositories/repo"
	rel := "/apis/helm.toolkit.fluxcd.io/v2/namespaces/flux-system/helmreleases/cert-manager"
	oci := "/apis/source.toolkit.fluxcd.io/v1/namespaces/flux-system/ocirepositories/cert-manager"
	const ready = `"conditions":[{"type":"Ready","status":"True","observedGeneration":1}]`
	resources[k] = `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"name":"certs","namespace":"flux-system","uid":"ks","resourceVersion":"1","generation":1},"spec":{"path":"./apps/certs","sourceRef":{"kind":"GitRepository","name":"repo"}},"status":{` + ready + `,"lastAppliedRevision":"` + applied + `","inventory":{"entries":[{"id":"flux-system_cert-manager_helm.toolkit.fluxcd.io_HelmRelease","v":"v2"},{"id":"flux-system_cert-manager_source.toolkit.fluxcd.io_OCIRepository","v":"v1"}]}}}`
	resources[src] = `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"GitRepository","metadata":{"name":"repo","namespace":"flux-system","uid":"repo","resourceVersion":"1","generation":1},"spec":{"url":"https://github.com/org/lab","ref":{"branch":"main"}},"status":{` + ready + `,"artifact":{"revision":"` + applied + `"}}}`
	for i, doc := range strings.Split(strings.TrimPrefix(original, "---\n"), "---\n") {
		var obj map[string]any
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil {
			t.Fatal(err)
		}
		m := obj["metadata"].(map[string]any)
		m["generation"] = 1
		m["resourceVersion"] = "1"
		m["uid"] = obj["kind"]
		m["labels"] = map[string]string{"kustomize.toolkit.fluxcd.io/namespace": "flux-system", "kustomize.toolkit.fluxcd.io/name": "certs"}
		obj["status"] = json.RawMessage("{" + ready + "}")
		b, _ := json.Marshal(obj)
		resources[[]string{oci, rel}[i]] = string(b)
	}
	response := func(body string) *http.Response {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
	}
	h := &http.Client{Transport: gitMock(func(r *http.Request) (*http.Response, error) {
		data, ok := resources[r.URL.Path]
		if !ok || r.Method != "GET" {
			t.Errorf("unexpected Kubernetes request %s %s", r.Method, r.URL.Path)
		}
		return response(data), nil
	})}
	manifest := original
	commits := 0
	g := gitvm.Git{Repo: "org/lab", Branch: "main", Token: "github_pat_example_only", Transport: gitMock(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		var data string
		switch {
		case bytes.Contains(b, []byte("createCommitOnBranch")):
			commits++
			for _, expected := range []string{base64.StdEncoding.EncodeToString([]byte(previous)), `"expectedHeadOid":"` + head + `"`, `"path":"apps/certs/cert-manager.yaml"`} {
				if !strings.Contains(string(b), expected) {
					t.Error("commit payload mismatch")
				}
			}
			data = `{"createCommitOnBranch":{"commit":{"oid":"` + strings.Repeat("b", 40) + `"}}}`
		case bytes.Contains(b, []byte("apps/certs/kustomization.yaml")):
			data = `{"repository":{"object":{"text":"apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: [cert-manager.yaml]\n"}}}`
		case bytes.Contains(b, []byte("apps/certs/cert-manager.yaml")):
			text, _ := json.Marshal(manifest)
			data = `{"repository":{"object":{"text":` + string(text) + `}}}`
		default:
			data = `{"repository":{"ref":{"target":{"oid":"` + head + `"}}}}`
		}
		return response(`{"data":` + data + `}`), nil
	})}
	s := Server{Cluster: &kube.Connection{Base: "https://test.invalid"}}
	in := client.CatalogGitRequest{Action: "rollback"}
	actor := "alice"
	run := func(ok bool) client.CatalogGitChange {
		t.Helper()
		b, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "/", bytes.NewReader(b))
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor, "administrator"}))
		w := httptest.NewRecorder()
		e := s.reviewCatalogGit(w, r, h, g)
		if (e == nil) != ok {
			t.Fatalf("expected %v got %v", ok, e)
		}
		var result client.CatalogGitChange
		if ok && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("invalid response")
		}
		return result
	}
	review := run(true)
	if review.Commit != "" || review.Review == "" || review.KustomizationName != "certs" || review.KustomizationNamespace != "flux-system" || strings.Contains(review.Before, "apiVersion") {
		t.Fatal(review)
	}
	in.Review = review.Review
	in.ConfirmName = "other"
	run(false)
	in.ConfirmName = "cert-manager"
	actor = "bob"
	run(false)
	actor = "alice"
	in.Review = "1.expired"
	run(false)
	in.Review = review.Review
	manifest += "# drift"
	run(false)
	manifest = original
	head = strings.Repeat("d", 40)
	run(false)
	head = strings.Repeat("a", 40)
	for _, tc := range [][3]string{{rel, `"spec":{`, `"spec":{"kubeConfig":{},`}, {src, `"ref":{`, `"include":[{}],"ref":{`}, {k, "_OCIRepository", "_Other"}, {k, "./apps/certs", "../apps/certs"}, {src, "org/lab", "other/lab"}, {src, `"branch":"main"`, `"branch":"dev"`}, {rel, `"uid":"HelmRelease"`, `"uid":"replacement"`}, {oci, `"kustomize.toolkit.fluxcd.io/name":"certs"`, `"kustomize.toolkit.fluxcd.io/name":"other"`}, {"/apis/cert-manager.io/v1/certificates", "[]", "[{}]"}} {
		old := resources[tc[0]]
		resources[tc[0]] = strings.Replace(old, tc[1], tc[2], 1)
		if old == resources[tc[0]] {
			t.Fatal("fixture mismatch", tc)
		}
		run(false)
		resources[tc[0]] = old
	}
	if commits != 0 {
		t.Fatal("unexpected commit")
	}
	if run(true).Commit != strings.Repeat("b", 40) || commits != 1 {
		t.Fatal("missing conditional commit")
	}
}
