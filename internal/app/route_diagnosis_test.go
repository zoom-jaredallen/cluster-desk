package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
)

const routeFixtureURL = "/api/v1/namespaces/lab/operations/route-diagnosis?kind=Ingress&name=shop&uid=i"

func readRouteDiagnosis(s *Server, h *http.Client, target string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r.SetPathValue("ns", "lab")
	r.Header.Set("Authorization", "Bearer private-fixture-token")
	r.Header.Set("Referer", "https://fixture-console.test")
	r.AddCookie(&http.Cookie{Name: "fixture", Value: "private-fixture-cookie"})
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "reader", role: "administrator"}))
	w := httptest.NewRecorder()
	if err := s.routeDiagnosis(w, r, h); err != nil {
		fail(w, err)
	}
	return w
}

func TestRouteEvidence(t *testing.T) {
	t.Run("F12-A", func(t *testing.T) {
		s, h := traceFixture(t, func(r *http.Request) (int, string) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/endpointslices"):
				return 200, `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSliceList","items":[` +
					strings.Replace(traceSlice("store", true), `"port":8080`, `"port":8081`, 1) + "," + traceSlice("cart", true) + "]}"
			case strings.HasSuffix(r.URL.Path, "/pods"):
				return 200, `{"apiVersion":"v1","kind":"PodList","items":[` +
					tracePod("store", "True") + "," + tracePod("cart", "True") + "]}"
			case strings.HasSuffix(r.URL.Path, "/networkpolicies"):
				return 403, `{}`
			}
			return 0, ""
		})

		var out client.RouteDiagnosis
		diagnosticDecode(t, readRouteDiagnosis(s, h, routeFixtureURL), &out)
		if out.Root.UID != "i" || len(out.Paths) != 3 {
			t.Fatalf("incorrect diagnostic root or paths: %+v", out)
		}
		for _, p := range out.Paths {
			if len(p.Checks) != 0 {
				t.Fatalf("active checks enabled by default: %+v", p.Checks)
			}
			if !slices.ContainsFunc(p.Hops, func(h client.RouteHop) bool { return h.Kind == "policy" && h.State == "unknown" }) {
				t.Fatalf("missing unknown policy observation: %+v", p)
			}
			if p.Path == "/cart" && p.Health != "ready" || p.Path != "/cart" && (p.Health != "failed" || p.FirstFailure != "service") {
				t.Fatalf("incorrect path status: %+v", p)
			}
		}
		if w := readRouteDiagnosis(s, h, strings.Replace(routeFixtureURL, "uid=i", "uid=old", 1)); w.Code != http.StatusConflict {
			t.Fatalf("replaced ingress accepted: %d %s", w.Code, w.Body)
		}
	})
}

func TestRouteEvidenceDeployment(t *testing.T) {
	const zone = "/api/v1/namespaces/lab/operations/route-diagnosis?"
	s, h := traceFixture(t, func(r *http.Request) (int, string) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/deployments/store"):
			return 200, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"store","namespace":"lab","uid":"d-store","resourceVersion":"2"},"spec":{"replicas":1,"template":{"metadata":{"labels":{"app":"store"}}}}}`
		case strings.HasSuffix(r.URL.Path, "/replicasets"):
			return 200, `{"apiVersion":"apps/v1","kind":"ReplicaSetList","items":[]}`
		case strings.HasSuffix(r.URL.Path, "/ingresses"):
			return 200, `{"apiVersion":"networking.k8s.io/v1","kind":"IngressList","items":[` + traceIngress + "]}"
		case strings.HasSuffix(r.URL.Path, "/services/store"):
			return 200, strings.Replace(traceService("store"), "{", `{"apiVersion":"v1","kind":"Service",`, 1)
		case strings.HasSuffix(r.URL.Path, "/networkpolicies"):
			return 200, `{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicyList","items":[]}`
		}
		return 0, ""
	})
	for _, root := range []string{"kind=Deployment&name=store&uid=d-store", "kind=Service&name=store&uid=s-store"} {
		var out client.RouteDiagnosis
		diagnosticDecode(t, readRouteDiagnosis(s, h, zone+root), &out)
		if len(out.Paths) != 3 {
			t.Fatalf("related Service and Ingress routes are missing: %+v", out)
		}
		for _, path := range out.Paths {
			if path.Path == "/cart" || path.Health != "ready" {
				t.Fatalf("unrelated or non-ready path: %+v", path)
			}
		}
	}
}
