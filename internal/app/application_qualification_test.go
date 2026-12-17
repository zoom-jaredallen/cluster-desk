package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const fixtureInstaller = "docker.io/rancher/klipper-helm@sha256:e2289066485f0bd74730401d3fbd91f6918c5e5bd100943aa743b6f39dfc3019"

func stageQualification(t *testing.T, s *Server, p preparedApplication, in client.ApplicationIntent, archive []byte, snapshot installationSnapshot, renderer string, fluxInstaller ...string) string {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s.ApplicationQualificationKey = hex.EncodeToString(pub)
	q := installationQualification{Format: qualificationFormat, Grant: p.grant, RootDigest: p.source.RootDigest, RootRevision: p.source.RootRevision, Release: in.Name, Archive: p.archiveDigest, Values: "sha256:" + deskDigest(p.values), Installer: fixtureInstaller, Snapshot: snapshot, Renderer: renderer}
	if len(fluxInstaller) == 1 {
		q.Format = fluxQualificationFormat
		q.Installer = fluxInstaller[0]
	}
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	stem := filepath.Join(s.ApplicationPolicyDir, applicationStem(p.grant.Cluster, p.grant.Namespace, in))
	for suffix, data := range map[string][]byte{".qualification.json": b, ".qualification.sig": ed25519.Sign(key, b), ".tgz": archive} {
		if err := os.WriteFile(stem+suffix, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return stem
}

func TestInstallationQualification(t *testing.T) {
	f := applicationFixture(t)
	archive := []byte("reviewed bytes")
	s := &Server{ApplicationPolicyDir: t.TempDir()}
	_, source, _ := f.Resolve(context.Background(), catalog.ApplicationIdentity{Digest: f.in.Package.Digest})
	p := preparedApplication{source: source, grant: f.grant, archiveDigest: "sha256:" + deskDigest(archive), values: []byte("{}"), render: f.render}
	snapshot := installationSnapshot{Kubernetes: "v1.37.3+k3s1", Capabilities: "sha256:" + strings.Repeat("a", 64)}
	check := func(want bool) {
		t.Helper()
		got, _, err := s.qualifiedInput(p, f.in, snapshot)
		if (err == nil) != want || want && (got.image != fixtureInstaller || string(got.archive) != string(archive)) {
			t.Fatalf("expected approval %t, error %v", want, err)
		}
	}
	check(false)
	stem := stageQualification(t, s, p, f.in, archive, snapshot, "sha256:"+strings.Repeat("f", 64))
	check(true)
	for _, field := range []string{"version", "capabilities", "source", "policy", "placement", "values", "render", "release", "signer", "archive", "signature", "missing", "flux"} {
		t.Run(field, func(t *testing.T) {
			prior, req, snap, key := p, f.in, snapshot, s.ApplicationQualificationKey
			defer func() { p, f.in, snapshot, s.ApplicationQualificationKey = prior, req, snap, key }()
			stageQualification(t, s, p, f.in, archive, snapshot, "sha256:"+strings.Repeat("f", 64))
			var err error
			switch field {
			case "version":
				snapshot.Kubernetes = "v1.37.4+k3s1"
			case "capabilities":
				snapshot.Capabilities += "x"
			case "source":
				p.source.RootRevision++
			case "placement":
				p.grant.Placement = &applicationPlacement{Architecture: "amd64", TaintKey: "lab.example/worker", TaintValue: "media"}
			case "policy":
				p.grant.NamespaceUID = "other"
			case "values":
				p.values = []byte("null")
			case "render":
				p.render = []byte("stale")
			case "release":
				f.in.Name = "another"
			case "signer":
				s.ApplicationQualificationKey = strings.Repeat("f", 64)
			case "archive":
				err = os.WriteFile(stem+".tgz", []byte("other"), 0600)
			case "signature":
				err = os.WriteFile(stem+".qualification.sig", []byte("bad"), 0600)
			case "missing":
				err = os.Remove(stem + ".qualification.json")
			case "flux":
				p.grant.Reconciler = "flux"
				stageQualification(t, s, p, f.in, archive, snapshot, "sha256:"+strings.Repeat("f", 64))
			}
			if err != nil {
				t.Fatal(err)
			}
			check(false)
		})
	}
}

func TestApplicationAdmission(t *testing.T) {
	f := applicationFixture(t)
	fp, err := runtimeFingerprints(f.render)
	if err != nil {
		t.Fatal(err)
	}
	rec := newApplicationRecord(applicationScope{Namespace: "media"}, client.ApplicationConfirmation{Intent: f.in})
	rec.Fingerprints = fp
	spec := map[string]any{"driver": "secret"}
	rec.SpecDigest = a.Digest(spec)
	for _, mode := range []string{"accepted", "flux", "flux-override", "denied", "image", "annotation", "override", "wrong-name", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			rec := rec
			if strings.HasPrefix(mode, "flux") {
				rec.Flux = &fluxProfile{}
			}
			count := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Query().Get("dryRun") != "All" || r.URL.Query().Get("fieldValidation") != "Strict" || !strings.Contains(r.URL.Path, "/namespaces/media/") {
					t.Error("unscoped or persistent request")
				}
				count++
				var obj u.Unstructured
				if json.NewDecoder(r.Body).Decode(&obj) != nil {
					t.Error("decode")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if obj.GetKind() == "Deployment" {
					switch mode {
					case "denied":
						w.WriteHeader(403)
						fmt.Fprint(w, `{"kind":"Status","reason":"Forbidden","code":403}`)
						return
					case "unavailable":
						w.WriteHeader(500)
						return
					case "image":
						_ = u.SetNestedField(obj.Object, []any{}, "spec", "template", "spec", "containers")
					case "annotation":
						obj.SetAnnotations(map[string]string{"inject": "true"})
					case "wrong-name":
						obj.SetName("other")
					}
				}
				if obj.GetKind() == "HelmRelease" && !strings.HasSuffix(r.URL.Path, "/helmreleases") {
					t.Error("wrong controller")
				}
				if obj.GetKind() == "HelmChart" && mode == "override" || obj.GetKind() == "HelmRelease" && mode == "flux-override" {
					_ = u.SetNestedField(obj.Object, "other", "spec", "valuesContent")
				}
				w.WriteHeader(201)
				_ = json.NewEncoder(w).Encode(&obj)
			}))
			defer srv.Close()
			err := admitApplication(t.Context(), kube.NewClients(srv.URL, srv.Client()), rec, spec, f.render)
			accepted := mode == "accepted" || mode == "flux"
			if accepted && (err != nil || count != 4) || !accepted && err == nil {
				t.Fatalf("%s count %d: %v", mode, count, err)
			}
		})
	}
}

func TestQualifiedInstallationRechecksBeforeWriting(t *testing.T) {
	f := applicationFixture(t)
	archive := []byte("isolated")
	f.pkg.Lock.ArchiveDigest = "sha256:" + deskDigest(archive)
	f.pkg.Template.Spec.Distribution.ArchiveDigest = f.pkg.Lock.ArchiveDigest
	dir := t.TempDir()
	f.approve(t, dir)
	var calls, writes, dry atomic.Int32
	var stale, deny atomic.Bool
	base := plannerUpstream(t, &plannerFlags{}, &calls, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","reason":"NotFound","code":404}`)
	})
	defer base.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/custom.metrics.k8s.io/v1beta1":
			fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"custom.metrics.k8s.io/v1beta1","resources":[{"kind":"MetricValueList"}]}`)
			return
		case "/api", "/apis":
			freshness := "Current"
			if stale.Load() {
				freshness = "Stale"
			}
			items := `{"metadata":{},"versions":[{"version":"v1","freshness":"Current","resources":[{"responseKind":{"kind":"Service"}}]}]}`
			if r.URL.Path == "/apis" {
				items = fmt.Sprintf(`{"metadata":{"name":"custom.metrics.k8s.io"},"versions":[{"version":"v1beta1","freshness":"Current"}]},{"metadata":{"name":"apps"},"versions":[{"version":"v1","freshness":%q,"resources":[{"responseKind":{"kind":"Deployment"}}]}]},{"metadata":{"name":"helm.cattle.io"},"versions":[{"version":"v1","freshness":"Current","resources":[{"responseKind":{"kind":"HelmChart"}}]}]}`, freshness)
			}
			fmt.Fprintf(w, `{"kind":"APIGroupDiscoveryList","apiVersion":"apidiscovery.k8s.io/v2","items":[%s]}`, items)
			return
		}
		if r.Method != "POST" || strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews") {
			base.Config.Handler.ServeHTTP(w, r)
			return
		}
		var obj u.Unstructured
		if json.NewDecoder(r.Body).Decode(&obj) != nil {
			t.Error("invalid input")
			return
		}
		if r.URL.Query().Get("dryRun") == "All" {
			dry.Add(1)
			if deny.Load() && obj.GetKind() == "Service" {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"kind":"Status","code":403,"reason":"Forbidden"}`)
				return
			}
		} else {
			if obj.GetKind() != "HelmChart" {
				t.Error("direct write")
			}
			writes.Add(1)
			obj.SetUID("owner")
		}
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(&obj)
	}))
	defer up.Close()
	desk, activity, err := OpenDesk(filepath.Join(dir, "journal"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	s := &Server{ClusterName: "fixture", Mode: "local", Writes: true, Cluster: &kube.Connection{Base: up.URL}, ApplicationPolicyDir: dir, Desk: desk, Activity: activity}
	k := kube.NewClients(up.URL, up.Client())
	p, err := s.prepareApplication(t.Context(), k, f, "media", f.in)
	if err != nil || p.assessment.State != "eligible" {
		t.Fatal(err, p.assessment.Blockers)
	}
	snapshot, err := installationCapabilities(t.Context(), k)
	if err != nil {
		t.Fatal(err)
	}
	stem := stageQualification(t, s, p, f.in, archive, snapshot, "sha256:"+strings.Repeat("f", 64))
	e := installationEngine{server: s, resolver: f}
	call := func(body any, confirm bool, want int, dst any) {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/", bytes.NewReader(data))
		r.SetPathValue("ns", "media")
		w := httptest.NewRecorder()
		if err := e.change(confirm)(w, r, up.Client()); err != nil {
			fail(w, err)
		}
		if w.Code != want || dst != nil && json.Unmarshal(w.Body.Bytes(), dst) != nil {
			t.Fatalf("wanted %d got %d: %s", want, w.Code, w.Body.String())
		}
	}
	request := client.ApplicationReviewRequest{Intent: f.in, PlanDigest: p.assessment.PlanDigest}
	var review client.ApplicationReview
	call(request, false, 200, &review)
	if dry.Load() != 4 || writes.Load() != 0 {
		t.Fatal("review must only preflight the full inventory")
	}
	in := client.ApplicationConfirmation{Intent: f.in, ConfirmationName: f.in.Name, PlanDigest: request.PlanDigest, ReviewToken: review.ReviewToken, IdempotencyKey: deskID()}
	stale.Store(true)
	call(in, true, 503, nil)
	stale.Store(false)
	if err := os.WriteFile(stem+".tgz", []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	call(in, true, 409, nil)
	if err := os.WriteFile(stem+".tgz", archive, 0600); err != nil {
		t.Fatal(err)
	}
	deny.Store(true)
	call(in, true, 403, nil)
	deny.Store(false)
	if writes.Load() != 0 {
		t.Fatal("dispatch after failed recheck")
	}
	var op client.ApplicationOperation
	call(in, true, 202, &op)
	s.ApplicationQualificationKey = ""
	call(in, true, 202, nil)
	if op.UID != "owner" || writes.Load() != 1 {
		t.Fatal("operation was not idempotent")
	}
}

func TestPreviewNeedsLocalQualification(t *testing.T) {
	f := applicationFixture(t)
	_, source, _ := f.Resolve(t.Context(), catalog.ApplicationIdentity{Digest: f.in.Package.Digest})
	previous := []byte("original")
	next := []byte("new")
	s := &Server{ApplicationPolicyDir: t.TempDir()}
	p := preparedApplication{source: source, grant: f.grant, archiveDigest: "sha256:" + deskDigest(previous), values: []byte("{}"), render: f.render}
	snap := installationSnapshot{Kubernetes: "v1.37.3+k3s1", Capabilities: "sha256:" + strings.Repeat("a", 64)}
	stageQualification(t, s, p, f.in, previous, snap, "sha256:"+strings.Repeat("f", 64))
	p.previous = &preparedApplication{source: p.source, grant: p.grant, archiveDigest: p.archiveDigest, render: p.render}
	p.source = catalog.ApplicationSource{RootRevision: 2, RootDigest: "new", Signer: "preview", Equivalent: &catalog.Equivalent{Archive: next, Values: "sha256:" + deskDigest(p.values), Render: f.render}}
	p.archiveDigest = "sha256:" + deskDigest(next)
	in := f.in
	in.Package.Digest = "new-pin"
	p.grant.Pin = in.Package
	p.grant.Signer = "preview"
	if _, _, err := s.qualifiedInput(p, in, snap); err == nil {
		t.Fatal("missing opt-in")
	}
	s.PreviewEquivalent = true
	got, _, err := s.qualifiedInput(p, in, snap)
	if err != nil || !bytes.Equal(got.archive, next) {
		t.Fatal("missing equivalent approval", err)
	}
	p.values = []byte("changed")
	if _, _, err := s.qualifiedInput(p, in, snap); err == nil {
		t.Fatal("values changed")
	}
	p.values = []byte("{}")
	snap.Kubernetes += "different"
	if _, _, err := s.qualifiedInput(p, in, snap); err == nil {
		t.Fatal("capabilities changed")
	}
}
