package kube

import (
	"errors"
	"net/http"

	"k8s.io/client-go/transport"
)

// Viewer uses the rotating, projected workload identity only in the explicitly
// selected read-only profile. Caller-authenticated cluster mode never uses it.
func Viewer() (*Connection, error) {
	c, err := Cluster()
	if err != nil {
		return nil, err
	}
	rt, err := transport.NewBearerAuthWithRefreshRoundTripper("", "/var/run/secrets/kubernetes.io/serviceaccount/token", c.Transport)
	if err != nil {
		c.Close()
		return nil, err
	}
	c.Transport = viewerReads{rt}
	return c, nil
}

type viewerReads struct{ next http.RoundTripper }

func (v viewerReads) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" {
		return nil, errors.New("viewer only permits workload-authenticated reads")
	}
	return v.next.RoundTrip(r)
}
