package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// The signed package comparison is tested in internal/catalog. This fixture
// isolates the handoff from a real observed release to the comparison reader.
type observedFixture struct{ privateFixture }

func (f observedFixture) UpdatePlan(_ context.Context, op client.ApplicationOperation) (client.ApplicationUpdatePlan, error) {
	return client.ApplicationUpdatePlan{Operation: op, Blockers: []string{"Isolated fixture"}}, nil
}

// Exercise the server qualification and admission path with test-only trust.
// The dedicated project Pi harness owns the
// namespace, its two empty PVCs, the private proxy and UID-guarded teardown.
func TestIsolatedApplicationInstall(t *testing.T) {
	ns := os.Getenv("DESK_PLAN_TEST_NAMESPACE")
	socket := os.Getenv("DESK_PLAN_TEST_SOCKET")
	uid := os.Getenv("DESK_INSTALL_TEST_UID")
	if uid == "" || !strings.HasPrefix(ns, "cd-mkt-check-") || !kube.Label(ns) || socket == "" {
		t.Skip("requires an isolated, disposable installer fixture")
	}
	archive, err := os.ReadFile(filepath.Join(filepath.Dir(socket), "chart.tgz"))
	f := applicationFixture(t)
	expected := "13403bf87bf2e8fed4e637e63170c1145714af70ec8057252b5686ad83f6a8f4"
	healthPath := "http:test-jellyfin:service/proxy/health"
	profile := os.Getenv("DESK_INSTALL_TEST_PROFILE")
	if profile != "" {
		var pin string
		switch profile {
		case "jellyfin":
			pin = "98636bc8c23440983685f523918b8e13160d4e8c08c3470cf2980cca99ca4c73"
		case "stirling-pdf":
			pin = "ffb44c2ada3089930454d2aef8c49dac8b9c0850d3e29b355ae6a081602cb73a"
			expected = "6d406530045fb183c1201a54085c990fc536d4d4e77195203996f752321a30f3"
			delete(f.in.Answers, "media")
			delete(f.grant.ClaimUIDs, "media")
			healthPath = "http:test-stirling-pdf-chart:http/proxy/api/v1/info/status"
		case "plex":
			pin = "f8da000d06f848c0d11b836012f86bfaf8cb93802a9b934ac565fc61c8c48f75"
			expected = "f99efe99f6df9a1885a725d964a4c1ddd825ce569f005484dc9c76b815881436"
			healthPath = "http:test-plex-media-server:pms/proxy/identity"
		default:
			t.Fatal("unknown test application")
		}
		raw, e := os.ReadFile(filepath.Join(filepath.Dir(socket), "package.json"))
		f.pkg = catalog.VerifiedApplication{}
		if e != nil || deskDigest(raw) != pin || a.Decode(raw, &f.pkg) != nil {
			t.Fatal("unexpected candidate input")
		}
		f.in.Package.Id = profile
		f.in.Package.Version = f.pkg.Template.Metadata.Version
		f.in.Package.Digest = "sha256:" + pin
		f.grant.Pin = f.in.Package
		f.in.Profile = f.pkg.Template.Spec.Deployment.Profiles[0].ID
		f.grant.Profile = f.in.Profile
	}
	if err != nil || "sha256:"+deskDigest(archive) != f.pkg.Lock.ArchiveDigest {
		t.Fatal("archive changed")
	}
	f.render, err = os.ReadFile(filepath.Join(filepath.Dir(socket), "render.yaml"))
	if err != nil || deskDigest(f.render) != expected {
		t.Fatal("private qualification render changed")
	}
	if profile == "plex" || profile == "stirling-pdf" {
		// Only the three namespace fields of this exact deterministic
		// render vary across temporary targets.
		if bytes.Count(f.render, []byte("  namespace: media\n")) != 3 {
			t.Fatal("unexpected template namespaces")
		}
		f.render = bytes.ReplaceAll(f.render, []byte("  namespace: media\n"), []byte("  namespace: "+ns+"\n"))
	}
	f.grant.RenderDigest = "sha256:" + deskDigest(f.render)
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	c := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	const base = "http://localhost"
	k := kube.NewClients(base, c)
	api, err := k.CoreV1()
	if err != nil {
		t.Fatal("client initialization")
	}
	domain, err := api.Namespaces().Get(t.Context(), ns, meta.GetOptions{})
	if err != nil || string(domain.UID) != uid || domain.Labels["marketplace.clusterdesk.local/fixture"] != "temporary" {
		t.Fatal("test target mismatch")
	}
	f.grant.Namespace = ns
	f.grant.NamespaceUID = uid
	for key, answer := range f.in.Answers {
		pvc, err := api.PersistentVolumeClaims(ns).Get(t.Context(), answer.Name, meta.GetOptions{})
		if err != nil || pvc.Labels["marketplace.clusterdesk.local/fixture"] != "temporary" {
			t.Fatal("unexpected claim")
		}
		answer.UID = string(pvc.UID)
		f.in.Answers[key] = answer
		f.grant.ClaimUIDs[key] = answer.UID
	}
	f.grant.IntentDigest = a.Digest(plannerIntent(f.in, f.grant, f.pkg.Template.Spec.Deployment.Profiles[0]))
	dir := t.TempDir()
	f.approve(t, dir)
	desk, activity, err := OpenDesk(filepath.Join(dir, "operations"), "", "")
	if err != nil {
		t.Fatal("journal creation")
	}
	defer desk.Close()
	s := &Server{ClusterName: "fixture", Cluster: &kube.Connection{Base: base}, Mode: "local", Writes: true, ApplicationPolicyDir: dir, Desk: desk, Activity: activity}
	engine := installationEngine{server: s, resolver: f}
	prepared, err := s.prepareApplication(t.Context(), k, f, ns, f.in)
	if err != nil || prepared.assessment.PlanDigest == "" {
		t.Fatal("planner rejected controlled fixture", prepared.assessment.Blockers)
	}
	snapshot, err := installationCapabilities(t.Context(), k)
	if err != nil || snapshot.Kubernetes != "v1.37.3+k3s1" || snapshot.Capabilities != os.Getenv("DESK_INSTALL_TEST_CAPABILITIES") {
		t.Fatal("cluster differs from the isolated render", err)
	}
	if "sha256:"+deskDigest(prepared.values) != os.Getenv("DESK_INSTALL_TEST_VALUES") {
		t.Fatal("values differ from the isolated render")
	}
	stageQualification(t, s, prepared, f.in, archive, snapshot)
	invoke := func(body any, confirm bool, dst any) {
		t.Helper()
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/change", bytes.NewReader(b))
		r.SetPathValue("ns", ns)
		w := httptest.NewRecorder()
		if err := engine.change(confirm)(w, r, c); err != nil || json.Unmarshal(w.Body.Bytes(), dst) != nil {
			t.Fatal("controller request rejected", err)
		}
	}
	var review client.ApplicationReview
	invoke(client.ApplicationReviewRequest{Intent: f.in, PlanDigest: prepared.assessment.PlanDigest}, false, &review)
	in := client.ApplicationConfirmation{Intent: f.in, ConfirmationName: f.in.Name, PlanDigest: review.Assessment.PlanDigest, ReviewToken: review.ReviewToken, IdempotencyKey: deskID()}
	var op, retry client.ApplicationOperation
	invoke(in, true, &op)
	invoke(in, true, &retry)
	if op.Id == "" || op.Id != retry.Id || op.UID == "" || op.State != "reconciling" {
		t.Fatal("check operation", op.State)
	}
	t.Log("one accepted owner after duplicate confirmation", review.ChartDigest, review.ValuesDigest)

	for range 260 {
		req := httptest.NewRequest("GET", "/operations/"+op.Id, nil)
		req.SetPathValue("ns", ns)
		req.SetPathValue("id", op.Id)
		w := httptest.NewRecorder()
		if err := engine.read(w, req, c); err != nil {
			t.Fatal("observe", err)
		}
		var current client.ApplicationOperation
		if json.Unmarshal(w.Body.Bytes(), &current) != nil || current.UID != op.UID {
			t.Fatal("lost controller owner")
		}
		if current.State == "investigate" || current.State == "failed" {
			t.Fatal(current.NextCheck)
		}
		if current.State == "endpointsReady" {
			if current.PrivateService != strings.Split(healthPath, ":")[1] || current.PrivatePort == nil || *current.PrivatePort < 1 {
				t.Fatal("missing private access handoff")
			}
			t.Log("ready workload and owned service endpoints")
			reader := installationEngine{server: s, resolver: observedFixture{f}}
			check := httptest.NewRequest("GET", "/operations/"+op.Id+"/update-plan?uid="+op.UID, nil)
			check.SetPathValue("ns", ns)
			check.SetPathValue("id", op.Id)
			response := httptest.NewRecorder()
			var comparison client.ApplicationUpdatePlan
			if err := reader.updatePlan(response, check, c); err != nil || json.Unmarshal(response.Body.Bytes(), &comparison) != nil || comparison.Operation.UID != op.UID || comparison.Operation.PrivateService != current.PrivateService || comparison.Operation.Package != op.Package || comparison.Operation.PrivatePort == nil || *comparison.Operation.PrivatePort != *current.PrivatePort {
				t.Fatal("update comparison lost the installation", err)
			}
			t.Log("fresh update observation matched owner, package and service")
			health, err := c.Get(base + "/api/v1/namespaces/" + ns + "/services/" + healthPath)
			if err == nil {
				health.Body.Close()
			}
			// The Plex chart has no readiness probe. Its endpoint may be
			// routable before the HTTP listener starts.
			if profile == "plex" && (err != nil || health.StatusCode == 502 || health.StatusCode == 503) {
				time.Sleep(2 * time.Second)
				continue
			}
			if err != nil {
				t.Fatal("health proxy unavailable")
			}
			t.Log("Kubernetes Service proxy health status", health.StatusCode)
			if health.StatusCode != 200 {
				t.Fatal("health check failed")
			}
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("readiness deadline")
}
