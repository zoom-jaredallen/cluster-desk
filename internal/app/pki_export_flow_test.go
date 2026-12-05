package app

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"github.com/fxamacker/cbor/v2"
	"github.com/youmark/pkcs8"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

const exportOrigin = "https://localhost"
const exportTestPassword = "Only-for-tests-892!canary"

type exportJSON = map[string]any

func exportMust[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
func exportJSONBytes(v any) []byte { return exportMust(json.Marshal(v)) }
func exportTestKey() *ecdsa.PrivateKey {
	return exportMust(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
}
func exportTestPEM(kind string, b []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b})
}

type exportFixture struct {
	mu         sync.Mutex
	server     *Server
	handler    http.Handler
	objects    map[string]exportJSON
	policy     string
	cookie     *http.Cookie
	key        *ecdsa.PrivateKey
	leaf, root *x509.Certificate
}

func exportSetup(t *testing.T) *exportFixture {
	t.Helper()
	dir := t.TempDir()
	f := &exportFixture{policy: filepath.Join(dir, "policy"), key: exportTestKey(), objects: map[string]exportJSON{}}
	t.Setenv("CLUSTERDESK_PKI_EXPORT_POLICY", f.policy)
	t.Setenv("CLUSTERDESK_PKI_PRIVATE_EXPORT", "true")
	t.Setenv("CLUSTERDESK_PKI_CLUSTER_RESOURCE_NAMESPACE", "cert-manager")
	f.approve(t, nil)
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	end := start.Add(24 * time.Hour)
	rootKey := exportTestKey()
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"}, NotBefore: start, NotAfter: end, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	f.root = exportMust(x509.ParseCertificate(exportMust(x509.CreateCertificate(rand.Reader, root, root, &rootKey.PublicKey, rootKey))))
	leafKey := exportTestKey()
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "leaf.test"}, DNSNames: []string{"leaf.test"}, NotBefore: start, NotAfter: end, KeyUsage: x509.KeyUsageDigitalSignature}
	f.leaf = exportMust(x509.ParseCertificate(exportMust(x509.CreateCertificate(rand.Reader, leaf, f.root, &leafKey.PublicKey, rootKey))))
	csr := exportTestPEM("CERTIFICATE REQUEST", exportMust(x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: leaf.Subject, DNSNames: leaf.DNSNames}, leafKey)))
	key := exportTestPEM("PRIVATE KEY", exportMust(x509.MarshalPKCS8PrivateKey(leafKey)))
	chain := exportPEM([]*x509.Certificate{f.leaf, f.root})
	ca := exportPEM([]*x509.Certificate{f.root})
	meta := func(name string) exportJSON {
		return exportJSON{"name": name, "namespace": "lab", "uid": name + "-uid", "resourceVersion": "1", "generation": 1}
	}
	obj := func(kind, name string) exportJSON {
		return exportJSON{"apiVersion": certAPIVersion, "kind": kind, "metadata": meta(name)}
	}
	ns := obj("Namespace", "lab")
	ns["apiVersion"] = "v1"
	delete(ns["metadata"].(exportJSON), "namespace")
	f.objects["/api/v1/namespaces/lab"] = ns
	secret := obj("Secret", "leaf-tls")
	secret["apiVersion"] = "v1"
	secret["type"] = "kubernetes.io/tls"
	secret["metadata"].(exportJSON)["annotations"] = exportJSON{"cert-manager.io/certificate-name": "leaf", "cert-manager.io/issuer-name": "test"}
	secret["data"] = exportJSON{"tls.crt": chain, "tls.key": key, "ca.crt": ca, "extra": []byte("unrelated-canary")}
	f.objects["/api/v1/namespaces/lab/secrets/leaf-tls"] = secret
	ready := exportJSON{"type": "Ready", "status": "True", "observedGeneration": 1}
	cert := obj("Certificate", "leaf")
	cert["spec"] = exportJSON{"secretName": "leaf-tls", "issuerRef": exportJSON{"name": "test"}, "commonName": "leaf.test", "dnsNames": leaf.DNSNames}
	cert["status"] = exportJSON{"conditions": []any{ready}, "revision": 1, "notBefore": start, "notAfter": end}
	f.objects[certTestNS+"/certificates/leaf"] = cert
	req := obj("CertificateRequest", "leaf-1")
	req["metadata"].(exportJSON)["ownerReferences"] = []any{exportJSON{"apiVersion": certAPIVersion, "kind": "Certificate", "name": "leaf", "uid": "leaf-uid", "controller": true}}
	req["metadata"].(exportJSON)["annotations"] = exportJSON{"cert-manager.io/certificate-revision": "1"}
	req["spec"] = exportJSON{"issuerRef": exportJSON{"name": "test"}, "request": csr}
	req["status"] = exportJSON{"conditions": []any{ready, exportJSON{"type": "Approved", "status": "True"}}, "certificate": chain, "ca": ca}
	issuer := obj("Issuer", "test")
	issuer["spec"] = exportJSON{"ca": exportJSON{"secretName": "test-root"}}
	list := func(kind string, items []exportJSON) exportJSON {
		return exportJSON{"apiVersion": certAPIVersion, "kind": kind + "List", "items": items}
	}
	f.objects[certTestNS+"/certificates"] = list("Certificate", []exportJSON{cert})
	f.objects[certTestNS+"/certificaterequests"] = list("CertificateRequest", []exportJSON{req})
	f.objects[certTestNS+"/issuers"] = list("Issuer", []exportJSON{issuer})
	f.objects[certTestGroup+"/clusterissuers"] = list("ClusterIssuer", []exportJSON{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" {
			t.Errorf("unexpected upstream write")
			w.WriteHeader(405)
			return
		}
		if r.URL.Path == certTestGroup {
			certTestDiscovery(w)
			return
		}
		v, ok := f.objects[r.URL.Path]
		if !ok {
			certTestError(w, 403, "Forbidden")
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}))
	t.Cleanup(upstream.Close)
	f.server = &Server{Mode: "local", Writes: true, PublicURL: exportOrigin, Activity: exportMust(OpenActivity(filepath.Join(dir, "activity"))), Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}
	f.handler = f.server.Handler()
	return f
}

func (f *exportFixture) approve(t *testing.T, c *exportCredential) {
	t.Helper()
	g := exportGrant{Actor: "local", Namespace: "lab", Certificate: "leaf", Public: true, Exporter: "alice", Credential: c}
	if err := os.WriteFile(f.policy, exportJSONBytes(exportJSON{"grants": []exportGrant{g}}), 0600); err != nil {
		t.Fatal(err)
	}
}
func (f *exportFixture) call(t *testing.T, op string, body any, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", exportOrigin+"/api/v1/namespaces/lab/pki/certificates/leaf/export/"+op, bytes.NewReader(exportJSONBytes(body)))
	r.Header.Set("Origin", exportOrigin)
	r.Header.Set("X-ClusterDesk-Request", "1")
	if f.cookie != nil {
		r.AddCookie(f.cookie)
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		f.cookie = c
	}
	if w.Code != status {
		if w.Code >= 400 {
			t.Log(w.Body.String())
		}
		t.Fatalf("%s got %d want %d", op, w.Code, status)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("cacheable response")
	}
	if status >= 400 && w.Header().Get("Content-Disposition") != "" {
		t.Fatal("attachment on error")
	}
	return w
}
func (f *exportFixture) review(t *testing.T, format string) client.PKIExportReview {
	t.Helper()
	op := "review"
	body := exportJSON{"uid": "leaf-uid", "format": format}
	if format == "enroll" {
		op = "enroll"
		delete(body, "format")
	}
	if format == "enroll" || format == "pkcs8" || format == "pfx" {
		body["exporter"] = "alice"
	}
	var result client.PKIExportReview
	if err := json.Unmarshal(f.call(t, op, body, 200).Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// Create signed WebAuthn test responses from the actual challenge. Exercise the
// library's verification path, including RP hash, origin, flags and signature.
func (f *exportFixture) credential(review client.PKIExportReview, register, uv bool, origin string) string {
	var options struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal([]byte(review.Options), &options); err != nil {
		panic(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	id := []byte("test-passkey-identifier")
	kind := "webauthn.get"
	flags := byte(1)
	if uv {
		flags |= 4
	}
	if register {
		kind = "webauthn.create"
		flags |= 64
	}
	data := exportJSONBytes(exportJSON{"type": kind, "challenge": options.PublicKey.Challenge, "origin": origin, "crossOrigin": false})
	hash := sha256.Sum256([]byte("localhost"))
	auth := append(hash[:], flags, 0, 0, 0, 0)
	response := exportJSON{"clientDataJSON": encode(data)}
	if register {
		cose := exportMust(cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: f.key.X.FillBytes(make([]byte, 32)), -3: f.key.Y.FillBytes(make([]byte, 32))}))
		auth = append(auth, make([]byte, 16)...)
		auth = append(auth, 0, byte(len(id)))
		auth = append(auth, id...)
		auth = append(auth, cose...)
		response["attestationObject"] = encode(exportMust(cbor.Marshal(exportJSON{"fmt": "none", "attStmt": exportJSON{}, "authData": auth})))
	} else {
		dataHash := sha256.Sum256(data)
		digest := sha256.Sum256(append(bytes.Clone(auth), dataHash[:]...))
		response["signature"] = encode(exportMust(ecdsa.SignASN1(rand.Reader, f.key, digest[:])))
		response["authenticatorData"] = encode(auth)
	}
	return string(exportJSONBytes(exportJSON{"id": encode(id), "rawId": encode(id), "type": "public-key", "response": response, "clientExtensionResults": exportJSON{}}))
}
func (f *exportFixture) enroll(t *testing.T) {
	t.Helper()
	registration := f.review(t, "enroll")
	body := client.PKIExportRegistration{Ticket: registration.Ticket, Response: f.credential(registration, true, true, exportOrigin)}
	var approval client.PKIExportApproval
	if err := json.Unmarshal(f.call(t, "register", body, 200).Body.Bytes(), &approval); err != nil {
		t.Fatal(err)
	}
	f.call(t, "register", body, 409)
	f.call(t, "review", client.PKIExportIntent{UID: "leaf-uid", Format: "pfx", Exporter: "alice"}, 403)
	var c exportCredential
	if approval.Fingerprint != exportDigest([]byte(approval.Credential)) || json.Unmarshal([]byte(approval.Credential), &c) != nil {
		t.Fatal("invalid public approval")
	}
	f.approve(t, &c)
}
func (f *exportFixture) private(review client.PKIExportReview) client.PKIExportDownload {
	return client.PKIExportDownload{Ticket: review.Ticket, Confirm: "lab/leaf", Password: exportTestPassword, ConfirmPassword: exportTestPassword, Response: f.credential(review, false, true, exportOrigin)}
}

func TestPKIExportFlow(t *testing.T) {
	f := exportSetup(t)
	for format, want := range map[string][]byte{"der": f.leaf.Raw, "pem": exportPEM([]*x509.Certificate{f.leaf}), "chain": exportPEM([]*x509.Certificate{f.leaf, f.root}), "ca": exportPEM([]*x509.Certificate{f.root})} {
		review := f.review(t, format)
		w := f.call(t, "download", client.PKIExportDownload{Ticket: review.Ticket}, 200)
		if !bytes.Equal(w.Body.Bytes(), want) || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") {
			t.Fatal("unexpected public attachment")
		}
	}
	f.enroll(t)
	for _, format := range []string{"pkcs8", "pfx"} {
		body := f.private(f.review(t, format))
		w := f.call(t, "download", body, 200)
		f.call(t, "download", body, 409)
		var key any
		if format == "pkcs8" {
			block, tail := pem.Decode(w.Body.Bytes())
			if block == nil || block.Type != "ENCRYPTED PRIVATE KEY" || len(tail) > 0 {
				t.Fatal("expected encrypted PEM")
			}
			if _, err := pkcs8.ParsePKCS8PrivateKey(block.Bytes, []byte("wrong")); err == nil {
				t.Fatal("wrong password accepted")
			}
			key = exportMust(pkcs8.ParsePKCS8PrivateKey(block.Bytes, []byte(exportTestPassword)))
		} else {
			if _, _, _, err := pkcs12.DecodeChain(w.Body.Bytes(), "wrong"); err == nil {
				t.Fatal("wrong password accepted")
			}
			var cert *x509.Certificate
			var chain []*x509.Certificate
			var err error
			key, cert, chain, err = pkcs12.DecodeChain(w.Body.Bytes(), exportTestPassword)
			if err != nil || !cert.Equal(f.leaf) || len(chain) != 1 || !chain[0].Equal(f.root) {
				t.Fatal("PFX chain mismatch")
			}
		}
		if !key.(*ecdsa.PrivateKey).PublicKey.Equal(f.leaf.PublicKey) {
			t.Fatal("wrong key")
		}
		if tool := os.Getenv("CLUSTERDESK_TEST_OPENSSL"); tool != "" {
			checkExportOpenSSL(t, tool, format, w.Body.Bytes(), f.leaf)
		}
		audit := exportMust(os.ReadFile(f.server.Activity.path))
		for _, canary := range []string{body.Password, body.Response, body.Ticket, "PRIVATE KEY", "unrelated-canary"} {
			if bytes.Contains(audit, []byte(canary)) {
				t.Fatal("sensitive data in audit")
			}
		}
		for _, want := range []string{"transfer unknown", "sent by server, browser save unknown", "exporter=alice", "credential=", exportDigest(f.leaf.Raw)} {
			if !bytes.Contains(audit, []byte(want)) {
				t.Fatalf("missing audit evidence %q", want)
			}
		}
	}
}
func checkExportOpenSSL(t *testing.T, tool, format string, data []byte, leaf *x509.Certificate) {
	t.Helper()
	run := func(input []byte, args ...string) []byte {
		cmd := exec.Command(tool, args...)
		cmd.Stdin = bytes.NewReader(input)
		cmd.Env = append(os.Environ(), "EXPORT_TEST_PASSWORD="+exportTestPassword)
		result, err := cmd.Output()
		if err != nil {
			t.Fatalf("OpenSSL %s failed", args[0])
		}
		return result
	}
	if format == "pfx" {
		data = run(data, "pkcs12", "-passin", "env:EXPORT_TEST_PASSWORD", "-nocerts", "-nodes")
	}
	public := run(data, "pkey", "-passin", "env:EXPORT_TEST_PASSWORD", "-pubout", "-outform", "DER")
	if !bytes.Equal(public, leaf.RawSubjectPublicKeyInfo) {
		t.Fatal("OpenSSL public key mismatch")
	}
}

func TestPKIExportRejects(t *testing.T) {
	for _, scenario := range []string{"unverified", "wrong origin", "wrong challenge", "wrong session", "wrong signer", "typed confirmation", "password mismatch", "revoked", "disabled", "secret replaced", "secret denied", "audit unavailable", "issuer denied", "issuer credential", "duplicate destination", "wrong key", "foreign owner", "old revision", "CA policy", "missing CA", "selector injection"} {
		t.Run(scenario, func(t *testing.T) {
			f := exportSetup(t)
			f.enroll(t)
			review := f.review(t, "pfx")
			download := f.private(review)
			status := 403
			f.mu.Lock()
			secret := f.objects["/api/v1/namespaces/lab/secrets/leaf-tls"]
			req := f.objects[certTestNS+"/certificaterequests"]["items"].([]exportJSON)[0]
			cert := f.objects[certTestNS+"/certificates/leaf"]
			switch scenario {
			case "unverified":
				download.Response = f.credential(review, false, false, exportOrigin)
			case "wrong origin":
				download.Response = f.credential(review, false, true, "https://other.test")
			case "wrong challenge":
				review.Options = `{"publicKey":{"challenge":"another-challenge"}}`
				download.Response = f.credential(review, false, true, exportOrigin)
			case "wrong session":
				f.cookie = nil
				status = 409
			case "wrong signer":
				f.key = exportTestKey()
				download.Response = f.credential(review, false, true, exportOrigin)
			case "typed confirmation":
				download.Confirm = "other/leaf"
				status = 400
			case "password mismatch":
				download.ConfirmPassword = "wrong"
				status = 400
			case "revoked":
				f.approve(t, nil)
				status = 409
			case "disabled":
				t.Setenv("CLUSTERDESK_PKI_PRIVATE_EXPORT", "false")
			case "secret replaced":
				secret["metadata"].(exportJSON)["uid"] = "new"
				status = 409
			case "secret denied":
				delete(f.objects, "/api/v1/namespaces/lab/secrets/leaf-tls")
			case "audit unavailable":
				f.server.Activity.path = filepath.Join(t.TempDir(), "missing", "activity")
				status = 503
			case "issuer denied":
				delete(f.objects, certTestGroup+"/clusterissuers")
			case "issuer credential":
				f.objects[certTestNS+"/issuers"]["items"].([]exportJSON)[0]["spec"] = exportJSON{"acme": exportJSON{"privateKeySecretRef": exportJSON{"name": "leaf-tls"}}}
			case "duplicate destination":
				f.objects[certTestNS+"/certificates"]["items"] = []exportJSON{cert, cert}
				status = 409
			case "wrong key":
				secret["data"].(exportJSON)["tls.key"] = exportTestPEM("PRIVATE KEY", exportMust(x509.MarshalPKCS8PrivateKey(exportTestKey())))
				status = 409
			case "foreign owner":
				delete(req["metadata"].(exportJSON), "ownerReferences")
				status = 409
			case "old revision":
				cert["status"].(exportJSON)["revision"] = 2
				status = 409
			case "CA policy":
				cert["spec"].(exportJSON)["isCA"] = true
				req["spec"].(exportJSON)["isCA"] = true
			case "missing CA":
				delete(secret["data"].(exportJSON), "ca.crt")
				delete(req["status"].(exportJSON), "ca")
			}
			f.mu.Unlock()
			switch scenario {
			case "missing CA":
				f.call(t, "review", client.PKIExportIntent{UID: "leaf-uid", Format: "ca"}, 403)
				return
			case "selector injection":
				f.call(t, "review", exportJSON{"uid": "leaf-uid", "format": "pem", "secret": "unrelated"}, 400)
				return
			}
			f.call(t, "download", download, status)
			f.call(t, "download", download, 409)
		})
	}
}
func TestPKIExportPolicyBoundary(t *testing.T) {
	f := exportSetup(t)
	f.server.Mode = "managed"
	f.server.Managed = &Managed{namespaces: []string{"lab"}}
	for _, test := range []struct {
		role, actor, ns, origin string
		tls, csrf, want         bool
	}{
		{"administrator", "local", "lab", exportOrigin, true, true, true},
		{"operator", "local", "lab", exportOrigin, true, true, false},
		{"administrator", "other", "lab", exportOrigin, true, true, false},
		{"administrator", "local", "other", exportOrigin, true, true, false},
		{"administrator", "local", "lab", "", true, true, false},
		{"administrator", "local", "lab", exportOrigin, false, true, false},
		{"administrator", "local", "lab", exportOrigin, true, false, false},
	} {
		r := httptest.NewRequest("POST", exportOrigin, nil)
		if !test.tls {
			r.TLS = nil
		}
		r.SetPathValue("ns", test.ns)
		r.SetPathValue("name", "leaf")
		r.Header.Set("Origin", test.origin)
		if test.csrf {
			r.Header.Set("X-ClusterDesk-Request", "1")
		}
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: test.actor, role: test.role}))
		_, err := f.server.exportAccess(r)
		if (err == nil) != test.want {
			t.Fatalf("unexpected policy decision for %+v", test)
		}
	}
}

// Opt in because the local browser and web dependencies are not Go test prerequisites.
// The only server is loopback TLS. The fixture owns its policy and all issued material.
func TestPKIExportBrowser(t *testing.T) {
	if os.Getenv("CLUSTERDESK_TEST_EXPORT_BROWSER") != "1" {
		t.Skip("set CLUSTERDESK_TEST_EXPORT_BROWSER=1 with Chromium and web dependencies installed")
	}
	f := exportSetup(t)
	server := httptest.NewUnstartedServer(f.handler)
	f.server.PublicURL = "https://localhost:" + strconv.Itoa(server.Listener.Addr().(*net.TCPAddr).Port)
	server.StartTLS()
	defer server.Close()
	cmd := exec.Command("node", "tests/certificate-export.mjs", f.server.PublicURL, f.policy)
	cmd.Dir = "../../web"
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser qualification: %v\n%s", err, out)
	}
}

type interruptedExport struct{ http.ResponseWriter }

func (w interruptedExport) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestPKIExportInterrupted(t *testing.T) {
	f := exportSetup(t)
	review := f.review(t, "pem")
	original := f.handler
	f.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { original.ServeHTTP(interruptedExport{w}, r) })
	f.call(t, "download", client.PKIExportDownload{Ticket: review.Ticket}, 200)
	if entries := f.server.Activity.list("", true); len(entries) < 2 || !strings.Contains(entries[0].Action, "transfer interrupted") || !strings.Contains(entries[1].Action, "transfer unknown") {
		t.Fatal("interrupted transfer lost its audit trail")
	}
}

func TestPKIExportSelfSignedLeaf(t *testing.T) {
	key := exportTestKey()
	template := &x509.Certificate{SerialNumber: big.NewInt(3), Subject: pkix.Name{CommonName: "leaf.test"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	cert := exportTestPEM("CERTIFICATE", exportMust(x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)))
	req := exportTestPEM("CERTIFICATE REQUEST", exportMust(x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: template.Subject}, key)))
	material, err := matchExportMaterial(cert, exportTestPEM("PRIVATE KEY", exportMust(x509.MarshalPKCS8PrivateKey(key))), cert, req)
	if err != nil || len(material.ca) != 0 || len(material.chain) != 1 {
		t.Fatal("self-signed leaf was rejected or exposed as an authority")
	}
}

func BenchmarkPKIExportEncryption(b *testing.B) {
	key := exportTestKey()
	template := &x509.Certificate{SerialNumber: big.NewInt(4), Subject: pkix.Name{CommonName: "leaf.test"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	leaf := exportMust(x509.ParseCertificate(exportMust(x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key))))
	material := exportMaterial{key: key, chain: []*x509.Certificate{leaf}}
	for _, format := range []string{"pkcs8", "pfx"} {
		b.Run(format, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					artifact, err := material.encode(format, exportTestPassword)
					if err != nil {
						b.Error(err)
						return
					}
					clear(artifact.data)
				}
			})
		})
	}
}
