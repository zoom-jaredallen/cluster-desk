package app

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

const installPath = "/api/v1/catalog/cert-manager/installation"

// Exercise the real cross-language wire contract on a private inherited
// listener. The subprocess has no PATH or kubeconfig; no CLIs can run.
func TestInstallerProtocol(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	s, cluster, listener := installerFixture(t)
	fd, err := listener.(*net.UnixListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer fd.Close()
	gate, release, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	defer release.Close()
	cmd := exec.CommandContext(t.Context(), python, "-B", "-c", `
import argparse, socket
import lifecycle
op = lifecycle.Operation(argparse.Namespace(kubeconfig="unused", context="test", helm="unused"))
def get(kind, name, ns=None):
    assert kind == "namespace"
    if name == "kube-system":
        return {"metadata": {"uid": "lab-uid"}}
def install():
    op.progress("applying")
    assert open(4,"rb").read(1) == b"1"
    op.progress("verifying")
op.get = get
op.install = install
with socket.socket(fileno=3) as server:
    server.settimeout(5)
    conn, _ = server.accept()
    with conn:
        lifecycle.handle_connection(op, conn)
`)
	cmd.Dir = "../catalog/standalone"
	cmd.ExtraFiles = []*os.File{fd, gate}
	cmd.Env = []string{"PATH=/nonexistent"}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	h := s.Handler()
	req := reviewedInstall(t, h)
	target := s.Installer.grants[req.Review].target
	if w := installRequest(h, "POST", installPath, req); w.Code != 202 {
		t.Fatal(w.Code)
	}
	cluster.marker.Store(terminalMarker(installationRef(s.Installer.last.Id, "local", s.Mode, target)))
	cluster.installed.Store(true)
	if _, err := release.Write([]byte("1")); err != nil {
		t.Fatal(err)
	}
	if err = cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	s.Installer.Wait()
	var result client.PackageInstallation
	w := installRequest(h, "GET", installPath, nil)
	if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.State != "ready" {
		t.Fatal(err, result)
	}
}

func installRequest(h http.Handler, method, path string, in any) *httptest.ResponseRecorder {
	data, _ := json.Marshal(in)
	r := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(data))
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func installerFixture(t *testing.T) (*Server, *installationCluster, net.Listener) {
	t.Helper()
	f := new(installationCluster)
	cluster := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(cluster.Close)
	// Keep the socket path below Darwin's sockaddr_un limit.
	dir, err := os.MkdirTemp("", "i")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	reg, _ := modules.New("")
	s := &Server{Mode: "local", Writes: true, Modules: reg, Installer: NewInstaller(t.Context(), path), Cluster: &kube.Connection{Base: cluster.URL, Transport: cluster.Client().Transport}}
	return s, f, listener
}

func reviewedInstall(t *testing.T, h http.Handler) client.PackageInstallRequest {
	t.Helper()
	w := installRequest(h, "GET", "/api/v1/catalog/cert-manager/plan", nil)
	var p client.PackagePlan
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Installation == nil || p.Installation.Review == "" || p.StandaloneAvailable {
		t.Fatal("expected live reviewed target", w.Code, p.State, p.Installation)
	}
	return client.PackageInstallRequest{Review: p.Installation.Review, ConfirmName: "cert-manager", ApproveClusterScope: true}
}

func TestInstallationRequiresFreshReview(t *testing.T) {
	s, cluster, _ := installerFixture(t)
	h := s.Handler()
	request := reviewedInstall(t, h)
	check := func(in any, status int) {
		t.Helper()
		if w := installRequest(h, "POST", installPath, in); w.Code != status {
			t.Fatalf("want %d got %d", status, w.Code)
		}
	}
	check(map[string]string{"chart": "other"}, 400)
	request.ApproveClusterScope = false
	check(request, 400)
	request.ApproveClusterScope = true
	s.Writes = false
	check(request, 403)
	s.Writes = true
	s.Modules.Disable("certificates")
	check(request, 403)
	s.Modules.Disable("")
	cluster.changed.Store(true)
	check(request, 409)
	cluster.changed.Store(false)
	check(request, 409)
	request = reviewedInstall(t, h)
	cluster.flux.Store(true)
	check(request, 409)
	cluster.flux.Store(false)
	request = reviewedInstall(t, h)
	g := s.Installer.grants[request.Review]
	g.actor = principal{actor: "someone-else"}
	s.Installer.grants[request.Review] = g
	check(request, 409)
	g.actor = principal{actor: "local"}
	g.target.Deadline = 1
	s.Installer.grants[request.Review] = g
	check(request, 409)
}

func TestInstallationWorkerOutcome(t *testing.T) {
	for _, tc := range []struct {
		reply, state string
		api          bool
	}{
		{"ready", "ready", true}, {"ready", "unknown", false}, {"failed", "failed", false}, {"untrusted-output", "unknown", false}, {"", "unknown", false},
	} {
		t.Run(tc.state+"-"+tc.reply, func(t *testing.T) {
			s, cluster, listener := installerFixture(t)
			h := s.Handler()
			request := reviewedInstall(t, h)
			other := reviewedInstall(t, h)
			if w := installRequest(h, "POST", installPath, request); w.Code != 202 {
				t.Fatal(w.Code)
			}
			if w := installRequest(h, "POST", installPath, other); w.Code != 409 {
				t.Fatal("concurrent install", w.Code)
			}
			if w := installRequest(h, "POST", installPath, request); w.Code != 409 {
				t.Fatal("replay", w.Code)
			}
			listener.(*net.UnixListener).SetDeadline(time.Now().Add(3 * time.Second))
			conn, err := listener.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			var target installTarget
			if json.NewDecoder(conn).Decode(&target) != nil || target.Cluster != "lab-uid" || target.Version != "v1.21.3" || target.Namespace != "" {
				t.Fatal("wrong target")
			}
			status := func() client.PackageInstallation {
				w := installRequest(h, "GET", installPath, nil)
				var current client.PackageInstallation
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &current) != nil || current.Review != "" || bytes.Contains(w.Body.Bytes(), []byte("untrusted-output")) {
					t.Fatal("status", w.Code)
				}
				return current
			}
			start := status()
			if start.State != "running" || start.Id == "" {
				t.Fatal(start)
			}
			if tc.api {
				cluster.marker.Store(terminalMarker(target.Operation))
			}
			cluster.installed.Store(tc.api)
			fmt.Fprint(conn, "checking\napplying\nverifying\n")
			if tc.reply != "" {
				fmt.Fprintln(conn, tc.reply)
			}
			conn.Close()
			s.Installer.Wait()
			end := status()
			if end.State != tc.state || start.Id != end.Id {
				t.Fatal(end)
			}
			entries := s.Activity.list("local", false)
			if len(entries) == 0 || entries[0].Action != "Marketplace installation "+tc.state || entries[0].RequestID != end.Id {
				t.Fatal("missing completion audit")
			}
		})
	}
}

func TestInstallerDisabledByDefault(t *testing.T) {
	reg, _ := modules.New("")
	s := Server{Mode: "local", Writes: true, Modules: reg, Cluster: &kube.Connection{}}
	for _, method := range []string{"GET", "POST"} {
		if w := installRequest(s.Handler(), method, installPath, nil); w.Code != 403 {
			t.Fatalf("%s: got %d, want explicit authorization check", method, w.Code)
		}
	}
}

func TestInstallerManagedBoundary(t *testing.T) {
	s, _, _ := installerFixture(t)
	peer := httptest.NewTLSServer(http.NotFoundHandler())
	defer peer.Close()
	cert := peer.Certificate()
	path := filepath.Join(t.TempDir(), "client.crt")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	s.Mode = "managed"
	s.PublicURL = "https://desk.example"
	s.Managed = &Managed{peerFile: path, namespaces: []string{"lab"}, roles: map[string]string{"admin": "administrator", "viewer": "viewer", "ops": "operator", "second": "administrator"}}
	h := s.Handler()
	call := func(user, method, path string, input any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(input)
		r := httptest.NewRequest(method, s.PublicURL+path, bytes.NewReader(b))
		r.Header.Set("X-ClusterDesk-User", user)
		r.Header.Set("X-ClusterDesk-Request", "1")
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		actor string
		all   bool
	}{{"admin", false}, {"viewer", true}, {"ops", true}} {
		s.Managed.allAdmins = tc.all
		for _, method := range []string{"GET", "POST"} {
			if w := call(tc.actor, method, installationPath, nil); w.Code != 403 {
				t.Fatal(tc, method, w.Code)
			}
		}
	}
	w := call("admin", "GET", "/api/v1/catalog/cert-manager/plan", nil)
	var plan client.PackagePlan
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &plan) != nil || plan.Installation == nil || plan.Installation.Review == "" {
		t.Fatal("administrator could not review", w.Code)
	}
	request := client.PackageInstallRequest{Review: plan.Installation.Review, ConfirmName: "cert-manager", ApproveClusterScope: true}
	if w := call("second", "POST", installationPath, request); w.Code != 409 {
		t.Fatal("another admin used review", w.Code)
	}
	s.Managed.roles["admin"] = "viewer"
	if w := call("admin", "POST", installationPath, request); w.Code != 403 {
		t.Fatal("demoted admin used review", w.Code)
	}
}

type installationCluster struct {
	changed, installed, flux, dependent atomic.Bool
	marker                              atomic.Value
}

func (f *installationCluster) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != "GET" {
		http.Error(w, "no writes", 403)
		return
	}
	switch r.URL.Path {
	case "/api/v1/namespaces/cert-manager/configmaps/clusterdesk-cert-manager-release":
		if marker := f.marker.Load(); marker != nil {
			fmt.Fprint(w, marker)
			return
		}
		if !f.installed.Load() {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"metadata":{"uid":"marker-uid"},"data":{"chartSHA256":"9ec67938b2981d8b333af61b3fcf53e26b4f6f5deb7ccda3de4ea116bb373a17","valuesSHA256":"7ceb2d06c7aea1910122165fd4977bf738dd753391b1a2dcfca42f7296138bd2","state":"installed","revision":"1"}}`)
	case "/api/v1/namespaces/kube-system":
		fmt.Fprint(w, `{"metadata":{"name":"kube-system","uid":"lab-uid"}}`)
	case "/api/v1/namespaces/cert-manager":
		if f.changed.Load() {
			fmt.Fprint(w, `{"metadata":{"name":"cert-manager","uid":"changed","resourceVersion":"2"}}`)
			return
		}
		http.NotFound(w, r)
	case "/version":
		fmt.Fprint(w, `{"major":"1","minor":"35"}`)
	case "/api/v1/nodes":
		fmt.Fprint(w, `{"items":[{"status":{"nodeInfo":{"operatingSystem":"linux","architecture":"arm64"}}}]}`)
	case "/apis/cert-manager.io/v1":
		if !f.installed.Load() {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"groupVersion":"cert-manager.io/v1","resources":[{"name":"certificates","kind":"Certificate","namespaced":true,"verbs":["list"]},{"name":"issuers","kind":"Issuer","namespaced":true,"verbs":["list"]}]}`)
	case "/apis/cert-manager.io/v1/certificates", "/apis/cert-manager.io/v1/certificaterequests",
		"/apis/cert-manager.io/v1/issuers", "/apis/cert-manager.io/v1/clusterissuers",
		"/apis/acme.cert-manager.io/v1/orders", "/apis/acme.cert-manager.io/v1/challenges":
		if f.dependent.Load() {
			fmt.Fprint(w, `{"items":[{}]}`)
		} else {
			fmt.Fprint(w, `{"items":[]}`)
		}
	case "/apis/helm.toolkit.fluxcd.io/v2":
		if !f.flux.Load() {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"groupVersion":"helm.toolkit.fluxcd.io/v2","resources":[{"name":"helmreleases"}]}`)
	default:
		http.NotFound(w, r)
	}
}
