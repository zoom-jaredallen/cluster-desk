package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestWorkloadPublishing(t *testing.T) {
	for _, tc := range []struct {
		name, uid        string
		denied, external bool
		want             int
	}{
		{"verified", "one", false, false, 200}, {"replaced", "old", false, false, 409}, {"partial", "one", true, false, 200}, {"managed", "one", false, true, 200}, {"addon", "one", false, true, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads int
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reads++
				if r.Method != "GET" {
					t.Errorf("unexpected write %s", r.Method)
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/apis/apps/v1/namespaces/lab/deployments/web":
					tags := ""
					if tc.name == "addon" {
						tags = `,"annotations":{"objectset.rio.cattle.io/id":"k3s"}`
					} else if tc.external {
						tags = `,"labels":{"kustomize.toolkit.fluxcd.io/name":"apps","kustomize.toolkit.fluxcd.io/namespace":"system"}`
					}
					fmt.Fprintf(w, `{"metadata":{"namespace":"lab","name":"web","uid":"one","resourceVersion":"2"%s},"spec":{"selector":{"matchLabels":{"app":"web"}},"template":{"metadata":{"labels":{"app":"web","tier":"api"}},"spec":{"containers":[{"name":"api","env":[{"name":"TOKEN","value":"planted-private"}],"ports":[{"containerPort":8080,"protocol":"TCP"}]}]}}}}`, tags)
				case "/api/v1/namespaces/lab/services":
					fmt.Fprint(w, `{"items":[{"metadata":{"namespace":"lab","name":"backend","uid":"svc","resourceVersion":"1"},"spec":{"type":"ClusterIP","selector":{"app":"web"},"ports":[{"port":80,"targetPort":8080,"protocol":"TCP"}]}},{"metadata":{"namespace":"lab","name":"unrelated"},"spec":{"selector":{"app":"db"}}},{"metadata":{"namespace":"lab","name":"empty"}}]}`)
				case "/apis/networking.k8s.io/v1/namespaces/lab/ingresses":
					if tc.denied {
						w.WriteHeader(403)
						return
					}
					fmt.Fprint(w, `{"items":[{"metadata":{"namespace":"lab","name":"route","uid":"id"},"spec":{"rules":[{"host":"web.example","http":{"paths":[{"path":"/","backend":{"service":{"name":"backend","port":{"number":80}}}}]}}]}}]}`)
				case "/apis/discovery.k8s.io/v1/namespaces/lab/endpointslices":
					if tc.denied {
						w.WriteHeader(403)
						return
					}
					fmt.Fprint(w, `{"items":[]}`)
				default:
					t.Errorf("unexpected read %s", r.URL)
					w.WriteHeader(404)
				}
			}))
			defer up.Close()
			s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
			r := httptest.NewRequest("GET", "/?uid="+tc.uid, nil)
			r.SetPathValue("ns", "lab")
			r.SetPathValue("name", "web")
			w := httptest.NewRecorder()
			if err := s.workloadPublishing(w, r, up.Client()); err != nil {
				fail(w, err)
			}
			if w.Code != tc.want {
				t.Fatalf("code %d %s", w.Code, w.Body.String())
			}
			if tc.want == 409 {
				if reads != 1 {
					t.Fatal("read past stale target")
				}
				return
			}
			var report client.WorkloadPublishing
			if json.Unmarshal(w.Body.Bytes(), &report) != nil || len(report.Services) != 1 || report.Services[0].Name != "backend" || report.Services[0].Managed || len(report.Ports) != 1 || report.Ports[0].Port != 8080 || strings.Contains(w.Body.String(), "planted-private") {
				t.Fatalf("unsafe view %s", w.Body.String())
			}
			if (len(report.Ingresses) == 1) == tc.denied || report.Services[0].Known == tc.denied || (len(report.Warnings) > 0) != tc.denied {
				t.Fatalf("bad evidence %s", w.Body.String())
			}
			if (report.Target.Reason != "") != tc.external {
				t.Fatalf("bad owner %s", w.Body.String())
			}
		})
	}
}
