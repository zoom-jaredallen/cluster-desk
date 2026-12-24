package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

const (
	deliveryFixtureURL    = "/api/v1/namespaces/lab/delivery/Kustomization/app"
	deliveryFixtureAPI    = "/apis/kustomize.toolkit.fluxcd.io/v1"
	deliveryFixtureTarget = deliveryFixtureAPI + "/namespaces/lab/kustomizations/app"
	deliveryFixtureObject = `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"namespace":"lab","name":"app","uid":"app-uid","resourceVersion":"41","generation":3,"annotations":{"custom.example/safe":"keep"}},"spec":{"sourceRef":{"kind":"GitRepository","name":"main"},"path":"private-manifest-path","unknown":"keep"},"status":{"observedGeneration":3,"lastAppliedRevision":"main@sha1:1111","lastAttemptedRevision":"main@sha1:2222","conditions":[{"type":"Ready","status":"False","observedGeneration":3,"reason":"BuildFailed","message":"private-controller-message"}]}}`
)

type deliveryFixture struct {
	mu           sync.Mutex
	target       string
	remoteHelm   bool
	patches      []string
	stamps       []string
	reads        []string
	bearers      []string
	denyPatch    bool
	partial      bool
	mutateDryRun bool
	server       *Server
	handler      http.Handler
}

func newDeliveryFixture(t *testing.T) *deliveryFixture {
	t.Helper()
	f := &deliveryFixture{target: deliveryFixtureObject}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		f.bearers = append(f.bearers, r.Header.Get("Authorization"))
		if r.Method == http.MethodGet {
			f.reads = append(f.reads, r.URL.Path)
		}
		switch r.URL.Path {
		case deliveryFixtureAPI + "/namespaces/lab/kustomizations":
			if r.URL.Query().Get("limit") == "" {
				t.Error("inventory read needs a page limit")
			}
			next := ""
			if f.partial {
				if r.URL.Query().Get("continue") != "" {
					w.WriteHeader(410)
					fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","code":410,"message":"private-upstream-error"}`)
					return
				}
				next = "fixture-next-page"
			}
			fmt.Fprintf(w, `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"KustomizationList","metadata":{"continue":%q},"items":[%s]}`, next, f.target)
		case "/apis/helm.toolkit.fluxcd.io/v2/namespaces/lab/helmreleases":
			w.WriteHeader(403)
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","code":403,"message":"private-upstream-error"}`)
		case "/apis/source.toolkit.fluxcd.io/v1/namespaces/lab/gitrepositories/main":
			fmt.Fprint(w, `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"GitRepository","metadata":{"namespace":"lab","name":"main","uid":"source-uid","resourceVersion":"58","generation":1},"spec":{"url":"https://private@example.test/repo"},"status":{"observedGeneration":1,"artifact":{"revision":"main@sha1:3333"},"conditions":[{"type":"Ready","status":"True","observedGeneration":1,"reason":"Succeeded"}]}}`)
		case "/apis/helm.toolkit.fluxcd.io/v2/namespaces/lab/helmreleases/shop":
			if f.remoteHelm {
				fmt.Fprint(w, strings.Replace(deliveryHelmFixture, `"spec":{`, `"spec":{"kubeConfig":{"secretRef":{"name":"private-controller-message"}},`, 1))
				return
			}
			fmt.Fprint(w, deliveryHelmFixture)
		case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			fmt.Fprintf(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":%t}}`, !f.denyPatch)
		case deliveryFixtureTarget:
			if r.Method == http.MethodGet {
				fmt.Fprint(w, f.target)
				return
			}
			if r.Method != http.MethodPatch || r.Header.Get("Content-Type") != "application/json-patch+json" {
				t.Errorf("unexpected mutation: %s", r.Method)
				w.WriteHeader(500)
				return
			}
			var patch []struct{ Op, Path, Value string }
			if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
				t.Error(err)
			}
			if len(patch) != 3 || patch[0].Op != "test" || patch[0].Path != "/metadata/uid" || patch[0].Value != "app-uid" ||
				patch[1].Op != "test" || patch[1].Path != "/metadata/resourceVersion" || patch[1].Value != "41" ||
				patch[2].Op != "add" || patch[2].Path != "/metadata/annotations/reconcile.fluxcd.io~1requestedAt" {
				t.Errorf("unexpected JSON patch: %+v", patch)
				w.WriteHeader(500)
				return
			}
			stamp := patch[2].Value
			if _, err := time.Parse(time.RFC3339Nano, stamp); err != nil {
				t.Error("missing valid reconcile timestamp")
			}
			f.patches = append(f.patches, r.URL.Query().Get("dryRun"))
			f.stamps = append(f.stamps, stamp)
			result := strings.Replace(f.target, `"custom.example/safe":"keep"`, `"custom.example/safe":"keep","reconcile.fluxcd.io/requestedAt":"`+stamp+`"`, 1)
			if r.URL.Query().Get("dryRun") == "" {
				f.target = result
			} else if f.mutateDryRun {
				result = strings.Replace(result, `"unknown":"keep"`, `"unknown":"mutated"`, 1)
			}
			fmt.Fprint(w, result)
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","code":404,"message":"private-upstream-error"}`)
		}
	}))
	t.Cleanup(backend.Close)
	f.server = &Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: backend.URL, Transport: backend.Client().Transport}}
	f.handler = f.server.Handler()
	return f
}

func (f *deliveryFixture) request(t *testing.T, method, path, bearer, body string, status int) string {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "localhost"
	r.Header.Set("X-ClusterDesk-Request", "1")
	r.Header.Set("Authorization", "Bearer "+bearer)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, r)
	f.mu.Lock()
	defer f.mu.Unlock()
	if rec.Code != status {
		t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
	}
	for _, private := range []string{"private-controller-message", "private-manifest-path", "private-upstream-error", "private@example.test"} {
		if strings.Contains(rec.Body.String(), private) {
			t.Fatalf("response leaked %s", private)
		}
	}
	return rec.Body.String()
}

const deliveryHelmFixture = `{"apiVersion":"helm.toolkit.fluxcd.io/v2","kind":"HelmRelease","metadata":{"namespace":"lab","name":"shop","uid":"shop-uid","resourceVersion":"8","generation":5},"spec":{"targetNamespace":"storefront","values":{"private":"private-controller-message"},"chart":{"spec":{"version":">=1.3.0 <2.0.0","sourceRef":{"kind":"HelmRepository","name":"charts","namespace":"sources"}}},"driftDetection":{"mode":"warn"},"install":{"remediation":{"retries":-1}},"upgrade":{"remediation":{"retries":2,"strategy":"rollback","remediateLastFailure":true}}},"status":{"observedGeneration":5,"lastAttemptedRevision":"1.4.1","failures":3,"installFailures":0,"upgradeFailures":3,"conditions":[{"type":"Ready","status":"False","observedGeneration":5,"reason":"UpgradeFailed"}],"history":[{"version":9,"chartVersion":"1.4.1","status":"failed","action":"upgrade"},{"version":8,"chartVersion":"1.3.9","status":"deployed","action":"install"}]}}`

func TestDeliveryInventorySeparatesKindsAndDetailProjectsRevisions(t *testing.T) {
	f := newDeliveryFixture(t)
	raw := f.request(t, "GET", "/api/v1/delivery?namespace=lab", "alice", "", 200)
	for _, expected := range []string{`"kind":"Kustomization","state":"available"`, `"kind":"HelmRelease","state":"denied"`, `"kind":"GitRepository","state":"missing"`, `"reason":"BuildFailed"`} {
		if !strings.Contains(raw, expected) {
			t.Fatalf("inventory omitted %s: %s", expected, raw)
		}
	}
	raw = f.request(t, "GET", deliveryFixtureURL, "alice", "", 200)
	for _, expected := range []string{`"desired":"main@sha1:3333"`, `"attempted":"main@sha1:2222"`, `"applied":"main@sha1:1111"`, `"uid":"source-uid"`, `"requestState":"none"`} {
		if !strings.Contains(raw, expected) {
			t.Fatalf("detail omitted %s: %s", expected, raw)
		}
	}
	f.request(t, "GET", deliveryFixtureURL+"?uid=old-uid", "alice", "", 409)
	before := len(f.reads)
	f.request(t, "GET", "/api/v1/namespaces/lab/delivery/Secret/app", "alice", "", 400)
	if len(f.reads) != before {
		t.Fatal("an unsupported kind touched Kubernetes")
	}
}

func TestDeliveryReconcileBindsReviewToCallerAndLiveRevision(t *testing.T) {
	t.Setenv("CLUSTERDESK_FLUX_RECONCILE", "true")
	f := newDeliveryFixture(t)
	f.server.Mode = "cluster"
	const body = `{"uid":"app-uid","resourceVersion":"41"}`
	path := deliveryFixtureURL + "/reconcile"
	var review struct {
		Token, RequestedAt string
		Expires            int
	}
	if err := json.Unmarshal([]byte(f.request(t, "POST", path, "alice", body, 200)), &review); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.patches, []string{"All"}) {
		t.Fatalf("review must only dry-run: %v", f.patches)
	}
	confirm := fmt.Sprintf(`{"uid":"app-uid","resourceVersion":"41","confirm":{"name":"app","token":%q,"expires":%d,"requestedAt":%q}}`,
		review.Token, review.Expires, review.RequestedAt)
	f.request(t, "POST", path, "bob", confirm, 409)
	f.target = strings.Replace(deliveryFixtureObject, `"resourceVersion":"41"`, `"resourceVersion":"42"`, 1)
	f.request(t, "POST", path, "alice", confirm, 409)
	f.target = deliveryFixtureObject
	f.request(t, "POST", path, "alice", confirm, 202)
	if !slices.Equal(f.patches, []string{"All", "All", ""}) || !slices.Equal(f.stamps, []string{review.RequestedAt, review.RequestedAt, review.RequestedAt}) {
		t.Fatalf("reconcile did not apply the reviewed annotation: %v %v", f.patches, f.stamps)
	}
	if !slices.Contains(f.bearers, "Bearer alice") || slices.Contains(f.bearers, "Bearer bob") {
		t.Fatal("direct caller credentials or actor binding were not enforced")
	}
	pending := f.request(t, "GET", deliveryFixtureURL, "alice", "", 200)
	if !strings.Contains(pending, `"requestState":"pending"`) {
		t.Fatalf("request should be pending: %s", pending)
	}
	f.target = strings.Replace(f.target, `"observedGeneration":3`, `"lastHandledReconcileAt":"`+review.RequestedAt+`","observedGeneration":3`, 1)
	handled := f.request(t, "GET", deliveryFixtureURL, "alice", "", 200)
	if !strings.Contains(handled, `"requestState":"handled"`) || !strings.Contains(handled, `"health":"failed"`) {
		t.Fatalf("handled request did not preserve the failure: %s", handled)
	}
}

func TestDeliveryPartialPageAndHelmStatusShowWhatWasObserved(t *testing.T) {
	f := newDeliveryFixture(t)
	f.partial = true
	raw := f.request(t, "GET", "/api/v1/delivery?namespace=lab", "alice", "", 200)
	if !strings.Contains(raw, `"kind":"Kustomization","state":"partial"`) || !strings.Contains(raw, `"uid":"app-uid"`) {
		t.Fatalf("partial data were lost: %s", raw)
	}
	raw = f.request(t, "GET", "/api/v1/namespaces/lab/delivery/HelmRelease/shop", "alice", "", 200)
	for _, expected := range []string{
		`"desired":">=1.3.0 <2.0.0"`, `"attempted":"1.4.1"`, `"applied":"1.3.9"`,
		`"upgradeFailures":3`, `"installFailures":0`, `"installRetries":-1`,
		`"upgradeRetries":2`, `"upgradeRemediation":"rollback"`, `"driftMode":"warn"`,
		`"sourceState":"missing"`, `"targetNamespace":"storefront"`, `"reason":"UpgradeFailed"`,
	} {
		if !strings.Contains(raw, strings.ReplaceAll(strings.ReplaceAll(expected, ">", "\\u003e"), "<", "\\u003c")) {
			t.Fatalf("missing %s: %s", expected, raw)
		}
	}
	for _, path := range f.reads {
		if strings.Contains(path, "/secrets") {
			t.Fatal("Helm history read Secrets")
		}
	}
}

func TestDeliveryReconcileRejectsIneligibleTarget(t *testing.T) {
	for _, tt := range []struct {
		name, before, after string
	}{
		{"remote", `"spec":{`, `"spec":{"kubeConfig":{"secretRef":{"name":"private-remote"}},`},
		{"pending", `"annotations":{`, `"annotations":{"reconcile.fluxcd.io/requestedAt":"pending","reconcile.fluxcd.io/forceAt":"pending",`},
		{"protected-label", `"annotations":`, `"labels":{"clusterdesk.local/protected":""},"annotations":`},
		{"protected-annotation", `"custom.example/safe":"keep"`, `"clusterdesk.local/protected":"false"`},
		{"terminating", `"annotations":`, `"deletionTimestamp":"2026-01-01T00:00:00Z","annotations":`},
		{"suspended", `"spec":{`, `"spec":{"suspend":true,`},
		{"stale", `"generation":3`, `"generation":4`},
		{"replaced", `"uid":"app-uid"`, `"uid":"new-uid"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CLUSTERDESK_FLUX_RECONCILE", "true")
			f := newDeliveryFixture(t)
			f.target = strings.Replace(deliveryFixtureObject, tt.before, tt.after, 1)
			f.request(t, "POST", deliveryFixtureURL+"/reconcile", "alice", `{"uid":"app-uid","resourceVersion":"41"}`, 409)
			if len(f.patches) > 0 {
				t.Fatalf("ineligible target reached the patch API: %v", f.patches)
			}
		})
	}
}

func TestDeliveryReconcileRequiresOptInAndCallerPatchAccess(t *testing.T) {
	const body = `{"uid":"app-uid","resourceVersion":"41"}`
	path := deliveryFixtureURL + "/reconcile"
	f := newDeliveryFixture(t)
	t.Setenv("CLUSTERDESK_FLUX_RECONCILE", "false")
	f.request(t, "POST", path, "alice", body, 403)
	if len(f.bearers) != 0 {
		t.Fatal("disabled reconcile touched Kubernetes")
	}
	t.Setenv("CLUSTERDESK_FLUX_RECONCILE", "true")
	f.denyPatch = true
	f.request(t, "POST", path, "alice", body, 403)
	if len(f.patches) > 0 || len(f.reads) > 0 {
		t.Fatalf("a caller without patch rights reached the target: %v %v", f.patches, f.reads)
	}
	f.denyPatch = false
	f.mutateDryRun = true
	f.request(t, "POST", path, "alice", body, 409)
	if !slices.Equal(f.patches, []string{"All"}) {
		t.Fatalf("an unexpected admission mutation was not stopped: %v", f.patches)
	}
}

func TestDeliveryScopesReadsAndWritesAcrossSessionModes(t *testing.T) {
	t.Setenv("CLUSTERDESK_FLUX_RECONCILE", "true")
	f := newDeliveryFixture(t)
	s := f.server
	s.Managed = &Managed{namespaces: []string{"lab"}}
	mux := http.NewServeMux()
	s.registerDelivery(func(pattern string, _ bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, s.Cluster.Client("")); err != nil {
				fail(w, err)
			}
		})
	})
	const body = `{"uid":"app-uid","resourceVersion":"41"}`
	for _, c := range []struct {
		mode, role, method, path string
	}{
		{"managed", "administrator", "GET", "/api/v1/delivery?namespace=outside"},
		{"managed", "administrator", "GET", strings.Replace(deliveryFixtureURL, "/lab/", "/outside/", 1)},
		{"managed", "administrator", "POST", strings.Replace(deliveryFixtureURL, "/lab/", "/outside/", 1) + "/reconcile"},
		{"managed", "operator", "POST", deliveryFixtureURL + "/reconcile"},
		{"managed", "viewer", "POST", deliveryFixtureURL + "/reconcile"},
		{"proxy-viewer", "viewer", "GET", "/api/v1/delivery?namespace=lab"},
		{"proxy-viewer", "viewer", "GET", deliveryFixtureURL},
	} {
		s.Mode = c.mode
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(body))
		ctx := context.WithValue(r.Context(), principalKey{}, principal{actor: "fixture", role: c.role})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(ctx))
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s %s %s %s got %d: %s", c.mode, c.role, c.method, c.path, w.Code, w.Body.String())
		}
	}
	if len(f.bearers) != 0 {
		t.Fatal("a session outside its scope reached Kubernetes")
	}
}

func TestRemoteHelmIsDiagnosticOnly(t *testing.T) {
	t.Setenv("CLUSTERDESK_FLUX_RECONCILE", "true")
	f := newDeliveryFixture(t)
	f.remoteHelm = true
	const path = "/api/v1/namespaces/lab/delivery/HelmRelease/shop"
	got := f.request(t, "GET", path, "alice", "", 200)
	if !strings.Contains(got, `"remote":true`) || !strings.Contains(got, `"reconcileAllowed":false`) {
		t.Fatal("expected read-only remote diagnostic")
	}
	f.request(t, "POST", path+"/reconcile", "alice", `{"uid":"shop-uid","resourceVersion":"8"}`, 409)
}

func TestDeliveryKindInventory(t *testing.T) {
	f := newDeliveryFixture(t)
	s := f.server
	s.Mode = "managed"
	s.Managed = &Managed{namespaces: []string{"lab", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}}
	read := func(query string, wantStatus, wantReads int) string {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/delivery"+query, nil)
		w := httptest.NewRecorder()
		before := len(f.reads)
		if err := s.deliveryInventory(w, r, s.Cluster.Client("")); err != nil {
			fail(w, err)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if w.Code != wantStatus || len(f.reads)-before != wantReads {
			t.Fatalf("%s: HTTP %d, %d LISTs, want %d and %d", query, w.Code, len(f.reads)-before, wantStatus, wantReads)
		}
		return w.Body.String()
	}
	read("", 200, 60)
	raw := read("?kind=Kustomization", 200, 10)
	if !strings.Contains(raw, `"kinds":[{"kind":"Kustomization","state":"partial"}]`) || !strings.Contains(raw, "managed-namespaces") || !strings.Contains(raw, "BuildFailed") {
		t.Fatal(raw)
	}
	for _, path := range f.reads[60:] {
		if !strings.HasSuffix(path, "/kustomizations") {
			t.Fatal(path)
		}
	}
	if raw := read("?namespace=lab&kind=HelmRelease", 200, 1); !strings.Contains(raw, `"state":"denied"`) {
		t.Fatal(raw)
	}
	for _, query := range []string{"?kind=Secret", "?kind=", "?kind=HelmChart&kind=HelmRelease", "?namespace=lab&namespace=outside&kind=HelmChart", "?namespace=../invalid&kind=HelmRelease"} {
		read(query, 400, 0)
	}
	read("?namespace=outside&kind=HelmRelease", 403, 0)
}
