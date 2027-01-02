package kube

import (
	"errors"
	"golang.org/x/oauth2"
	"k8s.io/client-go/transport"
	"net/http"
)

// Workload is used exclusively in the mutually authenticated ingress profile.
// client-go refreshes the projected service account identity on rotation.
func Workload() (*Connection, error) {
	c, err := Cluster()
	if err != nil {
		return nil, err
	}
	c.Transport = &oauth2.Transport{Base: c.Transport, Source: transport.NewCachedFileTokenSource("/var/run/secrets/kubernetes.io/serviceaccount/token")}
	return c, nil
}

// ConsoleTransport supplies the same API identity for the WebSocket handshake
// that the HTTP client used for its authorization and instance checks.
func (c *Connection) ConsoleTransport(caller string) (*http.Transport, http.Header, error) {
	headers := http.Header{}
	rt := c.Transport
	if workload, ok := rt.(*oauth2.Transport); ok {
		if caller != "" {
			return nil, nil, errors.New("unexpected caller credentials in managed mode")
		}
		identity, err := workload.Source.Token()
		if err != nil {
			return nil, nil, errors.New("workload identity unavailable")
		}
		identity.SetAuthHeader(&http.Request{Header: headers})
		rt = workload.Base
	} else if caller != "" {
		headers.Set("Authorization", "Bearer "+caller)
	}
	tr, ok := rt.(*http.Transport)
	if !ok {
		return nil, nil, errors.New("console requires configurable Kubernetes HTTP transport")
	}
	// The WebSocket dialer performs an HTTP/1.1 Upgrade. Clone rather
	// than changing ALPN on the shared Kubernetes connection pool.
	console := tr.Clone()
	if console.TLSClientConfig != nil {
		console.TLSClientConfig.NextProtos = []string{"http/1.1"}
	}
	return console, headers, nil
}
