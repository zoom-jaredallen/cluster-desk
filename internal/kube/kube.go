// Package kube provides a caller-bound Kubernetes HTTP client for the application.
package kube

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Connection struct {
	Base      string
	Transport http.RoundTripper
	Close     func()
}

var dnsLabel = regexp.MustCompile("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$")

func Label(s string) bool { return len(s) > 0 && len(s) <= 63 && dnsLabel.MatchString(s) }
func Name(s string) bool {
	if len(s) > 253 {
		return false
	}
	for _, p := range strings.Split(s, ".") {
		if !Label(p) {
			return false
		}
	}
	return true
}
func Local(ctx context.Context, kubeconfig string) (*Connection, error) {
	dir, err := os.MkdirTemp("", "cd-kube-")
	if err != nil {
		return nil, err
	}
	socket := filepath.Join(dir, "k")
	args := []string{"proxy", "--unix-socket=" + socket}
	if kubeconfig != "" {
		args = append(args, "--kubeconfig="+kubeconfig)
	}
	procCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(procCtx, "kubectl", args...)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		cancel()
		os.RemoveAll(dir)
		return nil, err
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	closeFn := func() { cancel(); <-done; tr.CloseIdleConnections(); os.RemoveAll(dir) }
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(30 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			closeFn()
			return nil, errors.New("kubectl proxy exited before becoming ready")
		case <-timer.C:
			closeFn()
			return nil, errors.New("kubectl proxy startup timed out")
		case <-tick.C:
			if _, err := os.Stat(socket); err == nil {
				return &Connection{"http://localhost", tr, closeFn}, nil
			}
		}
	}
}
func TLSClientTransport(caPath string) (*http.Transport, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		roots = x509.NewCertPool()
	}
	if caPath != "" {
		pem, err := os.ReadFile(caPath)
		if err != nil {
			return nil, err
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid CA bundle")
		}
	}
	return &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, MaxIdleConnsPerHost: 12, IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: 60 * time.Second, DialContext: (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext}, nil
}

// Only the in-cluster Kubernetes client multiplexes list and watch streams.
// Leave separate storage transports and the Unix socket proxy unchanged.
func clusterTransport(caPath string) (*http.Transport, error) {
	tr, err := TLSClientTransport(caPath)
	if err != nil {
		return nil, err
	}
	tr.ForceAttemptHTTP2 = true
	return tr, nil
}

func Cluster() (*Connection, error) {
	host := os.Getenv("KUBERNETES_SERVICE_HOST")
	port := os.Getenv("KUBERNETES_SERVICE_PORT_HTTPS")
	if port == "" {
		port = "443"
	}
	if host == "" {
		return nil, errors.New("missing KUBERNETES_SERVICE_HOST")
	}
	tr, err := clusterTransport("/var/run/secrets/kubernetes.io/serviceaccount/ca.crt")
	if err != nil {
		return nil, err
	}
	return &Connection{"https://" + net.JoinHostPort(host, port), tr, tr.CloseIdleConnections}, nil
}

type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	dup := r.Clone(r.Context())
	dup.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(dup)
}
func (c *Connection) Client(token string) *http.Client {
	tr := c.Transport
	if token != "" {
		tr = bearer{token, tr}
	}
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string         { return e.Message }
func E(code int, message string) error { return &Error{code, message} }
func JSON(ctx context.Context, c *http.Client, method, url, media string, body, out any) error {
	var in io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, in)
	if err != nil {
		return err
	}
	if out == nil {
		// KubeVirt lifecycle endpoints return an empty 202 and reject a JSON-only Accept header.
		req.Header.Set("Accept", "*/*")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	if body != nil {
		req.Header.Set("Content-Type", media)
	}
	res, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("Kubernetes request failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return responseError(res)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out)
	}
	return nil
}

func responseError(res *http.Response) error {
	var s struct{ Message string }
	_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&s)
	if s.Message == "" {
		s.Message = http.StatusText(res.StatusCode)
	}
	return E(res.StatusCode, s.Message)
}
