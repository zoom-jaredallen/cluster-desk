package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	strict "sigs.k8s.io/json"
)

const (
	routeCheckTTL   = 2 * time.Minute
	routeProbeLimit = 4
)

var (
	routeCheckKey = []byte(rand.Text())
	routeSlots    = make(chan struct{}, routeProbeLimit)
)

// RouteProbe binds one operator-controlled health URL to an exact Kubernetes
// Service. External checks also require an exact Ingress. The observer is
// this Cluster Desk instance. No caller supplies addresses, paths or headers.
type RouteProbe struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Location   string `json:"location"`
	Namespace  string `json:"namespace"`
	Service    string `json:"service"`
	ServiceUID string `json:"serviceUID"`
	Ingress    string `json:"ingress,omitempty"`
	IngressUID string `json:"ingressUID,omitempty"`
	URL        string `json:"url"`
	Address    string `json:"address"`
	Marker     string `json:"marker,omitempty"`
}

func ParseRouteProbes(raw string) ([]RouteProbe, error) {
	if raw == "" {
		return nil, nil
	}
	bad := errors.New("invalid CLUSTERDESK_ROUTE_PROBES: use unique IDs, exact resource identities and pinned HTTP(S) health targets")
	if len(raw) > 64<<10 {
		return nil, bad
	}
	var out []RouteProbe
	if mismatches, err := strict.UnmarshalStrict([]byte(raw), &out); err != nil || len(mismatches) > 0 || out == nil || len(out) > 32 {
		return nil, bad
	}
	ids := map[string]bool{}
	for _, probe := range out {
		if ids[probe.ID] || !validRouteProbe(probe) {
			return nil, bad
		}
		ids[probe.ID] = true
	}
	return out, nil
}

func routeAddress(raw string) bool {
	ip, err := netip.ParseAddr(raw)
	return err == nil && ip.Zone() == "" && ip.Unmap().IsGlobalUnicast()
}

func routePort(u *url.URL) int {
	if v := u.Port(); v != "" {
		port, _ := strconv.Atoi(v)
		return port
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

func validRouteProbe(p RouteProbe) bool {
	u, err := url.Parse(p.URL)
	if err != nil || !kube.Label(p.ID) || len(p.Label) == 0 || len(p.Label) > 80 || !kube.Label(p.Namespace) ||
		reservedNamespace(p.Namespace) || !kube.Label(p.Service) || !deliveryIdentityToken(p.ServiceUID) ||
		!routeAddress(p.Address) || len(p.Marker) > 128 || len(p.URL) > 1000 ||
		(u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Host == "" || u.Opaque != "" || u.RawQuery != "" ||
		u.Fragment != "" || u.RawPath != "" || u.ForceQuery || !safeRouteProbePath(u.Path) ||
		routePort(u) < 1 || routePort(u) > 65535 {
		return false
	}
	host := u.Hostname()
	switch p.Location {
	case "internal":
		svc := p.Service + "." + p.Namespace + ".svc"
		return p.Ingress == "" && p.IngressUID == "" &&
			(host == p.Address || (validDNSHost(host) && (host == svc || strings.HasPrefix(host, svc+"."))))
	case "external":
		return storageValidName(p.Ingress) && deliveryIdentityToken(p.IngressUID) &&
			u.Scheme == "https" && routePort(u) == 443 && validDNSHost(host) && strings.Contains(host, ".") &&
			strings.ContainsAny(host[strings.LastIndexByte(host, '.')+1:], "abcdefghijklmnopqrstuvwxyz") &&
			!dnsWithin(host, "localhost") && !dnsWithin(host, "svc") && !dnsWithin(host, "cluster.local")
	}
	return false
}

func safeRouteProbePath(path string) bool {
	if path == "" {
		return true
	}
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "\\?#%") || strings.Contains(path, "//") {
		return false
	}
	for _, component := range strings.Split(path, "/") {
		if component == "." || component == ".." {
			return false
		}
	}
	return true
}

func routeProbeMatches(p RouteProbe, ns string, row diagnosedRoute) bool {
	svc := row.service
	if !validRouteProbe(p) || p.Namespace != ns || svc == nil || p.Service != svc.Name || p.ServiceUID != string(svc.UID) ||
		svc.DeletionTimestamp != nil || len(svc.Service.Selector) == 0 || svc.Service.Type == core.ServiceTypeExternalName ||
		row.port.Protocol != core.ProtocolTCP || row.port.Port < 1 {
		return false
	}
	u, _ := url.Parse(p.URL)
	if p.Location == "internal" {
		return routePort(u) == int(row.port.Port) &&
			(svc.Service.ClusterIP == p.Address || slices.Contains(svc.Service.ClusterIPs, p.Address))
	}
	in := row.ingress
	if in == nil || in.DeletionTimestamp != nil || p.Ingress != in.Name || p.IngressUID != string(in.UID) ||
		row.path.Host != u.Hostname() || row.path.Protocol != "HTTPS" || row.path.Path == "" || !safeRouteProbePath(row.path.Path) {
		return false
	}
	path := u.Path
	if path == "" {
		path = "/"
	}
	switch row.pathType {
	case networking.PathTypeExact:
		return path == row.path.Path
	case networking.PathTypePrefix:
		prefix := strings.TrimSuffix(row.path.Path, "/")
		return path == prefix || strings.HasPrefix(path, prefix+"/")
	}
	return false
}

type routeSelection struct {
	Expires   int64     `json:"expires"`
	Scope     string    `json:"scope"`
	Namespace string    `json:"namespace"`
	Root      routeRoot `json:"root"`
	Path      string    `json:"path"`
	Vantage   string    `json:"vantage"`
	Revision  string    `json:"revision"`
}

func signRouteSelection(v routeSelection) string {
	data, _ := json.Marshal(v)
	h := hmac.New(sha256.New, routeCheckKey)
	_, _ = h.Write(data)
	return base64.RawURLEncoding.EncodeToString(data) + "." + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func openRouteSelection(raw string) (routeSelection, bool) {
	var v routeSelection
	payload, sig, ok := strings.Cut(raw, ".")
	if !ok || len(raw) > 2400 {
		return v, false
	}
	data, e1 := base64.RawURLEncoding.DecodeString(payload)
	got, e2 := base64.RawURLEncoding.DecodeString(sig)
	if e1 != nil || e2 != nil {
		return v, false
	}
	h := hmac.New(sha256.New, routeCheckKey)
	_, _ = h.Write(data)
	if !hmac.Equal(got, h.Sum(nil)) || json.Unmarshal(data, &v) != nil || v.Expires < time.Now().Unix() || !routeRootValid(v.Root) {
		return v, false
	}
	return v, true
}

func (s *Server) routeCheckScope(r *http.Request) string {
	p := s.principal(r)
	token := sha256.Sum256([]byte(s.Sessions.Token(r)))
	return lbToken([]any{"route-check:v1", s.Cluster.Base, s.Mode, p.actor, p.role, token})
}

func routeRevision(row diagnosedRoute, p RouteProbe) string {
	rv := ""
	if row.ingress != nil {
		rv = row.ingress.ResourceVersion
	}
	return lbToken([]any{row.root.ResourceVersion, row.service.ResourceVersion, rv, p})
}

func (s *Server) canCheckRoute(r *http.Request) bool {
	return s.Mode == "local" || s.Mode == "managed" && s.principal(r).role == "administrator"
}

func (s *Server) routeCheckOptions(r *http.Request, ns string, root routeRoot, row diagnosedRoute) []client.RouteCheckOption {
	options := []client.RouteCheckOption{}
	if !s.canCheckRoute(r) {
		return options
	}
	for _, p := range s.RouteProbes {
		if !routeProbeMatches(p, ns, row) {
			continue
		}
		selection := routeSelection{
			Expires: time.Now().Add(routeCheckTTL).Unix(), Scope: s.routeCheckScope(r),
			Namespace: ns, Root: root, Path: row.path.Id, Vantage: p.ID, Revision: routeRevision(row, p),
		}
		options = append(options, client.RouteCheckOption{Id: p.ID, Label: p.Label + " · from Cluster Desk", Location: p.Location, Selection: signRouteSelection(selection)})
	}
	return options
}

func (s *Server) routeCheck(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns := r.PathValue("ns")
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	if !s.canCheckRoute(r) {
		return kube.E(403, "Only an administrator can run a client check.")
	}
	if len(s.RouteProbes) == 0 {
		return kube.E(404, "Client checks are disabled.")
	}
	var in client.RouteCheckInput
	if err := decodeLimit(w, r, &in, 4<<10); err != nil {
		return err
	}
	v, ok := openRouteSelection(in.Selection)
	if !ok || v.Scope != s.routeCheckScope(r) || v.Namespace != ns || v.Vantage != in.Vantage {
		return kube.E(409, "The check selection expired or changed. Refresh route diagnosis.")
	}
	select {
	case routeSlots <- struct{}{}:
		defer func() { <-routeSlots }()
	default:
		return kube.E(429, "Client checks are busy. Try again shortly.")
	}
	_, routes, err := s.diagnoseRoutes(r, h, ns, v.Root)
	if err != nil {
		return err
	}
	for _, row := range routes {
		if row.path.Id != v.Path {
			continue
		}
		for _, probe := range s.RouteProbes {
			if probe.ID == v.Vantage && routeProbeMatches(probe, ns, row) && routeRevision(row, probe) == v.Revision {
				result := runRouteProbe(r.Context(), row.path.Id, probe, s.routeProbeIO)
				w.Header().Set("Cache-Control", "no-store")
				output(w, 200, result)
				return nil
			}
		}
	}
	return kube.E(409, "The route changed. Refresh route diagnosis before checking it.")
}

// The default transport shares no Kubernetes client, credentials, proxy,
// redirect policy, cookies or connections. Tests can supply an isolated
// resolver and dialer to exercise the exact transport without real services.
type routeProbeIO struct {
	roots   *x509.CertPool
	resolve func(context.Context, string, string) ([]netip.Addr, error)
	dial    func(context.Context, string, string) (net.Conn, error)
}

func runRouteProbe(ctx context.Context, pathID string, probe RouteProbe, ioc routeProbeIO) client.RouteCheckResult {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result := client.RouteCheckResult{PathId: pathID, Vantage: probe.ID, Location: probe.Location, Status: "unknown", Outcome: "unavailable"}
	observe := func(status, outcome string) client.RouteCheckResult {
		result.Status, result.Outcome = status, outcome
		result.ElapsedMs = int(time.Since(start).Milliseconds())
		result.ObservedAt = time.Now().UTC().Format(time.RFC3339)
		return result
	}
	u, err := url.Parse(probe.URL)
	if err != nil {
		return observe("unknown", "unavailable")
	}
	pinned, err := netip.ParseAddr(probe.Address)
	if err != nil {
		return observe("unknown", "unavailable")
	}
	if _, err := netip.ParseAddr(u.Hostname()); err != nil {
		resolve := ioc.resolve
		if resolve == nil {
			resolve = net.DefaultResolver.LookupNetIP
		}
		// An absolute DNS name avoids the observer's search suffix expansion.
		addresses, err := resolve(ctx, "ip", u.Hostname()+".")
		if err != nil || len(addresses) == 0 {
			if ctx.Err() == context.DeadlineExceeded {
				return observe("unknown", "timeout")
			}
			return observe("failed", "dns")
		}
		for _, address := range addresses {
			if address.Unmap() != pinned.Unmap() {
				return observe("failed", "dns")
			}
		}
	}
	dial := ioc.dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dial(ctx, network, net.JoinHostPort(pinned.String(), strconv.Itoa(routePort(u))))
		},
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname(), RootCAs: ioc.roots},
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: 16 << 10,
	}
	defer transport.CloseIdleConnections()
	observer := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return observe("unknown", "unavailable")
	}
	res, err := observer.Do(req)
	if err != nil {
		var verify *tls.CertificateVerificationError
		switch {
		case errors.As(err, &verify):
			return observe("failed", "tls")
		case ctx.Err() == context.DeadlineExceeded:
			return observe("unknown", "timeout")
		default:
			return observe("failed", "connection")
		}
	}
	defer res.Body.Close()
	result.HttpStatus = &res.StatusCode
	switch {
	case res.StatusCode >= 300 && res.StatusCode < 400:
		return observe("failed", "redirect")
	case res.StatusCode < 200 || res.StatusCode >= 300:
		return observe("failed", "status")
	case probe.Marker == "":
		return observe("passed", "response")
	default:
		const maxMarkerBody = 4096
		data, err := io.ReadAll(io.LimitReader(res.Body, maxMarkerBody+1))
		if err != nil || len(data) > maxMarkerBody {
			return observe("unknown", "unavailable")
		}
		if !bytes.Contains(data, []byte(probe.Marker)) {
			return observe("failed", "marker")
		}
		return observe("passed", "response")
	}
}
