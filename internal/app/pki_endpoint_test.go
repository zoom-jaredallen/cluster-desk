package app

import (
	"context"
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
