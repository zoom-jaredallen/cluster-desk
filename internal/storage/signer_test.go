package storage

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLiveSigner(t *testing.T) {
	target := httptest.NewTLSServer(http.NotFoundHandler())
	defer target.Close()
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: target.Certificate().Raw}))
	bundle := cert
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/cdi/configmaps/cdi-uploadproxy-signer-bundle" {
			t.Error("unexpected path")
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"ca-bundle.crt": bundle}})
	}))
	defer api.Close()
	p, _ := NewProxy(target.URL, "")
	current, err := p.WithSigner(context.Background(), api.Client(), api.URL, "cdi")
	if err != nil {
		t.Fatal(err)
	}
	defer current.Client.CloseIdleConnections()
	res, err := current.Client.Get(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	bundle = "unavailable"
	if _, err = p.WithSigner(context.Background(), api.Client(), api.URL, "cdi"); err == nil {
		t.Fatal("stale signer reused")
	}
}
