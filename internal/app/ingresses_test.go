package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const ingressTestBase = "/api/v1/namespaces/lab/ingresses"
const ingressTestBackend = "/apis/networking.k8s.io/v1"

const slicePath = "/apis/discovery.k8s.io/v1/namespaces/lab/endpointslices"

type ingressFixture struct {
	onDryRun  func()
	t         *testing.T
	handler   http.Handler
	data      map[string]string
	writes    []string
	reads     []string
	deletions []string
	denied    string
	mutated   bool
}

func newIngressFixture(t *testing.T) *ingressFixture {
	t.Helper()
	f := &ingressFixture{t: t, data: map[string]string{
		slicePath: `{"items":[]}`,
		ingressTestBackend + "/ingressclasses/traefik": `{"apiVersion":"networking.k8s.io/v1","kind":"IngressClass","metadata":{"name":"traefik","uid":"class","resourceVersion":"2"},"spec":{"controller":"traefik.io/ingress-controller"}}`,
		ingressTestBackend + "/ingresses":              `{"apiVersion":"networking.k8s.io/v1","kind":"IngressList","items":[]}`,
		"/api/v1/namespaces/lab/services/web":          `{"apiVersion":"v1","kind":"Service","metadata":{"name":"web","namespace":"lab","uid":"svc","resourceVersion":"4"},"spec":{"type":"ClusterIP","selector":{"app":"web"},"ports":[{"name":"http","port":80,"protocol":"TCP"},{"name":"dns","port":53,"protocol":"UDP"}]}}`,
	}}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			f.reads = append(f.reads, r.URL.Path)
		}
		if r.Method == "POST" && r.URL.Path == ingressTestBackend+"/namespaces/lab/ingresses" {
			if f.onDryRun != nil && r.URL.Query().Get("dryRun") == "All" {
				f.onDryRun()
			}
			f.writes = append(f.writes, r.URL.Query().Get("dryRun"))
			var route map[string]any
			if err := json.NewDecoder(r.Body).Decode(&route); err != nil {
				t.Error(err)
			}
			if f.mutated {
				route["metadata"].(map[string]any)["annotations"] = map[string]string{"router.example/config": "injected"}
			}
			_ = json.NewEncoder(w).Encode(route)
			return
		}
		if r.Method == "DELETE" && r.URL.Path == ingressTestBackend+"/namespaces/lab/ingresses/route" {
			raw, _ := io.ReadAll(r.Body)
			f.deletions = append(f.deletions, string(raw))
			io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
			return
		}
		if r.URL.Path == f.denied {
			w.WriteHeader(403)
			io.WriteString(w, `{"message":"sensitive upstream details"}`)
			return
		}
		data, ok := f.data[r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"not found"}`)
			return
		}
		io.WriteString(w, data)
	}))
	t.Cleanup(backend.Close)
	server := Server{Mode: "local", Cluster: &kube.Connection{Base: backend.URL}}
	mux := http.NewServeMux()
	server.registerIngresses(func(pattern string, write bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if (r.Method != "GET") != write {
				t.Error("Incorrect write guard")
			}
			if err := handle(w, r, backend.Client()); err != nil {
				fail(w, err)
			}
		})
	})
	f.handler = mux
	return f
}

func (f *ingressFixture) request(method, path, actor string, body any, status int) string {
	f.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	request := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	request = request.WithContext(context.WithValue(request.Context(), principalKey{}, principal{actor: actor, role: "administrator"}))
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, request)
	if recorder.Code != status {
		f.t.Fatalf("%s %s returned %d, want %d: %s", method, path, recorder.Code, status, recorder.Body.String())
	}
	return recorder.Body.String()
}

func (f *ingressFixture) review(method, path string, body any) client.IngressReview {
	f.t.Helper()
	var out client.IngressReview
	if err := json.Unmarshal([]byte(f.request(method, path, "alice", body, 200)), &out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func ingressTestCreate() client.IngressCreate {
	return client.IngressCreate{Name: "route", ClassName: "traefik", Host: "app.example.test", Path: "/docs", PathType: "Prefix", Service: "web", Port: 80}
}

func TestIngressHTTPCreateBindsReviewToActorIntentAndDependencies(t *testing.T) {
	f := newIngressFixture(t)
	in := ingressTestCreate()
	review := f.review("POST", ingressTestBase, in)
	if review.Applied || review.Ingress.Rules[0].Service != "web" || !slices.Equal(f.writes, []string{"All"}) {
		t.Fatalf("Review must dry-run only: %+v %v", review, f.writes)
	}
	in.Token, in.Expires, in.ConfirmName = review.Token, &review.Expires, in.Name
	f.request("POST", ingressTestBase, "bob", in, 409)
	in.Path = "/different"
	f.request("POST", ingressTestBase, "alice", in, 409)
	in.Path = "/docs"
	service := "/api/v1/namespaces/lab/services/web"
	original := f.data[service]
	f.data[service] = strings.ReplaceAll(original, `"uid":"svc"`, `"uid":"new"`)
	f.request("POST", ingressTestBase, "alice", in, 409)
	f.data[service] = original
	if applied := f.review("POST", ingressTestBase, in); !applied.Applied || !slices.Equal(f.writes, []string{"All", "All", ""}) {
		t.Fatalf("Confirmation must repeat the dry run and apply: %+v %v", applied, f.writes)
	}
}

func TestIngressCreateRejectsConflictAndAdmissionMutation(t *testing.T) {
	f := newIngressFixture(t)
	in := ingressTestCreate()
	in.Port = 53
	f.request("POST", ingressTestBase, "alice", in, 422)
	in.Port = 80
	in.Path = "/docs/%2e%2e"
	f.request("POST", ingressTestBase, "alice", in, 400)
	in.Path = "/docs"
	f.data[ingressTestBackend+"/ingresses"] = `{"kind":"IngressList","apiVersion":"networking.k8s.io/v1","items":[{"metadata":{"name":"other","namespace":"elsewhere"},"spec":{"rules":[{"host":"*.example.test"}]}}]}`
	body := f.request("POST", ingressTestBase, "alice", in, 409)
	if strings.Contains(body, "elsewhere") || len(f.writes) != 0 {
		t.Fatalf("Host rejection must precede dry run and preserve other namespace identity: %s %v", body, f.writes)
	}
	f.data[ingressTestBackend+"/ingresses"] = `{"kind":"IngressList","apiVersion":"networking.k8s.io/v1","items":[]}`
	f.denied = ingressTestBackend + "/ingresses"
	f.request("POST", ingressTestBase, "alice", in, 403)
	f.denied = ""
	f.mutated = true
	f.request("POST", ingressTestBase, "alice", in, 409)
	if !slices.Equal(f.writes, []string{"All"}) {
		t.Fatalf("Mutated dry-run route must not be applied: %v", f.writes)
	}
}

func TestIngressWithdrawRejectsStaleAndExternallyManagedObjects(t *testing.T) {
	f := newIngressFixture(t)
	path := ingressTestBase + "/route"
	upstream := ingressTestBackend + "/namespaces/lab/ingresses/route"
	external := `{"apiVersion":"networking.k8s.io/v1","kind":"Ingress","metadata":{"name":"route","namespace":"lab","uid":"ingress-uid","resourceVersion":"7","labels":{"clusterdesk.local/managed-ingress":"true","kustomize.toolkit.fluxcd.io/name":"apps"}},"spec":{"ingressClassName":"traefik","rules":[{"host":"example.test"}]}}`
	f.data[upstream] = external
	in := client.IngressWithdraw{Name: "route", UID: "ingress-uid", Version: "7"}
	f.request("DELETE", path, "alice", in, 409)
	f.data[upstream] = strings.ReplaceAll(external, `,"kustomize.toolkit.fluxcd.io/name":"apps"`, "")
	f.request("DELETE", path, "alice", in, 409) // Copied label without field ownership.
	original := f.data[upstream]
	withManager := func(manager string) string {
		return strings.Replace(original, `"labels":`, `"managedFields":[{"manager":"traefik","subresource":"status","fieldsV1":{"f:status":{}}},{"manager":"`+manager+`","fieldsV1":{"f:spec":{"f:rules":{},"f:ingressClassName":{}}}}],"labels":`, 1)
	}
	f.data[upstream] = withManager("other")
	f.request("DELETE", path, "alice", in, 409)
	f.data[upstream] = withManager("cluster-desk-ingress")
	in.UID = "old"
	f.request("DELETE", path, "alice", in, 409)
	in.UID = "ingress-uid"
	review := f.review("DELETE", path, in)
	in.Token, in.Expires, in.ConfirmName = review.Token, &review.Expires, in.Name
	if applied := f.review("DELETE", path, in); !applied.Applied || len(f.deletions) != 3 {
		t.Fatalf("Expected deletion dry runs and one apply: %+v %v", applied, f.deletions)
	}
	for _, deletion := range f.deletions {
		if !strings.Contains(deletion, `"uid":"ingress-uid"`) || !strings.Contains(deletion, `"resourceVersion":"7"`) {
			t.Fatalf("Missing deletion preconditions: %s", deletion)
		}
	}
	if !strings.Contains(f.deletions[0], `"dryRun":["All"]`) || strings.Contains(f.deletions[2], "dryRun") {
		t.Fatalf("Incorrect deletion dry-run options: %v", f.deletions)
	}
}

func TestIngressRechecksServiceAfterAdmission(t *testing.T) {
	f := newIngressFixture(t)
	in := ingressTestCreate()
	review := f.review("POST", ingressTestBase, in)
	in.Token, in.Expires, in.ConfirmName = review.Token, &review.Expires, in.Name
	f.onDryRun = func() {
		const path = "/api/v1/namespaces/lab/services/web"
		f.data[path] = strings.ReplaceAll(f.data[path], `"uid":"svc"`, `"uid":"replacement"`)
	}
	f.request("POST", ingressTestBase, "alice", in, 409)
	if !slices.Equal(f.writes, []string{"All", "All"}) {
		t.Fatal(f.writes)
	}
}

func TestIngressRejectsForeignEndpoints(t *testing.T) {
	f := newIngressFixture(t)
	const pod = `{"items":[{"metadata":{"namespace":"lab","name":"web","uid":"p","labels":{"app":"web"}},"status":{"podIP":"10.0.0.1","podIPs":[{"ip":"10.0.0.1"}]}}]}`
	const good = `{"items":[{"metadata":{"name":"slice","namespace":"lab","labels":{"kubernetes.io/service-name":"web","endpointslice.kubernetes.io/managed-by":"endpointslice-controller.k8s.io"},"ownerReferences":[{"apiVersion":"v1","kind":"Service","name":"web","uid":"svc","controller":true}]},"endpoints":[{"addresses":["10.0.0.1"],"targetRef":{"kind":"Pod","namespace":"lab","name":"web","uid":"p"}}]}]}`
	f.data["/api/v1/namespaces/lab/pods"] = pod
	f.data[slicePath] = good
	f.review("POST", ingressTestBase, ingressTestCreate())
	for from, to := range map[string]string{"10.0.0.1": "192.0.2.1", `"uid":"svc"`: `"uid":"other"`, `"uid":"p"`: `"uid":"old"`, "endpointslice-controller.k8s.io": "manual", `"Pod","namespace":"lab"`: `"Pod","namespace":"other"`} {
		f.data[slicePath] = strings.ReplaceAll(good, from, to)
		f.request("POST", ingressTestBase, "alice", ingressTestCreate(), 409)
	}
	if len(f.writes) != 1 {
		t.Fatal(f.writes)
	}
}

func TestIngressRejectsReplacedLauncherServiceBeforeReview(t *testing.T) {
	f := newIngressFixture(t)
	in := ingressTestCreate()
	in.ServiceUID = "previous"
	f.request("POST", ingressTestBase, "alice", in, 409)
	if len(f.writes) != 0 {
		t.Fatal("unexpected dry run")
	}
	in.ServiceUID = "svc"
	f.review("POST", ingressTestBase, in)
}

const ingressDeploymentPath = "/apis/apps/v1/namespaces/lab/deployments/site"
const ingressDeploymentJSON = `{"metadata":{"name":"site","namespace":"lab","uid":"dep","resourceVersion":"8"},"spec":{"selector":{"matchLabels":{"app":"web"}},"template":{"metadata":{"labels":{"app":"web","tier":"frontend"}}}}}`

func workloadIngressCreate() client.IngressCreate {
	in := ingressTestCreate()
	in.ServiceUID, in.ServiceVersion = "svc", "4"
	in.DeploymentName, in.DeploymentUID = "site", "dep"
	return in
}

func TestIngressWorkloadBinding(t *testing.T) {
	f := newIngressFixture(t)
	f.data[ingressDeploymentPath] = ingressDeploymentJSON
	in := workloadIngressCreate()
	review := f.review("POST", ingressTestBase, in)
	in.Token, in.Expires, in.ConfirmName = review.Token, &review.Expires, in.Name
	detached := in
	detached.DeploymentName, detached.DeploymentUID, detached.ServiceVersion = "", "", ""
	f.request("POST", ingressTestBase, "alice", detached, 409)
	f.data[ingressDeploymentPath] = strings.Replace(ingressDeploymentJSON, `"resourceVersion":"8"`, `"resourceVersion":"9"`, 1)
	f.request("POST", ingressTestBase, "alice", in, 409)
	f.data[ingressDeploymentPath] = ingressDeploymentJSON
	f.onDryRun = func() {
		f.data[ingressDeploymentPath] = strings.Replace(ingressDeploymentJSON, `"uid":"dep"`, `"uid":"new"`, 1)
	}
	f.request("POST", ingressTestBase, "alice", in, 409)
	if !slices.Equal(f.writes, []string{"All", "All"}) {
		t.Fatalf("stale workload must never be applied: %v", f.writes)
	}
	f.data[ingressDeploymentPath], f.onDryRun = ingressDeploymentJSON, nil
	if !f.review("POST", ingressTestBase, in).Applied {
		t.Fatal("unchanged workload should be applied")
	}
}

func TestIngressWorkloadRejectsStaleReview(t *testing.T) {
	f := newIngressFixture(t)
	in := workloadIngressCreate()
	for _, field := range []*string{&in.ServiceUID, &in.ServiceVersion, &in.DeploymentName, &in.DeploymentUID} {
		value := *field
		*field = ""
		f.request("POST", ingressTestBase, "alice", in, 400)
		*field = value
	}
	if len(f.reads) != 0 {
		t.Fatal("incomplete binding reached Kubernetes")
	}
	f.data[ingressDeploymentPath] = ingressDeploymentJSON
	for _, field := range []*string{&in.ServiceUID, &in.ServiceVersion, &in.DeploymentUID} {
		value := *field
		*field = "stale"
		f.request("POST", ingressTestBase, "alice", in, 409)
		*field = value
	}
	f.denied = ingressDeploymentPath
	f.request("POST", ingressTestBase, "alice", in, 403)
	f.denied = ""
	for _, change := range []struct{ from, to string }{
		{`"namespace":"lab"`, `"namespace":"other"`},
		{`"name":"site"`, `"name":"other"`},
		{`"uid":"dep"`, `"uid":"dep","labels":{"kustomize.toolkit.fluxcd.io/name":"apps"}`},
		{`"uid":"dep"`, `"uid":"dep","annotations":{"helm.cattle.io/chart":"apps"}`},
		{`"uid":"dep"`, `"uid":"dep","ownerReferences":[{"kind":"Other","name":"owner"}]`},
		{`"matchLabels":{"app":"web"}`, `"matchLabels":{"app":"other"}`},
		{`"app":"web"`, `"app":"other"`}, // Only the Service selector now disagrees.
	} {
		f.data[ingressDeploymentPath] = strings.ReplaceAll(ingressDeploymentJSON, change.from, change.to)
		f.request("POST", ingressTestBase, "alice", in, 409)
	}
	if len(f.writes) != 0 {
		t.Fatalf("unexpected dry run: %v", f.writes)
	}
}
