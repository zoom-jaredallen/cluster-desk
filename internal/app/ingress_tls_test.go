package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const ingressTLSSecretPath = "/api/v1/namespaces/lab/secrets/site-tls"
const ingressTLSCertificatePath = "/apis/cert-manager.io/v1/namespaces/lab/certificates/site"
const ingressTLSCertificateFixture = `{"apiVersion":"cert-manager.io/v1","kind":"Certificate","metadata":{"name":"site","namespace":"lab","uid":"certificate","resourceVersion":"9","generation":2},"spec":{"secretName":"site-tls","dnsNames":["*.example.test"]},"status":{"conditions":[{"type":"Ready","status":"True","observedGeneration":2}]}}`

func ingressTLSFixture(t *testing.T) *core.Secret {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	derKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	certificate := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{"*.example.test"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &core.Secret{
		TypeMeta:   meta.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: meta.ObjectMeta{Name: "site-tls", Namespace: "lab", UID: "tls-uid", ResourceVersion: "4"},
		Type:       core.SecretTypeTLS,
		Data: map[string][]byte{
			core.TLSCertKey:       pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
			core.TLSPrivateKeyKey: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: derKey}),
			"example":             []byte("private-fixture-marker"),
		},
	}
}

func (f *ingressFixture) tlsSecret(secret *core.Secret) {
	f.t.Helper()
	raw, err := json.Marshal(secret)
	if err != nil {
		f.t.Fatal(err)
	}
	f.data[ingressTLSSecretPath] = string(raw)
}

func TestIngressTLSSecretChecksHostnameAndBindsSecretRevision(t *testing.T) {
	f := newIngressFixture(t)
	secret := ingressTLSFixture(t)
	f.tlsSecret(secret)
	in := ingressTestCreate()
	in.Secret = "site-tls"
	in.Host = "unmatched.other.test"
	f.request("POST", ingressTestBase, "alice", in, 422)
	in.Host = "app.example.test"
	review := f.review("POST", ingressTestBase, in)
	if len(review.Ingress.Tls) != 1 || review.Ingress.Tls[0].Secret != "site-tls" || !slices.Equal(f.writes, []string{"All"}) {
		t.Fatalf("Expected one dry run referencing only the named TLS Secret: %+v %v", review, f.writes)
	}
	in.Token, in.Expires, in.ConfirmName = review.Token, &review.Expires, in.Name
	secret.ResourceVersion = "5"
	f.tlsSecret(secret)
	f.request("POST", ingressTestBase, "alice", in, 409)
	if !slices.Equal(f.writes, []string{"All"}) {
		t.Fatalf("Changed Secret revision must prevent a new dry run or apply: %v", f.writes)
	}
}

func TestIngressCertificateRequiresCurrentReadyConditionAndMatchingSecret(t *testing.T) {
	f := newIngressFixture(t)
	secret := ingressTLSFixture(t)
	secret.Annotations = map[string]string{"cert-manager.io/certificate-name": "other"}
	f.tlsSecret(secret)
	f.data[ingressTLSCertificatePath] = ingressTLSCertificateFixture
	in := ingressTestCreate()
	in.Certificate = "site"
	f.request("POST", ingressTestBase, "alice", in, 422)
	delete(secret.Annotations, certificateSecretOwner)
	f.tlsSecret(secret)
	f.request("POST", ingressTestBase, "alice", in, 422)
	secret.Annotations["cert-manager.io/certificate-name"] = "site"
	f.tlsSecret(secret)
	f.data[ingressTLSCertificatePath] = strings.ReplaceAll(ingressTLSCertificateFixture, `"observedGeneration":2`, `"observedGeneration":1`)
	f.request("POST", ingressTestBase, "alice", in, 422)
	f.data[ingressTLSCertificatePath] = ingressTLSCertificateFixture
	response := f.request("POST", ingressTestBase, "alice", in, 200)
	if !strings.Contains(response, `"certificate":"site"`) || strings.Contains(response, "PRIVATE KEY") ||
		strings.Contains(response, "CERTIFICATE-----") || strings.Contains(response, "private-fixture-marker") {
		t.Fatalf("Expected only Certificate and Secret names in response: %s", response)
	}
	for _, path := range f.reads {
		if strings.HasSuffix(path, "/secrets") {
			t.Fatal("TLS reviews cannot enumerate Secrets")
		}
	}
}

func TestIngressTLSReadDenialHidesUpstreamError(t *testing.T) {
	f := newIngressFixture(t)
	f.denied = ingressTLSSecretPath
	in := ingressTestCreate()
	in.Secret = "site-tls"
	body := f.request("POST", ingressTestBase, "alice", in, 403)
	if strings.Contains(body, "sensitive upstream details") || len(f.writes) != 0 {
		t.Fatalf("Denied Secret read disclosed upstream details or reached admission: %s %v", body, f.writes)
	}
}
