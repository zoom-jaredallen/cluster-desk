package app

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

func extensionCall(h http.Handler, method, token string, body []byte) *httptest.ResponseRecorder {
	path := "/api/v1/extensions"
	if method == "POST" {
		path += "/review"
	}
	r := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestExtensionCallerIdentity(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/apis/authentication.k8s.io/v1/selfsubjectreviews" {
			t.Errorf("unexpected Kubernetes request %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		user := "reader"
		switch r.Header.Get("Authorization") {
		case "Bearer valid":
		case "Bearer anonymous":
			user = "system:anonymous"
		default:
			w.WriteHeader(401)
			io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Unauthorized","code":401}`)
			return
		}
		io.WriteString(w, `{"kind":"SelfSubjectReview","apiVersion":"authentication.k8s.io/v1","status":{"userInfo":{"username":"`+user+`"}}}`)
	}))
	defer upstream.Close()
	reg, err := modules.NewVerified("../../examples/modules", "../../examples/module-trust/example.pem")
	if err != nil {
		t.Fatal(err)
	}
	if err = reg.Disable("velero-backups"); err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "cluster", Writes: true, Modules: reg, Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}
	h := s.Handler()
	for token, want := range map[string]int{"": 401, "invalid": 401, "anonymous": 401, "valid": 200} {
		w := extensionCall(h, "GET", token, nil)
		if w.Code != want || strings.Contains(w.Body.String(), "velero-backups") || strings.Contains(w.Body.String(), `"canReview":true`) {
			t.Fatalf("inventory %s: %d %s", token, w.Code, w.Body.String())
		}
	}
	if w := extensionCall(h, "POST", "valid", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestExtensionReviewAuthorization(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	defer upstream.Close()
	cert := upstream.Certificate()
	trust := filepath.Join(t.TempDir(), "client.crt")
	if err := os.WriteFile(trust, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := NewManaged(trust, `{"reader":"viewer","ops":"operator","owner":"administrator"}`, `["lab"]`)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := modules.NewVerified("../../examples/modules", "../../examples/module-trust/example.pem")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "activity.json")
	log, err := OpenActivity(file)
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "managed", Managed: m, PublicURL: "https://desk.example", Writes: true, Modules: reg, Cluster: &kube.Connection{}, Activity: log}
	h := s.Handler()
	call := func(user, body string, csrf bool, want int) []byte {
		t.Helper()
		r := httptest.NewRequest("POST", "https://desk.example/api/v1/extensions/review", strings.NewReader(body))
		r.Header.Set("X-ClusterDesk-User", user)
		if csrf {
			r.Header.Set("X-ClusterDesk-Request", "1")
		}
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", user, w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}
	call("owner", "{}", true, 403)
	m.allAdmins = true
	for _, user := range []string{"reader", "ops"} {
		call(user, "{}", true, 403)
	}
	call("owner", "{}", false, 403)
	s.Writes = false
	call("owner", "{}", true, 403)
	s.Writes = true
	call("owner", `{"manifest":"sensitive payload","unexpected":true}`, true, 400)
	call("owner", `{"manifest":"`+strings.Repeat("x", 500000)+`"}`, true, 400)
	var inventory client.ExtensionInventory
	r := httptest.NewRequest("GET", "https://desk.example/api/v1/extensions", nil)
	r.Header.Set("X-ClusterDesk-User", "owner")
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &inventory) != nil || !inventory.CanReview || len(inventory.Items) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	request := client.ExtensionRequest{Action: "remove", Name: "velero-backups", Revision: inventory.Revision}
	body, _ := json.Marshal(request)
	call("owner", strings.Replace(string(body), inventory.Revision, strings.Repeat("0", 64), 1), true, 409)
	var plan client.ExtensionPlan
	if err = json.Unmarshal(call("owner", string(body), true, 200), &plan); err != nil || plan.Action != "remove" || len(plan.Removed) != 1 {
		t.Fatal(err, plan)
	}
	reopened, err := OpenActivity(file)
	if err != nil {
		t.Fatal(err)
	}
	entries := reopened.list("owner", false)
	last := entries[0]
	data, _ := json.Marshal(entries)
	if last.Resource != "velero-backups" || last.Status != 200 || !bytes.Contains(data, []byte(inventory.Items[0].Digest)) || !bytes.Contains(data, []byte("velero.io")) || bytes.Contains(data, []byte("sensitive payload")) || bytes.Contains(data, []byte("configMap")) {
		t.Fatalf("review audit %s", data)
	}
	if len(reg.Names()) != 4 {
		t.Fatal("review changed the loaded set")
	}
}

// The curated packages exercise the same decoder, signature and live preflight
// as uploaded files. Discovery must never read an object to check permission.
func TestDependencyMatchesOnlyMissingCuratedAPI(t *testing.T) {
	cert := client.ResourceCapability{Group: "cert-manager.io", Version: "v1", Resource: "certificates", Kind: "Certificate", State: "missing", Verb: "list"}
	if dependency(cert).Controller != "cert-manager" {
		t.Fatal("missing cert-manager mapping")
	}
	for _, change := range []func(*client.ResourceCapability){
		func(r *client.ResourceCapability) { r.State = "unknown" },
		func(r *client.ResourceCapability) { r.State = "allowed" },
		func(r *client.ResourceCapability) { r.State = "denied" },
		func(r *client.ResourceCapability) { r.Resource = "secrets" },
		func(r *client.ResourceCapability) { r.Version = "v2" },
		func(r *client.ResourceCapability) { r.Group = "other.example" },
		func(r *client.ResourceCapability) { r.Kind = "Other" },
	} {
		row := cert
		change(&row)
		if dependency(row).Controller != "" {
			t.Fatalf("unexpected setup: %+v", row)
		}
	}
}

func TestCuratedExtensionReview(t *testing.T) {
	var incompatible atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/source.toolkit.fluxcd.io/v1":
			kind := "GitRepository"
			if incompatible.Load() {
				kind = "Other"
			}
			io.WriteString(w, `{"groupVersion":"source.toolkit.fluxcd.io/v1","resources":[{"name":"gitrepositories","kind":"`+kind+`","namespaced":true,"verbs":["list"]}]}`)
		case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			io.WriteString(w, `{"status":{"allowed":false}}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	reg, err := modules.NewVerified("", "../catalog/viewers/public.pem")
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "local", Writes: true, Modules: reg, Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}
	h := s.Handler()
	var inventory client.ExtensionInventory
	if err = json.Unmarshal(extensionCall(h, "GET", "", nil).Body.Bytes(), &inventory); err != nil || len(inventory.Offers) != 2 || len(inventory.Packages) != 4 {
		t.Fatal(err)
	}
	for _, offer := range inventory.Offers {
		if offer.Signer != inventory.Signer {
			t.Fatal("offer signer differs from the mounted public key")
		}
		input := client.ExtensionRequest{Action: "review", Revision: inventory.Revision, Manifest: offer.Manifest, Signature: offer.Signature}
		body, _ := json.Marshal(input)
		w := extensionCall(h, "POST", "", body)
		var plan client.ExtensionPlan
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &plan) != nil || plan.Candidate == nil || plan.Candidate.Name != offer.Name || plan.Candidate.Version != offer.Version || !strings.Contains(strings.Join(plan.Warnings, " "), "denies listing") {
			t.Fatal(w.Code, w.Body.String())
		}
		if offer.Version == "1.1.0" && !strings.Contains(strings.Join(plan.Warnings, " "), "not served") {
			t.Fatal(plan.Warnings)
		}
		var report struct {
			Dependencies []struct{ Resource, State, Controller string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil || len(report.Dependencies) != len(plan.Candidate.Permissions) {
			t.Fatalf("expected one dependency per signed resource: %v, %+v", err, report)
		}
		for _, d := range report.Dependencies {
			switch d.Resource {
			case "gitrepositories":
				if d.State != "denied" || d.Controller != "" {
					t.Fatal("denied access must not offer setup", d)
				}
			case "ocirepositories":
				if d.State != "missing" || d.Controller != "flux" {
					t.Fatal("missing Flux API not identified", d)
				}
			default:
				t.Fatal("unexpected dependency", d)
			}
		}
		incompatible.Store(true)
		if w = extensionCall(h, "POST", "", body); w.Code != 422 {
			t.Fatal("expected incompatible API rejection", w.Code)
		}
		incompatible.Store(false)
		input.Manifest += " "
		body, _ = json.Marshal(input)
		if w = extensionCall(h, "POST", "", body); w.Code < 400 || w.Code >= 500 || strings.Contains(w.Body.String(), "configMap") {
			t.Fatal("tampered offer was not rejected", w.Code)
		}
	}
}
