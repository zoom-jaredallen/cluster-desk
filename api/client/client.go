// Package client is a typed REST client for Cluster Desk v1.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const MaxResponseBytes = 4 << 20

var label = regexp.MustCompile("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$")

type Client struct {
	base, token string
	http        *http.Client
}

// New binds a client to one origin and caller. A nil transport uses system TLS roots.
func New(base, token string, transport http.RoundTripper) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("Cluster Desk URL must be an HTTP(S) origin")
	}
	host := u.Hostname()
	if u.Scheme != "https" && !(u.Scheme == "http" && (host == "localhost" || net.ParseIP(host).IsLoopback()) && token == "") {
		return nil, errors.New("use HTTPS for non-loopback origins and bearer tokens")
	}
	return &Client{strings.TrimRight(base, "/"), token, &http.Client{Transport: transport, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// HTTPError preserves the server's status without including response bodies or credentials.
type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return fmt.Sprintf("Cluster Desk returned HTTP %d", e.Status) }

func (c *Client) read(ctx context.Context, path string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New("could not contact Cluster Desk")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &HTTPError{resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		return err
	}
	if len(data) > MaxResponseBytes {
		return errors.New("inventory exceeds 4 MiB limit")
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return errors.New("invalid Cluster Desk JSON response")
	}
	return nil
}

func (c *Client) readNamespace(ctx context.Context, path, namespace string, dest any) error {
	if len(namespace) > 63 || !label.MatchString(namespace) {
		return errors.New("expected a single valid namespace")
	}
	return c.read(ctx, path+"?namespace="+url.QueryEscape(namespace), dest)
}

func (c *Client) Session(ctx context.Context) (Identity, error) {
	var identity Identity
	err := c.read(ctx, "/api/v1/session", &identity)
	return identity, err
}

func (c *Client) Inventory(ctx context.Context, namespace string) (Snapshot, error) {
	var snapshot Snapshot
	err := c.readNamespace(ctx, "/api/v1/inventory", namespace, &snapshot)
	return snapshot, err
}
func (c *Client) Module(ctx context.Context, namespace, module string) (ModuleResult, error) {
	if len(module) > 63 || !label.MatchString(module) {
		return ModuleResult{}, errors.New("invalid module name")
	}
	var result ModuleResult
	err := c.readNamespace(ctx, "/api/v1/modules/"+module, namespace, &result)
	return result, err
}

// Certificate reads one projected certificate using namespaced list access.
// Reject ambiguous results from servers that ignored the name filter.
func (c *Client) Certificate(ctx context.Context, namespace, name string) (ModuleResult, error) {
	if len(namespace) > 63 || !label.MatchString(namespace) || len(name) > 253 {
		return ModuleResult{}, errors.New("expected a namespace and certificate name")
	}
	for _, part := range strings.Split(name, ".") {
		if len(part) > 63 || !label.MatchString(part) {
			return ModuleResult{}, errors.New("invalid certificate name")
		}
	}
	q := url.Values{"namespace": {namespace}, "name": {name}}
	var result ModuleResult
	if err := c.read(ctx, "/api/v1/modules/certificates?"+q.Encode(), &result); err != nil {
		return ModuleResult{}, err
	}
	if result.Module != "certificates" || result.Items == nil || len(result.Items) > 1 || result.Next != "" {
		return ModuleResult{}, errors.New("invalid certificate projection")
	}
	for _, row := range result.Items {
		if row.Kind != "Certificate" || row.Namespace != namespace || row.Name != name {
			return ModuleResult{}, errors.New("unexpected certificate identity")
		}
	}
	return result, nil
}

func (c *Client) readPage(ctx context.Context, ns, kind, cursor string, limit int, dest any) error {
	if len(ns) > 63 || !label.MatchString(ns) {
		return errors.New("expected a single valid namespace")
	}
	q := url.Values{}
	if limit != 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	return c.read(ctx, "/api/v1/namespaces/"+ns+"/"+kind+"?"+q.Encode(), dest)
}

func (c *Client) VMs(ctx context.Context, ns, cursor string, limit int) (VMPage, error) {
	var result VMPage
	err := c.readPage(ctx, ns, "vms", cursor, limit, &result)
	return result, err
}

func (c *Client) Disks(ctx context.Context, ns, cursor string, limit int) (DiskPage, error) {
	var result DiskPage
	err := c.readPage(ctx, ns, "disks", cursor, limit, &result)
	return result, err
}

// Diagnostics reads one VM by immutable identity. Optional sources can return warnings.
func (c *Client) Diagnostics(ctx context.Context, namespace, name, uid string) (VMDiagnostics, error) {
	var report VMDiagnostics
	if len(namespace) > 63 || !label.MatchString(namespace) || len(name) > 253 || uid == "" {
		return report, errors.New("expected a namespace, VM name and UID")
	}
	for _, part := range strings.Split(name, ".") {
		if len(part) > 63 || !label.MatchString(part) {
			return report, errors.New("invalid VM name")
		}
	}
	err := c.read(ctx, "/api/v1/namespaces/"+namespace+"/vms/"+name+"/diagnostics?uid="+url.QueryEscape(uid), &report)
	return report, err
}

// ModuleCapabilities checks inventory access in one namespace without fetching objects.
func (c *Client) ModuleCapabilities(ctx context.Context, namespace, module string) (ModuleCapabilities, error) {
	if len(module) > 63 || !label.MatchString(module) {
		return ModuleCapabilities{}, errors.New("invalid module name")
	}
	var result ModuleCapabilities
	err := c.readNamespace(ctx, "/api/v1/modules/"+module+"/capabilities", namespace, &result)
	return result, err
}
