package app

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/modules"
)

func fixtureRouteProbes(t *testing.T) []RouteProbe {
	t.Helper()
	probes, err := ParseRouteProbes(`[
		{"id":"inside","label":"Service path","location":"internal","namespace":"lab","service":"store","serviceUID":"s-store","url":"http://store.lab.svc.cluster.local/healthz","address":"10.96.2.34","marker":"ready-for-test"},
		{"id":"outside","label":"Ingress path","location":"external","namespace":"lab","service":"store","serviceUID":"s-store","ingress":"shop","ingressUID":"i","url":"https://shop.test/","address":"192.0.2.1","marker":"ready-for-test"}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	return probes
}

func routeCheckRequest(s *Server, h *http.Client, in client.RouteCheckInput, actor string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(in)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/namespaces/lab/operations/route-checks", bytes.NewReader(body))
	r.SetPathValue("ns", "lab")
	r.Header.Set("Authorization", "Bearer private-fixture-token")
	r.Header.Set("Referer", "https://fixture-console.test")
	r.AddCookie(&http.Cookie{Name: "fixture", Value: "private-fixture-cookie"})
	if actor != "" {
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: actor, role: "administrator"}))
	}
	w := httptest.NewRecorder()
	if err := s.routeCheck(w, r, h); err != nil {
		fail(w, err)
	}
	return w
}

func routeProbeFixture(t *testing.T) (*Server, *http.Client, *atomic.Bool) {
	t.Helper()
	recreated := new(atomic.Bool)
	s, h := traceFixture(t, func(r *http.Request) (int, string) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/ingresses/shop"):
			return 200, strings.Replace(traceIngress, `"path":"/"`, `"path":"/","pathType":"Prefix"`, 1)
		case strings.HasSuffix(r.URL.Path, "/services"):
			store := strings.Replace(traceService("store"), `"spec":{`, `"spec":{"type":"ClusterIP","clusterIP":"10.96.2.34",`, 1)
			if recreated.Load() {
				store = strings.Replace(store, `"s-store"`, `"changed-service"`, 1)
			}
			return 200, `{"apiVersion":"v1","kind":"ServiceList","items":[` + store + "," + traceService("cart") + "]}"
		case strings.HasSuffix(r.URL.Path, "/networkpolicies"):
			return 200, `{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicyList","items":[]}`
		}
		return 0, ""
	})
	s.RouteProbes = fixtureRouteProbes(t)
	return s, h, recreated
}

func getFirstCheckOptions(t *testing.T, s *Server, h *http.Client) client.RoutePath {
	t.Helper()
	var got client.RouteDiagnosis
	diagnosticDecode(t, readRouteDiagnosis(s, h, routeFixtureURL), &got)
	for _, path := range got.Paths {
		if path.Path == "/" {
			return path
		}
	}
	t.Fatalf("fixture missing route: %+v", got)
	return client.RoutePath{}
}

func TestRouteCheckScope(t *testing.T) {
	t.Run("F12-B", func(t *testing.T) {
		s, h, _ := routeProbeFixture(t)
		dials := new(atomic.Int32)
		var observedHeaders atomic.Pointer[http.Header]
		inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Clone()
			observedHeaders.Store(&header)
			if r.Method != "GET" || r.Host != "store.lab.svc.cluster.local" || r.URL.Path != "/healthz" {
				t.Errorf("invalid probe request %s %s %s", r.Method, r.Host, r.URL)
			}
			fmt.Fprint(w, "ready-for-test")
		}))
		defer inside.Close()
		outside := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("hostname mismatch sent an HTTP request")
		}))
		outside.Config.ErrorLog = log.New(io.Discard, "", 0)
		outside.StartTLS()
		defer outside.Close()
		roots := x509.NewCertPool()
		roots.AddCert(outside.Certificate())
		if outside.Certificate().VerifyHostname("shop.test") == nil {
			t.Fatal("fixture certificate unexpectedly matches external host")
		}
		requireNewDNS := new(atomic.Bool)
		s.routeProbeIO = routeProbeIO{
			roots: roots,
			resolve: func(_ context.Context, _, host string) ([]netip.Addr, error) {
				if requireNewDNS.Load() {
					return []netip.Addr{netip.MustParseAddr("10.96.2.35")}, nil
				}
				addr := map[string]string{"store.lab.svc.cluster.local.": "10.96.2.34", "shop.test.": "192.0.2.1"}[host]
				if addr == "" {
					t.Errorf("unexpected DNS lookup: %s", host)
					return nil, fmt.Errorf("unexpected DNS lookup")
				}
				return []netip.Addr{netip.MustParseAddr(addr)}, nil
			},
			dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
				dials.Add(1)
				dest := map[string]string{"10.96.2.34:80": inside.Listener.Addr().String(), "192.0.2.1:443": outside.Listener.Addr().String()}[addr]
				if dest == "" {
					t.Errorf("unexpected dial: %s", addr)
					return nil, fmt.Errorf("unexpected dial")
				}
				return (&net.Dialer{}).DialContext(ctx, network, dest)
			},
		}
		path := getFirstCheckOptions(t, s, h)
		if len(path.Checks) != 2 || dials.Load() != 0 {
			t.Fatalf("passive diagnosis performed check or omitted options: %+v", path.Checks)
		}
		in := client.RouteCheckInput{Vantage: path.Checks[0].Id, Selection: path.Checks[0].Selection}
		var result client.RouteCheckResult
		// The signed selection cannot change the probe, identity, or expiry.
		invalid := in
		invalid.Vantage = "outside"
		if got := routeCheckRequest(s, h, invalid, "reader"); got.Code != 409 {
			t.Fatalf("accepted another vantage: %d %s", got.Code, got.Body)
		}
		if got := routeCheckRequest(s, h, in, "other"); got.Code != 409 {
			t.Fatalf("accepted another caller: %d %s", got.Code, got.Body)
		}
		v, ok := openRouteSelection(in.Selection)
		if !ok {
			t.Fatal("fixture selection failed to verify")
		}
		v.Expires = time.Now().Add(-time.Minute).Unix()
		invalid = in
		invalid.Selection = signRouteSelection(v)
		if got := routeCheckRequest(s, h, invalid, "reader"); got.Code != 409 || dials.Load() != 0 {
			t.Fatalf("expired selection caused request: %d %s", got.Code, got.Body)
		}
		diagnosticDecode(t, routeCheckRequest(s, h, in, "reader"), &result)
		if result.Status != "passed" || result.Location != "internal" || result.HttpStatus == nil || *result.HttpStatus != 200 {
			t.Fatalf("inside observation failed: %+v", result)
		}
		if headers := observedHeaders.Load(); headers == nil || headers.Get("Cookie") != "" || headers.Get("Authorization") != "" || headers.Get("Referer") != "" {
			t.Fatalf("unexpected forwarded headers")
		}
		in = client.RouteCheckInput{Vantage: path.Checks[1].Id, Selection: path.Checks[1].Selection}
		result = client.RouteCheckResult{}
		diagnosticDecode(t, routeCheckRequest(s, h, in, "reader"), &result)
		if result.Status != "failed" || result.Location != "external" || result.Outcome != "tls" || result.HttpStatus != nil {
			t.Fatalf("client TLS failure was ignored: %+v", result)
		}
		requireNewDNS.Store(true)
		result = client.RouteCheckResult{}
		diagnosticDecode(t, routeCheckRequest(s, h, in, "reader"), &result)
		if dials.Load() != 2 || result.Outcome != "dns" || result.Status != "failed" {
			t.Fatalf("different DNS answer was accepted: %+v, %d dials", result, dials.Load())
		}
		// Disabled and denied paths issue no network requests.
		s.RouteProbes = nil
		if got := routeCheckRequest(s, h, in, "reader"); got.Code != 404 {
			t.Fatalf("disabled checks accepted: %d", got.Code)
		}
		s.RouteProbes = fixtureRouteProbes(t)
		s.Mode = "managed"
		s.Managed = &Managed{namespaces: []string{"other"}}
		if got := routeCheckRequest(s, h, in, "reader"); got.Code != 403 || dials.Load() != 2 {
			t.Fatalf("out of scope route check: %d", got.Code)
		}
	})
}

func TestRouteRecheck(t *testing.T) {
	t.Run("F12-C", func(t *testing.T) {
		s, h, recreated := routeProbeFixture(t)
		dials := new(atomic.Int32)
		mode := new(atomic.Int32)
		app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch mode.Load() {
			case 0:
				http.Error(w, "private-fixture-error", http.StatusServiceUnavailable)
			case 1:
				fmt.Fprint(w, "ready-for-test")
			case 2:
				fmt.Fprint(w, "private-fixture-healthy-wrong-app")
			case 3:
				http.Redirect(w, r, "http://redirect.invalid/secret", 302)
			}
		}))
		defer app.Close()
		s.routeProbeIO = routeProbeIO{
			resolve: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("10.96.2.34")}, nil
			},
			dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				dials.Add(1)
				return (&net.Dialer{}).DialContext(ctx, network, app.Listener.Addr().String())
			},
		}
		path := getFirstCheckOptions(t, s, h)
		if len(path.Checks) != 2 {
			t.Fatalf("fixture checks missing: %+v", path.Checks)
		}
		in := client.RouteCheckInput{Vantage: path.Checks[0].Id, Selection: path.Checks[0].Selection}
		for i, outcome := range []string{"status", "response", "marker", "redirect"} {
			mode.Store(int32(i))
			var result client.RouteCheckResult
			w := routeCheckRequest(s, h, in, "reader")
			diagnosticDecode(t, w, &result)
			if result.Outcome != outcome || (result.Status == "passed") != (i == 1) || strings.Contains(w.Body.String(), "private-fixture") || strings.Contains(w.Body.String(), "redirect.invalid") {
				t.Fatalf("unexpected response for %s: %s", outcome, w.Body)
			}
		}
		recreated.Store(true)
		w := routeCheckRequest(s, h, in, "reader")
		if dials.Load() != 4 || w.Code != 409 {
			t.Fatalf("replaced Service ran the old check: %d, probes %d", w.Code, dials.Load())
		}
	})
}

func TestRouteProbeDisabledAtHTTPBoundary(t *testing.T) {
	s, _, _ := routeProbeFixture(t)
	s.Modules, _ = modules.New("")
	if err := s.Modules.Disable("workloads"); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/namespaces/lab/operations/route-checks", strings.NewReader("{}"))
	r.Host = "localhost"
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatalf("disabled workloads still served check route: %d %s", w.Code, w.Body)
	}
}

func TestRouteProbeConfiguration(t *testing.T) {
	p := fixtureRouteProbes(t)[0]
	for name, edit := range map[string]func(*RouteProbe){
		"credentials":   func(p *RouteProbe) { p.URL = "http://u:p@store.lab.svc.cluster.local/healthz" },
		"foreignHost":   func(p *RouteProbe) { p.URL = "http://other.lab.svc.cluster.local/healthz" },
		"query":         func(p *RouteProbe) { p.URL += "?unapproved=1" },
		"backtrack":     func(p *RouteProbe) { p.URL += "/../admin" },
		"linkLocal":     func(p *RouteProbe) { p.Address = "169.254.42.2" },
		"loopback":      func(p *RouteProbe) { p.Address = "127.0.0.1" },
		"reservedScope": func(p *RouteProbe) { p.Namespace = "kube-system" },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := p
			edit(&invalid)
			raw, _ := json.Marshal([]RouteProbe{invalid})
			if parsed, err := ParseRouteProbes(string(raw)); err == nil || len(parsed) != 0 {
				t.Fatalf("unsafe probe configuration accepted: %+v", parsed)
			}
		})
	}
}

func TestRouteProbeTimeout(t *testing.T) {
	probe := fixtureRouteProbes(t)[0]
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Millisecond))
	defer cancel()
	result := runRouteProbe(ctx, "fixture", probe, routeProbeIO{
		resolve: func(ctx context.Context, _, _ string) ([]netip.Addr, error) { return nil, ctx.Err() },
		dial: func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("timed-out resolution reached the dialer")
			return nil, nil
		},
	})
	if result.Status != "unknown" || result.Outcome != "timeout" || result.HttpStatus != nil {
		t.Fatalf("timeout was interpreted as completed evidence: %+v", result)
	}
}
