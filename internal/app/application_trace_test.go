package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

const traceURL = "/api/v1/namespaces/lab/operations/application-trace?kind=Ingress&name=shop&uid=i"
const traceIngress = `{"apiVersion":"networking.k8s.io/v1","kind":"Ingress","metadata":{"name":"shop","namespace":"lab","uid":"i","resourceVersion":"3"},"spec":{"tls":[{"hosts":["shop.test"],"secretName":"private-fixture-key"}],"rules":[{"host":"shop.test","http":{"paths":[
 {"path":"/","backend":{"service":{"name":"store","port":{"number":80}}}},
 {"path":"/again","backend":{"service":{"name":"store","port":{"name":"http"}}}},
 {"path":"/cart","backend":{"service":{"name":"cart","port":{"number":80}}}}
 ]}}]}}`

func traceFixture(t *testing.T, change func(*http.Request) (int, string)) (*Server, *http.Client) {
	t.Helper()
	k := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" || !strings.Contains(r.URL.Path, "/namespaces/lab/") || strings.Contains(r.URL.Path, "/secrets") {
			t.Errorf("unexpected access %s %s", r.Method, r.URL.Path)
		}
		if change != nil {
			if code, body := change(r); code != 0 {
				w.WriteHeader(code)
				fmt.Fprint(w, body)
				return
			}
		}
		resource := strings.Split(r.URL.Path, "/namespaces/lab/")[1]
		if resource == "ingresses/shop" {
			fmt.Fprint(w, traceIngress)
			return
		}
		if r.URL.Query().Get("limit") == "" {
			t.Error("unbounded list")
		}
		list := func(version, kind, rows string) {
			fmt.Fprintf(w, `{"apiVersion":%q,"kind":"%sList","items":[%s]}`, version, kind, rows)
		}
		switch resource {
		case "services":
			list("v1", "Service", traceService("store")+","+traceService("cart"))
		case "endpointslices":
			list("discovery.k8s.io/v1", "EndpointSlice", traceSlice("store", true)+","+traceSlice("cart", false))
		case "pods":
			list("v1", "Pod", tracePod("store", "True")+","+tracePod("cart", "False"))
		case "certificates":
			list("cert-manager.io/v1", "Certificate", `{"metadata":{"namespace":"lab","name":"cert","uid":"tls","resourceVersion":"7","generation":1},"spec":{"secretName":"private-fixture-key"},"status":{"conditions":[{"type":"Ready","status":"True","observedGeneration":1}]}}`)
		default:
			t.Errorf("unexpected resource %s", resource)
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(k.Close)
	return &Server{Cluster: &kube.Connection{Base: k.URL}, Mode: "local"}, k.Client()
}
func traceService(n string) string {
	return fmt.Sprintf(`{"metadata":{"name":"%[1]s","namespace":"lab","uid":"s-%[1]s","resourceVersion":"2"},"spec":{"selector":{"app":"%[1]s"},"ports":[{"protocol":"TCP","name":"http","port":80,"targetPort":8080}]}}`, n)
}
func traceSlice(n string, ready bool) string {
	return fmt.Sprintf(`{"metadata":{"name":"%[1]s-1","namespace":"lab","uid":"sl-%[1]s","resourceVersion":"1","labels":{"kubernetes.io/service-name":"%[1]s","endpointslice.kubernetes.io/managed-by":"endpointslice-controller.k8s.io"},"ownerReferences":[{"apiVersion":"v1","kind":"Service","controller":true,"name":"%[1]s","uid":"s-%[1]s"}]},"ports":[{"name":"http","protocol":"TCP","port":8080}],"endpoints":[{"addresses":["10.1.0.1"],"conditions":{"ready":%[2]t},"targetRef":{"namespace":"lab","kind":"Pod","name":"%[1]s","uid":"p-%[1]s"}}]}`, n, ready)
}
func tracePod(n, status string) string {
	return fmt.Sprintf(`{"metadata":{"name":"%[1]s","namespace":"lab","uid":"p-%[1]s","resourceVersion":"2","labels":{"app":"%[1]s"}},"spec":{"containers":[{"name":"app","env":[{"name":"KEY","value":"private-fixture"}],"readinessProbe":{"httpGet":{"port":8080}}}]},"status":{"podIP":"10.1.0.1","conditions":[{"type":"Ready","status":%[2]q,"message":"private-fixture"}]}}`, n, status)
}

func runTrace(s *Server, h *http.Client, url string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", url, nil)
	r.SetPathValue("ns", "lab")
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "reader", role: "viewer"}))
	w := httptest.NewRecorder()
	if err := s.applicationTrace(w, r, h); err != nil {
		fail(w, err)
	}
	return w
}
func TestApplicationTracePerPath(t *testing.T) {
	s, h := traceFixture(t, nil)
	var out struct {
		Nodes []struct{ Kind, Name string }
		Paths []struct{ Label, Health, Reason, FirstFailure string }
	}
	diagnosticDecode(t, runTrace(s, h, traceURL), &out)
	if len(out.Nodes) != 8 || len(out.Paths) != 3 {
		t.Fatalf("expected one certificate, two services, two slices, two pods, one ingress and three routes: %+v", out)
	}
	for _, p := range out.Paths {
		if p.Label == "shop.test/cart" {
			if p.FirstFailure != "Pod/p-cart" || p.Health != "failed" || !strings.Contains(p.Reason, "readiness") {
				t.Fatal(p)
			}
		} else if p.Health != "ready" || p.FirstFailure != "" {
			t.Fatal(p)
		}
	}
}
func TestApplicationTraceScopeAndReplacement(t *testing.T) {
	s, h := traceFixture(t, nil)
	if w := runTrace(s, h, traceURL+"-old"); w.Code != 409 {
		t.Fatal(w.Code)
	}
	s.Mode = "managed"
	s.Managed = &Managed{namespaces: []string{"elsewhere"}}
	if w := runTrace(s, h, traceURL); w.Code != 403 {
		t.Fatal(w.Code)
	}
}
func TestApplicationTraceSelectorAndDeniedCertificate(t *testing.T) {
	s, h := traceFixture(t, func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/certificates") {
			return 403, "private-fixture"
		}
		if strings.HasSuffix(r.URL.Path, "/pods") {
			return 200, `{"apiVersion":"v1","kind":"PodList","items":[` + tracePod("store", "True") + `]}`
		}
		if strings.HasSuffix(r.URL.Path, "/endpointslices") {
			return 200, `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSliceList","items":[` + traceSlice("store", true) + `]}`
		}
		return 0, ""
	})
	w := runTrace(s, h, traceURL)
	var result map[string]json.RawMessage
	diagnosticDecode(t, w, &result)
	if !strings.Contains(string(result["paths"]), "selector") || !strings.Contains(string(result["warnings"]), "denied") || string(result["state"]) != "\"partial\"" {
		t.Fatal(w.Body)
	}
}

func TestApplicationTraceBatchAndContinuation(t *testing.T) {
	var calls atomic.Int32
	s, h := traceFixture(t, func(r *http.Request) (int, string) {
		calls.Add(1)
		if strings.HasSuffix(r.URL.Path, "/services/cart") {
			return 200, `{"apiVersion":"v1","kind":"Service",` + traceService("cart")[1:]
		}
		if !strings.HasSuffix(r.URL.Path, "/pods") {
			return 0, ""
		}
		if r.URL.Query().Get("limit") != "100" {
			t.Error("pod page must be bounded")
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("continue"))
		next := ""
		if page < 4 {
			next = strconv.Itoa(page + 1)
		}
		rows := []string{}
		for i := 0; i < 100; i++ {
			name := fmt.Sprintf("cart-%03d", page*100+i)
			rows = append(rows, strings.Replace(tracePod(name, "True"), `"app":"`+name+`"`, `"app":"cart"`, 1))
		}
		return 200, fmt.Sprintf(`{"apiVersion":"v1","kind":"PodList","metadata":{"continue":%q},"items":[%s]}`, next, strings.Join(rows, ","))
	})
	target := "/api/v1/namespaces/lab/operations/application-trace?kind=Service&name=cart&uid=s-cart"
	var first, second client.ApplicationTrace
	w := runTrace(s, h, target)
	diagnosticDecode(t, w, &first)
	if len(first.Nodes) != 50 || first.Continue == "" || calls.Load() != 7 || w.Body.Len() > 512<<10 {
		t.Fatalf("nodes=%d cursor=%q calls=%d bytes=%d", len(first.Nodes), first.Continue, calls.Load(), w.Body.Len())
	}
	diagnosticDecode(t, runTrace(s, h, target+"&continue="+first.Continue), &second)
	if len(second.Nodes) != 50 || first.Nodes[49].Id == second.Nodes[0].Id || first.Continue == second.Continue || calls.Load() != 14 {
		t.Fatal("continuation did not advance")
	}
	if w := runTrace(s, h, target+"&limit=100&continue="+first.Continue); w.Code != 409 {
		t.Error("accepted altered query")
	}
	if w := runTrace(s, h, target+"&limit=101"); w.Code != 400 {
		t.Error("accepted oversized page")
	}
}

func TestApplicationTraceControllerChainAndOptionalReads(t *testing.T) {
	for _, test := range []struct {
		name, owner string
		verified    bool
	}{
		{"valid", "deploy", true}, {"replaced", "old", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, h := traceFixture(t, func(r *http.Request) (int, string) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/pods/cart"):
					return 200, `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"cart","namespace":"lab","uid":"p-cart","resourceVersion":"1","labels":{"app":"cart"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"cart-rs","uid":"rs","controller":true}]},"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"private-fixture-claim"}}]}}`
				case strings.HasSuffix(r.URL.Path, "/replicasets"):
					return 200, fmt.Sprintf(`{"apiVersion":"apps/v1","kind":"ReplicaSetList","items":[{"metadata":{"name":"cart-rs","namespace":"lab","uid":"rs","resourceVersion":"2","ownerReferences":[{"apiVersion":"apps/v1","kind":"Deployment","controller":true,"name":"shop","uid":%q}]}}]}`, test.owner)
				case strings.HasSuffix(r.URL.Path, "/deployments"):
					return 200, `{"apiVersion":"apps/v1","kind":"DeploymentList","items":[{"metadata":{"name":"shop","namespace":"lab","uid":"deploy","resourceVersion":"2","labels":{"app":"cart","kustomize.toolkit.fluxcd.io/name":"private-fixture-flux","kustomize.toolkit.fluxcd.io/namespace":"lab"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","controller":true,"name":"cart-rs","uid":"rs"}]}},{"metadata":{"namespace":"lab","name":"private-fixture-copy","uid":"duplicate","resourceVersion":"3","labels":{"app":"cart"}}}]}`
				case strings.HasSuffix(r.URL.Path, "/persistentvolumeclaims"), strings.HasSuffix(r.URL.Path, "/kustomizations"):
					return 403, "private-fixture"
				}
				return 0, ""
			})
			var out client.ApplicationTrace
			w := runTrace(s, h, "/api/v1/namespaces/lab/operations/application-trace?kind=Pod&name=cart&uid=p-cart")
			diagnosticDecode(t, w, &out)
			if strings.Contains(w.Body.String(), "Deployment/deploy") != test.verified || !strings.Contains(w.Body.String(), "PersistentVolumeClaim access denied") || out.State != "partial" {
				t.Fatal(w.Body)
			}
			if test.verified && (!strings.Contains(w.Body.String(), "cyclic") || !strings.Contains(w.Body.String(), "Kustomization access denied")) {
				t.Fatal(w.Body)
			}
		})
	}
}

func TestApplicationTraceBadSnapshots(t *testing.T) {
	for _, test := range []struct{ name, resource, body, want string }{
		{"wrong UID", "endpointslices", `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSliceList","items":[` + strings.Replace(traceSlice("cart", true), "p-cart", "old", 1) + `]}`, "Endpoint identity is inconsistent"},
		{"foreign pod", "pods", `{"apiVersion":"v1","kind":"PodList","items":[` + strings.Replace(tracePod("private-fixture-foreign", "True"), "lab", "other", 1) + `]}`, "Pod inventory is inconsistent"},
		{"incomplete readiness", "endpointslices", `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSliceList","items":[` + strings.Replace(traceSlice("cart", true), `"ready":true`, "", 1) + `]}`, "readiness is unknown"},
		{"wrong backend port", "ingresses/shop", strings.Replace(traceIngress, `"number":80`, `"number":81`, 1), "Backend TCP port does not match"},
		{"external", "services", `{"apiVersion":"v1","kind":"ServiceList","items":[` + strings.Replace(traceService("cart"), `"selector":`, `"type":"ExternalName","selector":`, 1) + `]}`, "External or selectorless"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, h := traceFixture(t, func(r *http.Request) (int, string) {
				if strings.HasSuffix(r.URL.Path, "/"+test.resource) {
					return 200, test.body
				}
				return 0, ""
			})
			var out client.ApplicationTrace
			w := runTrace(s, h, traceURL)
			diagnosticDecode(t, w, &out)
			if !strings.Contains(w.Body.String(), test.want) {
				t.Fatal(w.Body)
			}
		})
	}
}

func TestApplicationTraceDeniedAndCancelled(t *testing.T) {
	s, h := traceFixture(t, func(r *http.Request) (int, string) { return 403, "private-fixture" })
	if w := runTrace(s, h, traceURL); w.Code != 403 || strings.Contains(w.Body.String(), "private-fixture") {
		t.Fatal(w.Code, w.Body)
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		ctx, cancel := context.WithCancel(context.Background())
		if cause == context.DeadlineExceeded {
			cancel()
			ctx, cancel = context.WithDeadline(context.Background(), time.Time{})
		}
		cancel()
		r := httptest.NewRequestWithContext(ctx, "GET", traceURL, nil)
		r.SetPathValue("ns", "lab")
		if err := s.applicationTrace(httptest.NewRecorder(), r, h); !errors.Is(err, cause) {
			t.Errorf("got %v, expected %v", err, cause)
		}
	}
}

func TestApplicationTraceFailureVisibleOnFirstPage(t *testing.T) {
	s, h := traceFixture(t, nil)
	var out client.ApplicationTrace
	diagnosticDecode(t, runTrace(s, h, traceURL+"&limit=4"), &out)
	if out.Nodes[0].Id != out.Root || !slices.ContainsFunc(out.Nodes, func(node client.ApplicationTraceNode) bool { return node.Id == "Pod/p-cart" }) {
		t.Fatal("failed branch was paged out", out)
	}
}
func TestApplicationTraceDisabledAndCaller(t *testing.T) {
	s, h := traceFixture(t, func(r *http.Request) (int, string) {
		if r.Header.Get("Authorization") != "Bearer scoped" || strings.Contains(r.URL.Path, "/certificates") {
			t.Errorf("unexpected caller or disabled read %s", r.URL.Path)
		}
		return 0, ""
	})
	s.Cluster.Transport = h.Transport
	s.Mode = "cluster"
	s.Modules, _ = modules.New("")
	if err := s.Modules.Disable("certificates,gitops"); err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	for _, tc := range []struct {
		method, auth string
		want         int
	}{{"GET", "", 401}, {"GET", "Bearer scoped", 200}, {"POST", "Bearer scoped", 404}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, traceURL, nil)
		r.Header.Set("Authorization", tc.auth)
		r.Header.Set("X-ClusterDesk-Request", "1")
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatal(tc.method, w.Code, w.Body)
		}
	}
}
func TestApplicationTraceScaledDown(t *testing.T) {
	s, h := traceFixture(t, func(r *http.Request) (int, string) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/services/cart"):
			return 200, `{"apiVersion":"v1","kind":"Service",` + strings.Replace(traceService("cart")[1:], `"metadata":{`, `"metadata":{"ownerReferences":[{"apiVersion":"apps/v1","kind":"Deployment","name":"cart","uid":"cart-current"}],`, 1)
		case strings.HasSuffix(r.URL.Path, "/deployments"):
			return 200, `{"apiVersion":"apps/v1","kind":"DeploymentList","items":[{"metadata":{"name":"cart","namespace":"lab","uid":"cart-current","resourceVersion":"1"},"spec":{"replicas":0,"template":{"metadata":{"labels":{"app":"cart"}}}}}]}`
		case strings.HasSuffix(r.URL.Path, "/pods"):
			return 200, `{"apiVersion":"v1","kind":"PodList","items":[]}`
		case strings.HasSuffix(r.URL.Path, "/endpointslices"):
			return 200, `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSliceList","items":[]}`
		}
		return 0, ""
	})
	var out client.ApplicationTrace
	diagnosticDecode(t, runTrace(s, h, "/api/v1/namespaces/lab/operations/application-trace?kind=Service&name=cart&uid=s-cart"), &out)
	if out.Paths[0].Health != "scaledDown" || out.Paths[0].FirstFailure != "" {
		t.Fatal(out.Paths)
	}
}

func TestApplicationTraceCompletedPod(t *testing.T) {
	raw := strings.Replace(tracePod("backup", "False"), `"status":{"podIP"`, `"status":{"phase":"Succeeded","podIP"`, 1)
	pod, err := decodeTraceObject([]byte(raw), "Pod", "lab", "")
	if err != nil {
		t.Fatal(err)
	}
	if health, why := pod.health(); health != "observed" {
		t.Fatalf("completed Job pod misreported as %s: %s", health, why)
	}
}
