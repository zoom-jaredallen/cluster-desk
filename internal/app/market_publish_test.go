package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/json"
	"fmt"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestMarketWebPort(t *testing.T) {
	svc := &core.Service{ObjectMeta: meta.ObjectMeta{Name: "desk-app", Namespace: "lab", UID: "svc", Annotations: map[string]string{"meta.helm.sh/release-name": "desk-app", "meta.helm.sh/release-namespace": "lab"}}, Spec: core.ServiceSpec{Selector: map[string]string{"desk-app": "desk-app"}, Ports: []core.ServicePort{{Name: "http", Port: 80, Protocol: "TCP"}, {Name: "dns-tcp", Port: 53, Protocol: "TCP"}}}}
	in := client.IngressCreate{Name: "desk-app-web", Path: "/", PathType: "Prefix", Service: "desk-app", Port: 80}
	if !marketWebPort(svc, in, "pihole") {
		t.Fatal("web route rejected")
	}
	in.Port = 53
	if marketWebPort(svc, in, "pihole") {
		t.Fatal("DNS exposed")
	}
	in.Port = 80
	if marketWebPort(svc, in, "home-assistant") {
		t.Fatal("wrong app port")
	}
	svc.Annotations = nil
	if marketWebPort(svc, in, "nginx") {
		t.Fatal("unrelated service")
	}
}

func TestMarketPublishRechecksReleaseAfterAdmission(t *testing.T) {
	f := newIngressFixture(t)
	in := ingressTestCreate()
	in.Service = "desk-app"
	in.Name = "desk-app-web"
	in.Path = "/"
	in.ReleaseUID = "original"
	f.data["/api/v1/namespaces/lab/services/desk-app"] = `{"apiVersion":"v1","kind":"Service","metadata":{"name":"desk-app","namespace":"lab","uid":"svc","resourceVersion":"1","annotations":{"meta.helm.sh/release-name":"desk-app","meta.helm.sh/release-namespace":"lab"}},"spec":{"type":"ClusterIP","selector":{"desk-app":"desk-app"},"ports":[{"name":"http","port":80,"protocol":"TCP"}]}}`
	release := client.ManagedChange{Name: "desk-app", Chart: "nginx", Version: "1.1.0", Data: map[string]string{"size": "small", "service": "ClusterIP"}}
	set := func(uid string) {
		body, err := json.Marshal(object{"apiVersion": helmGroup + "/v2", "kind": "HelmRelease", "metadata": object{"name": "desk-app", "namespace": "lab", "uid": uid, "labels": object{marketLabel: "nginx", ownerKey: "true"}, "annotations": object{marketLabel: marketRecord(release)}}, "spec": marketSpec("lab", release, false)})
		if err != nil {
			t.Fatal(err)
		}
		f.data["/apis/"+helmGroup+"/v2/namespaces/lab/helmreleases/desk-app"] = string(body)
	}
	set("original")
	review := f.review("POST", ingressTestBase, in)
	in.Token, in.Expires, in.ConfirmName = review.Token, &review.Expires, in.Name
	f.onDryRun = func() { set("replaced") }
	f.request("POST", ingressTestBase, "alice", in, 409)
	for _, mode := range f.writes {
		if mode != "All" {
			t.Fatal("created after replacement")
		}
	}
}

func TestMarketRouteGuard(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/apis/networking.k8s.io/v1/namespaces/lab/ingresses" {
			t.Error(r.URL.Path)
		}
		if r.URL.Query().Get("continue") == "" {
			fmt.Fprint(w, `{"metadata":{"continue":"next"},"items":[]}`)
			return
		}
		fmt.Fprint(w, `{"items":[{"metadata":{"namespace":"lab","name":"route","uid":"route-id","resourceVersion":"1"},"spec":{"defaultBackend":{"service":{"name":"desk-busy","port":{"number":80}}}}}]}`)
	}))
	defer server.Close()
	c := kube.NewClients(server.URL, server.Client())
	if marketRouteGuard(t.Context(), c, "lab", "desk-busy") == nil {
		t.Fatal("missed default backend")
	}
	if err := marketRouteGuard(t.Context(), c, "lab", "desk-other"); err != nil {
		t.Fatal(err)
	}
}

func TestMarketRouteMissingVersusDenied(t *testing.T) {
	for code, want := range map[int]string{404: "private", 403: "unavailable", 500: "unavailable"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		item := client.ManagedItem{Name: "desk-web", Runtime: &client.MarketRuntime{}}
		marketRoute(t.Context(), kube.NewClients(server.URL, server.Client()), "lab", &item)
		server.Close()
		if item.Runtime.RouteState != want {
			t.Errorf("HTTP %d returned %s, want %s", code, item.Runtime.RouteState, want)
		}
	}
}

func TestMarketRouteGuardInvalidPages(t *testing.T) {
	for _, body := range []string{
		`{}`, `{"items":null}`, `{"items":[{"metadata":{"namespace":"foreign"}}]}`,
		`{"metadata":{"continue":"loop"},"items":[]}`,
	} {
		t.Run(body, func(t *testing.T) {
			var calls atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method != http.MethodGet || calls.Add(1) > 2 {
					w.WriteHeader(500)
					return
				}
				fmt.Fprint(w, body)
			}))
			defer up.Close()
			if err := marketRouteGuard(t.Context(), kube.NewClients(up.URL, up.Client()), "lab", "desk-test"); err == nil || calls.Load() > 2 {
				t.Errorf("incomplete list after %d reads: %v", calls.Load(), err)
			}
		})
	}
}

func TestMarketRouteEvidenceOnLaterPages(t *testing.T) {
	const other = `{"service":{"name":"another","port":{"name":"http"}}}`
	const target = `{"service":{"name":"desk-site","port":{"number":80}}}`
	for name, tc := range map[string]struct {
		backend string
		allowed bool
	}{
		"other":     {other, true},
		"resource":  {`{"resource":{"apiGroup":"example.org","kind":"Store","name":"desk-site"}}`, true},
		"target":    {target, false},
		"missing":   {`{}`, false},
		"noPort":    {`{"service":{"name":"another"}}`, false},
		"ambiguous": {`{"resource":{"kind":"Store","name":"store"},"service":{"name":"another","port":{"number":80}}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Query().Get("continue") == "" {
					fmt.Fprint(w, `{"metadata":{"continue":"second"},"items":[]}`)
					return
				}
				fmt.Fprintf(w, `{"items":[{"metadata":{"name":"route","namespace":"lab","uid":"id","resourceVersion":"1"},"spec":{"rules":[{"http":{"paths":[{"backend":%s},{"backend":%s}]}}]}}]}`, other, tc.backend)
			}))
			defer srv.Close()
			err := marketRouteGuard(t.Context(), kube.NewClients(srv.URL, srv.Client()), "lab", "desk-site")
			if (err == nil) != tc.allowed {
				t.Fatalf("allowed %t, got %v", tc.allowed, err)
			}
		})
	}
}
