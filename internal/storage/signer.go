package storage

import (
	"context"
	"crypto/x509"
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// WithSigner takes a fresh snapshot of CDI's public trust bundle per transfer.
// It never changes the shared client or the configured upload destination.
func (p *Proxy) WithSigner(ctx context.Context, c *http.Client, base, ns string) (*Proxy, error) {
	if p == nil || !kube.Label(ns) {
		return nil, kube.E(503, "CDI signer configuration is missing")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var cm struct {
		Data map[string]string `json:"data"`
	}
	if err := kube.JSON(ctx, c, "GET", base+"/api/v1/namespaces/"+ns+"/configmaps/cdi-uploadproxy-signer-bundle", "", nil, &cm); err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(cm.Data["ca-bundle.crt"])) {
		return nil, kube.E(503, "CDI upload signer bundle is unavailable")
	}
	tr, err := kube.TLSClientTransport("")
	if err != nil {
		return nil, err
	}
	tr.TLSClientConfig.RootCAs = roots
	client := *p.Client
	client.Transport = tr
	return &Proxy{URL: p.URL, Client: &client}, nil
}
