package catalog

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Set this to a disposable cluster's authenticated loopback kubectl proxy with
// an externally managed cert-manager installation and at least one Certificate.
func TestDisposableCertificateRetention(t *testing.T) {
	base := os.Getenv("CLUSTERDESK_CERT_TEST_PROXY")
	if base == "" {
		t.Skip("no disposable cert-manager fixture")
	}
	if !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatal("expected a loopback proxy")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	p, err := Preview(ctx, http.DefaultClient, base, "cert-manager")
	if err != nil {
		t.Fatal(err)
	}
	if p.State != "externally-managed" || p.Manifest != "" || p.StandaloneAvailable {
		t.Fatalf("%+v", p)
	}
	for _, c := range p.Checks {
		if c.Resource == "Removal preflight" && strings.HasPrefix(c.State, "Live Certificates present") {
			return
		}
	}
	t.Fatalf("missing retention block: %+v", p.Checks)
}
