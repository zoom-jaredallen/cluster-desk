package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLauncher(t *testing.T) {
	in := client.ManagedChange{Name: "desk-web", Chart: "nginx", Version: "1.1.0", Data: map[string]string{"size": "small", "service": "LoadBalancer"}}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/nodes"):
			if r.URL.Query().Get("limit") != "2" {
				t.Error("unbounded node discovery")
			}
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"NodeList","items":[{"metadata":{"name":"pi5"}}]}`)
		case strings.HasSuffix(r.URL.Path, "/helmreleases"):
			if r.URL.Query().Get("labelSelector") != marketLabel {
				t.Error("unfiltered list")
			}
			item := object{"metadata": object{"uid": "release", "name": in.Name, "namespace": "lab", "labels": object{marketLabel: in.Chart, ownerKey: "true"}, "annotations": object{marketLabel: marketRecord(in)}}, "spec": marketSpec("lab", in, false)}
			json.NewEncoder(w).Encode(object{"apiVersion": "helm.toolkit.fluxcd.io/v2", "kind": "HelmReleaseList", "items": []object{item, {"metadata": object{"name": "other"}}}})
		case strings.HasSuffix(r.URL.Path, "/deployments/desk-web"):
			fmt.Fprintf(w, `{"metadata":{"name":"desk-web","namespace":"lab","generation":1,"annotations":{"meta.helm.sh/release-name":"desk-web","meta.helm.sh/release-namespace":"lab"}},"spec":{"template":{"metadata":{"labels":{"desk-revision":%q}}}},"status":{"observedGeneration":1,"availableReplicas":1,"updatedReplicas":1,"replicas":1}}`, marketRevision(in))
		case strings.HasSuffix(r.URL.Path, "/ingresses/desk-web-web"):
			w.WriteHeader(404)
		case strings.HasSuffix(r.URL.Path, "/services/desk-web"):
			fmt.Fprint(w, `{"metadata":{"name":"desk-web","namespace":"lab","annotations":{"meta.helm.sh/release-name":"desk-web","meta.helm.sh/release-namespace":"lab"}},"spec":{"type":"LoadBalancer","selector":{"desk-app":"desk-web"},"ports":[{"name":"http","protocol":"TCP","port":80}]},"status":{"loadBalancer":{"ingress":[{"ip":"192.168.50.9"}]}}}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	reg, _ := modules.New("")
	s := Server{Mode: "cluster", Writes: true, Modules: reg, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
	h := s.Handler()
	for _, ns := range []string{"", "lab", "bad/ns", "kube-system"} {
		req := httptest.NewRequest("GET", "/api/v1/launcher?namespace="+ns, nil)
		req.Header.Set("Authorization", "Bearer caller")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if ns == "bad/ns" || ns == "kube-system" {
			if w.Code < 400 {
				t.Fatal(ns)
			}
			continue
		}
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "pi5") || !strings.Contains(body, "http://192.168.50.9/") || !strings.Contains(body, "release") || strings.Contains(body, "other") || strings.Contains(body, "values") {
			t.Fatalf("%d %s", w.Code, body)
		}
	}
}

func TestLauncherNamespaceIsolation(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/apis/"+helmGroup+"/v2/namespaces/lab/helmreleases" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"apiVersion":"helm.toolkit.fluxcd.io/v2","kind":"HelmReleaseList","items":[]}`)
	}))
	defer up.Close()
	s := Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}, Writes: true, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
	for _, tc := range []struct {
		role, ns string
		allowed  bool
	}{
		{"administrator", "", true}, {"administrator", "lab", true}, {"administrator", "unrelated", false}, {"viewer", "lab", false}, {"operator", "lab", false},
	} {
		req := httptest.NewRequest("GET", "/api/v1/launcher?namespace="+tc.ns, nil)
		req = req.WithContext(context.WithValue(req.Context(), principalKey{}, principal{actor: "test", role: tc.role}))
		w := httptest.NewRecorder()
		err := s.launcher(w, req, up.Client())
		if tc.allowed {
			if err != nil || w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%v: %v %d", tc, err, w.Code)
			}
		} else if e, ok := err.(*kube.Error); !ok || e.Code != 403 {
			t.Errorf("%v: %v", tc, err)
		}
	}
}

func TestLauncherBoundIngress(t *testing.T) {
	in := client.ManagedChange{Name: "desk-pihole", Chart: "pihole", Version: "1.1.0", Data: map[string]string{"size": "small", "service": "ClusterIP"}}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/deployments/desk-pihole"):
			fmt.Fprintf(w, `{"metadata":{"name":"desk-pihole","namespace":"lab","generation":1,"annotations":{"meta.helm.sh/release-name":"desk-pihole","meta.helm.sh/release-namespace":"lab"}},"spec":{"template":{"metadata":{"labels":{"desk-revision":%q}}}},"status":{"observedGeneration":1,"availableReplicas":1,"updatedReplicas":1,"replicas":1}}`, marketRevision(in))
		case strings.HasSuffix(r.URL.Path, "/services/desk-pihole"):
			fmt.Fprint(w, `{"metadata":{"name":"desk-pihole","namespace":"lab","uid":"svc","annotations":{"meta.helm.sh/release-name":"desk-pihole","meta.helm.sh/release-namespace":"lab"}},"spec":{"selector":{"desk-app":"desk-pihole"},"ports":[{"name":"http","protocol":"TCP","port":80}]}}`)
		case strings.HasSuffix(r.URL.Path, "/ingresses/desk-pihole-web"):
			fmt.Fprint(w, `{
    "metadata":{"name":"desk-pihole-web","namespace":"lab","labels":{"clusterdesk.local/managed-ingress":"true"},
    "annotations":{"clusterdesk.local/release-uid":"current","clusterdesk.local/service-uid":"svc"},
    "managedFields":[{"manager":"cluster-desk-ingress","fieldsV1":{"f:spec":{"f:rules":{},"f:ingressClassName":{},"f:tls":{}}}}]},
    "spec":{"ingressClassName":"traefik","tls":[{"hosts":["dns.example.test"]}],
    "rules":[{"host":"dns.example.test","http":{"paths":[{"path":"/","pathType":"Prefix","backend":{"service":{"name":"desk-pihole","port":{"number":80}}}}]}}]},
    "status":{"loadBalancer":{"ingress":[{"ip":"192.168.1.9"}]}}
  }`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	c := kube.NewClients(up.URL, up.Client())
	for uid, want := range map[string]string{"current": "https://dns.example.test/admin/", "replacement": ""} {
		app := client.LauncherApp{Name: in.Name, Namespace: "lab", Chart: in.Chart, UID: uid}
		resolveLaunch(t.Context(), c, in, &app)
		if app.Address != want {
			t.Errorf("uid %s got %q want %q", uid, app.Address, want)
		}
	}
}

func TestLauncherOptionalFluxAPI(t *testing.T) {
	for _, status := range []int{404, 403, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/helmreleases") {
					t.Errorf("unexpected %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","code":%d}`, status)
			}))
			defer up.Close()
			s := Server{Mode: "local", ClusterName: "lab", Cluster: &kube.Connection{Base: up.URL, Transport: up.Client().Transport}}
			w := httptest.NewRecorder()
			e := s.launcher(w, httptest.NewRequest("GET", "http://localhost/api/v1/launcher?namespace=media", nil), up.Client())
			if (e == nil) != (status == 404) {
				t.Fatalf("unexpected launcher response %v", e)
			}
		})
	}
}

func TestLauncherContinuesReleaseLists(t *testing.T) {
	for _, tc := range []struct {
		last    string
		partial bool
		want    int
	}{
		{"complete", false, 125}, {"cycle", true, 100}, {"missing", true, 100}, {"overflow", true, maxLauncherItems},
	} {
		t.Run(tc.last, func(t *testing.T) {
			var lists, deployments atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.Contains(r.URL.Path, "/deployments/") {
					deployments.Add(1)
					w.WriteHeader(http.StatusNotFound)
					fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","code":404}`)
					return
				}
				query := r.URL.Query()
				if !strings.HasSuffix(r.URL.Path, "/namespaces/lab/helmreleases") || query.Get("labelSelector") != marketLabel || query.Get("limit") == "" {
					t.Errorf("unscoped list %v", r.URL)
				}
				first, last, next := 0, 100, "next"
				switch lists.Add(1) {
				case 1:
					if query.Get("continue") != "" {
						t.Error("unexpected initial cursor")
					}
				case 2:
					if query.Get("continue") != "next" {
						t.Error("missing cursor")
					}
					if tc.last == "missing" {
						w.WriteHeader(http.StatusNotFound)
						fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","code":404}`)
						return
					}
					first, last = 100, 125
					if tc.last == "overflow" {
						last, next = maxLauncherItems+1, "third"
					}
					if tc.last == "complete" {
						next = ""
					}
				default:
					t.Error("unexpected extra request")
					w.WriteHeader(500)
					return
				}
				var items []object
				for i := first; i < last; i++ {
					in := client.ManagedChange{Name: fmt.Sprintf("desk-%03d", i), Chart: "nginx", Version: "1.1.0", Data: map[string]string{"size": "small", "service": "ClusterIP"}}
					items = append(items, object{"metadata": object{"uid": "uid-" + in.Name, "name": in.Name, "namespace": "lab", "labels": object{marketLabel: in.Chart, ownerKey: "true"}, "annotations": object{marketLabel: marketRecord(in)}}, "spec": marketSpec("lab", in, false)})
				}
				json.NewEncoder(w).Encode(object{"apiVersion": "helm.toolkit.fluxcd.io/v2", "kind": "HelmReleaseList", "metadata": object{"continue": next}, "items": items})
			}))
			defer up.Close()
			s := Server{Mode: "local", ClusterName: "home", Cluster: &kube.Connection{Base: up.URL}}
			w := httptest.NewRecorder()
			if err := s.launcher(w, httptest.NewRequest("GET", "/api/v1/launcher?namespace=lab", nil), up.Client()); err != nil {
				t.Fatal(err)
			}
			var inv client.LauncherInventory
			if err := json.Unmarshal(w.Body.Bytes(), &inv); err != nil {
				t.Fatal(err)
			}
			if inv.Partial != tc.partial || len(inv.Items) != tc.want || lists.Load() != 2 {
				t.Fatalf("partial=%v items=%d lists=%d", inv.Partial, len(inv.Items), lists.Load())
			}
			if tc.partial && deployments.Load() != 0 || !tc.partial && int(deployments.Load()) != tc.want {
				t.Fatalf("partial=%v deployment reads=%d", tc.partial, deployments.Load())
			}
			for i, app := range inv.Items {
				if app.Name != fmt.Sprintf("desk-%03d", i) || app.Address != "" || app.Status != "Unknown" {
					t.Fatalf("unexpected release %+v", app)
				}
			}
		})
	}
}
