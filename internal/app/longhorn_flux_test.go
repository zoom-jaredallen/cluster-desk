package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/base64"
	"encoding/json"
	"io"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLonghornFluxReview(t *testing.T) {
	t.Setenv("CLUSTERDESK_LONGHORN_FLUX", "true")
	t.Setenv("CLUSTERDESK_GIT_REPOSITORY", "org/lab")
	t.Setenv("CLUSTERDESK_GIT_BRANCH", "main")
	head := strings.Repeat("a", 40)
	branch := head
	next := strings.Repeat("b", 40)
	ready := `"conditions":[{"type":"Ready","status":"True","observedGeneration":1}]`
	revision := "main@sha1:" + head
	const owner = `"labels":{"kustomize.toolkit.fluxcd.io/name":"storage","kustomize.toolkit.fluxcd.io/namespace":"flux"}`
	hr := `{"apiVersion":"helm.toolkit.fluxcd.io/v2","kind":"HelmRelease","metadata":{"name":"longhorn","namespace":"longhorn-system","uid":"hr","generation":1,"resourceVersion":"2",` + owner + `},"spec":{"chart":{"spec":{"chart":"longhorn"}},"values":{"defaultSettings":{"defaultDataLocality":"disabled"}}},"status":{` + ready + `}}`
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" {
			t.Error("Flux changes must never write Kubernetes")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/kustomizations/storage"):
			io.WriteString(w, `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"name":"storage","namespace":"flux","uid":"ks","resourceVersion":"1","generation":1},"spec":{"path":"./infra","sourceRef":{"kind":"GitRepository","name":"repo"}},"status":{`+ready+`,"inventory":{"entries":[{"id":"longhorn-system_edge_longhorn.io_Node","v":"v1beta2"},{"id":"longhorn-system_longhorn_helm.toolkit.fluxcd.io_HelmRelease","v":"v2"}]},"lastAppliedRevision":"`+revision+`"}}`)
		case strings.HasSuffix(r.URL.Path, "/gitrepositories/repo"):
			io.WriteString(w, `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"GitRepository","metadata":{"name":"repo","namespace":"flux","uid":"src","resourceVersion":"1","generation":1},"spec":{"url":"https://github.com/org/lab.git","ref":{"branch":"main"}},"status":{`+ready+`,"artifact":{"revision":"`+revision+`"}}}`)
		case strings.HasSuffix(r.URL.Path, "/helmreleases/longhorn"):
			io.WriteString(w, hr)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	var commits []string
	g := gitvm.Git{Repo: "org/lab", Branch: "main", Token: "github_pat_example_only", Transport: gitMock(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		b := string(raw)
		var data string
		switch {
		case strings.Contains(b, "createCommitOnBranch"):
			var request struct {
				Variables struct {
					Input struct {
						ExpectedHeadOid string
						FileChanges     struct {
							Additions []struct{ Path, Contents string }
						}
					}
				}
			}
			if json.Unmarshal(raw, &request) != nil || request.Variables.Input.ExpectedHeadOid != head || len(request.Variables.Input.FileChanges.Additions) != 1 {
				t.Fatalf("missing compare-and-swap")
			}
			diff := request.Variables.Input.FileChanges.Additions[0]
			edited, _ := base64.StdEncoding.DecodeString(diff.Contents)
			commits = append(commits, diff.Path+" "+string(edited))
			data = `{"createCommitOnBranch":{"commit":{"oid":"` + next + `"}}}`
		case strings.Contains(b, "infra/kustomization.yaml"):
			data = `{"repository":{"object":{"text":"resources:\n- edge.yaml\n- release.yaml\n"}}}`
		case strings.Contains(b, "infra/edge.yaml"):
			data = `{"repository":{"object":{"text":"apiVersion: longhorn.io/v1beta2\nkind: Node\nmetadata: {name: edge, namespace: longhorn-system}\nspec: {allowScheduling: true, future: keep}\n"}}}`
		case strings.Contains(b, "infra/release.yaml"):
			data = `{"repository":{"object":{"text":"apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: longhorn, namespace: longhorn-system}\nspec:\n  chart:\n    spec:\n      chart: longhorn\n  values:\n    defaultSettings:\n      defaultDataLocality: disabled\n"}}}`
		default:
			data = `{"repository":{"ref":{"target":{"oid":"` + branch + `"}}}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":` + data + `}`))}, nil
	})}
	r := httptest.NewRequest("POST", "/", nil)
	s := Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: api.URL}}
	q := longhornRequest{ctx: r.Context(), c: kube.NewClients(api.URL, api.Client()), providerNamespace: "longhorn-system"}
	var node u.Unstructured
	if json.Unmarshal([]byte(`{"apiVersion":"longhorn.io/v1beta2","kind":"Node","metadata":{"name":"edge","uid":"one","namespace":"longhorn-system",`+owner+`}}`), &node) != nil {
		t.Fatal("fixture")
	}
	p := lhPlan{longhornRequest: q, body: map[string]any{"allowScheduling": false}}
	in := client.LonghornIntent{Name: "edge", Manifest: "edge.yaml", Action: "node"}
	branch = next
	if p.fluxPlan(&s, r, in, &node, g) == nil {
		t.Error("stale branch")
	}
	branch = head
	if err := p.fluxPlan(&s, r, in, &node, g); err != nil {
		t.Fatal(err)
	}
	if len(commits) > 0 || p.apply(false) != nil || p.commit != next || len(commits) != 1 || !strings.Contains(commits[0], "allowScheduling: false") || !strings.Contains(commits[0], "future: keep") {
		t.Fatal(commits)
	}
	task := lhTask{Name: "edge", UID: "one", Kind: "nodes", Identity: p.identity, Commit: next, Flux: p.flux}
	if task.fluxApplied(q) {
		t.Fatal("previous revision observed as applied")
	}
	revision = "main@sha1:" + next
	if !task.fluxApplied(q) {
		t.Fatal("commit not reconciled")
	}
	revision = "main@sha1:" + head
	node.SetAnnotations(map[string]string{"clusterdesk.local/protected": "true"})
	if p.fluxPlan(&s, r, in, &node, g) == nil {
		t.Fatal("protected node")
	}
	t.Setenv("CLUSTERDESK_LONGHORN_FLUX_RELEASE", "longhorn")
	t.Setenv("CLUSTERDESK_LONGHORN_FLUX_MANIFEST", "release.yaml")
	var setting u.Unstructured
	json.Unmarshal([]byte(`{"apiVersion":"longhorn.io/v1beta2","kind":"Setting","metadata":{"name":"default-data-locality","namespace":"longhorn-system"},"value":"disabled"}`), &setting)
	p = lhPlan{longhornRequest: q, body: map[string]any{"value": "best-effort"}}
	in = client.LonghornIntent{Action: "setting", Name: "default-data-locality", Manifest: "release.yaml"}
	if err := p.fluxPlan(&s, r, in, &setting, g); err != nil {
		t.Fatal(err)
	}
	if p.apply(false) != nil || len(commits) != 2 || !strings.Contains(commits[1], "defaultDataLocality: best-effort") {
		t.Fatal(commits)
	}
}

func TestLonghornHelmControllerOwnership(t *testing.T) {
	const raw = `{"apiVersion":"helm.toolkit.fluxcd.io/v2","kind":"HelmRelease","metadata":{"name":"longhorn","namespace":"longhorn-system","labels":{"kustomize.toolkit.fluxcd.io/name":"storage","kustomize.toolkit.fluxcd.io/namespace":"flux"},"annotations":{"reconcile.fluxcd.io/requestedAt":"2026-12-01T12:00:00Z"},"managedFields":[{"manager":"kustomize-controller"},{"manager":"helm-controller","fieldsV1":{"f:metadata":{"f:finalizers":{".":{},"v:\"finalizers.fluxcd.io\"":{}}}}},{"manager":"helm-controller","subresource":"status","fieldsV1":{"f:status":{}}}]}}`
	for _, tc := range []struct{ name, from, to, want string }{
		{"status and finalizers", "", "", "flux/storage"},
		{"competing spec", "f:metadata", "f:spec", ""},
		{"competing field", "f:finalizers", "f:annotations", ""},
		{"other kind", "HelmRelease", "Node", ""},
		{"suspended reconciliation", "reconcile.fluxcd.io/requestedAt", "kustomize.toolkit.fluxcd.io/reconcile", ""},
		{"other controller", "helm-controller", "argocd-controller", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var obj u.Unstructured
			if err := json.Unmarshal([]byte(strings.Replace(raw, tc.from, tc.to, 1)), &obj); err != nil {
				t.Fatal(err)
			}
			if got := lhFluxOwner(&obj); got != tc.want {
				t.Fatalf("owner %q, want %q", got, tc.want)
			}
		})
	}
}
