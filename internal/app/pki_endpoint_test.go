package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPKIServingEndpoint(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unexpected application request") }))
	defer server.Close()
	leaf := server.Certificate()
	if len(leaf.DNSNames) == 0 {
		t.Fatal("fixture requires a DNS name")
	}
	name := leaf.DNSNames[0]
	t.Setenv("CLUSTERDESK_PKI_TLS_ENDPOINTS", name+"=example.test:443,"+name+"=169.254.169.254:443,other.invalid="+server.Listener.Addr().String()+","+name+"="+server.Listener.Addr().String())
	for _, want := range []string{"Matches", "Mismatch"} {
		report := newPKIReport()
		pkiEndpoints(context.Background(), leaf, &report)
		if len(report.Items) != 1 || report.Items[0].State != want || !strings.Contains(report.Items[0].Detail, "untrusted") {
			t.Fatal(report)
		}
		copy := *leaf
		copy.Raw = []byte("replacement")
		leaf = &copy
	}
}

func TestPKIIncompleteTLSHandshake(t *testing.T) {
	// Present a valid public leaf with a different signing key of the same type.
	good := httptest.NewTLSServer(nil)
	defer good.Close()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pair := good.TLS.Certificates[0]
	pair.PrivateKey = key
	wrong := httptest.NewUnstartedServer(nil)
	wrong.TLS = &tls.Config{Certificates: []tls.Certificate{pair}}
	wrong.StartTLS()
	defer wrong.Close()
	row := pkiCompareTLS(context.Background(), good.Certificate().DNSNames[0], wrong.Listener.Addr().String(), good.Certificate())
	if row.State != "Unreachable" {
		t.Fatal("reported an unverified handshake", row)
	}
}
