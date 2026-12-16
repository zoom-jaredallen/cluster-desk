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

// Test-only controller adapter for the project Pi. The harness owns the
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
	stirling := os.Getenv("DESK_INSTALL_TEST_PROFILE") == "stirling-pdf"
	if stirling {
		raw, e := os.ReadFile(filepath.Join(filepath.Dir(socket), "package.json"))
		f.pkg = catalog.VerifiedApplication{}
		if e != nil || deskDigest(raw) != "7709191664e1b29822a90769b51a98aa56a339e22283eb05b69dce82ab53b8eb" || a.Decode(raw, &f.pkg) != nil {
			t.Fatal("unexpected candidate input")
		}
		expected = "6d406530045fb183c1201a54085c990fc536d4d4e77195203996f752321a30f3"
		f.in.Package.Id = "stirling-pdf"
		f.in.Package.Digest = "sha256:" + deskDigest(raw)
		f.grant.Pin = f.in.Package
		f.in.Profile = "private"
		f.grant.Profile = f.in.Profile
		delete(f.in.Answers, "media")
		delete(f.grant.ClaimUIDs, "media")
		healthPath = "http:test-stirling-pdf-chart:http/proxy/api/v1/info/status"
	}
	if err != nil || "sha256:"+deskDigest(archive) != f.pkg.Lock.ArchiveDigest {
		t.Fatal("archive changed")
	}
	f.render, err = os.ReadFile(filepath.Join(filepath.Dir(socket), "render.yaml"))
	if err != nil || deskDigest(f.render) != expected {
		t.Fatal("private qualification render changed")
	}
	if stirling {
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
	engine := installationEngine{server: s, resolver: f, qualify: func(context.Context, *kube.Clients, preparedApplication, client.ApplicationIntent) (controllerInput, error) {
		return controllerInput{archive, "docker.io/rancher/klipper-helm@sha256:e2289066485f0bd74730401d3fbd91f6918c5e5bd100943aa743b6f39dfc3019"}, nil
	}}
	prepared, err := s.prepareApplication(t.Context(), k, f, ns, f.in)
	if err != nil || prepared.assessment.PlanDigest == "" {
		t.Fatal("planner rejected controlled fixture", prepared.assessment.Blockers)
	}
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
			t.Log("ready workload and owned service endpoints")
			health, err := c.Get(base + "/api/v1/namespaces/" + ns + "/services/" + healthPath)
			if err != nil {
				t.Fatal("health proxy unavailable")
			}
			health.Body.Close()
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
