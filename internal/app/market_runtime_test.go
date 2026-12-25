package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"testing"
)

func TestMarketAddress(t *testing.T) {
	s := &core.Service{ObjectMeta: meta.ObjectMeta{Name: "desk-web", Namespace: "lab", Annotations: map[string]string{"meta.helm.sh/release-name": "desk-web", "meta.helm.sh/release-namespace": "lab"}}, Spec: core.ServiceSpec{Type: "LoadBalancer", Selector: map[string]string{"desk-app": "desk-web"}, Ports: []core.ServicePort{{Name: "http", Protocol: "TCP", Port: 80}}}}
	for _, v := range []struct{ host, want string }{{"192.0.2.1", "http://192.0.2.1/"}, {"2001:db8::2", "http://[2001:db8::2]/"}, {"web.example.org", "http://web.example.org/"}, {"bad.example@evil.org", ""}, {"javascript:alert(1)", ""}, {"", ""}} {
		s.Status.LoadBalancer.Ingress = []core.LoadBalancerIngress{{Hostname: v.host}}
		if got := marketAddress(s); got != v.want {
			t.Errorf("%s => %s", v.host, got)
		}
	}
	s.Status.LoadBalancer.Ingress = []core.LoadBalancerIngress{{IP: "192.0.2.1"}}
	s.Spec.Type = "ClusterIP"
	if marketAddress(s) != "" {
		t.Fatal("private service linked")
	}
	s.Spec.Type = "LoadBalancer"
	s.Annotations = nil
	if marketAddress(s) != "" {
		t.Fatal("foreign service linked")
	}
}

func TestMarketRuntimeIdentityAndConsumption(t *testing.T) {
	in := client.ManagedChange{Chart: "nginx", Name: "desk-web", Version: "1.1.0", Data: map[string]string{"service": "ClusterIP", "size": "small"}}
	for _, owner := range []string{"dep", "foreign"} {
		t.Run(owner, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/apis/apps/v1/namespaces/lab/deployments/desk-web":
					fmt.Fprintf(w, `{"metadata":{"namespace":"lab","name":"desk-web","uid":"dep","generation":1,"annotations":{"meta.helm.sh/release-name":"desk-web","meta.helm.sh/release-namespace":"lab"}},"spec":{"template":{"metadata":{"labels":{"desk-app":"desk-web","desk-revision":%q}}}},"status":{"observedGeneration":1,"availableReplicas":1}}`, marketRevision(in))
				case "/api/v1/namespaces/lab/pods":
					if r.URL.Query().Get("labelSelector") != "desk-app=desk-web,desk-revision="+marketRevision(in) {
						t.Error("missing selector")
					}
					fmt.Fprint(w, `{"items":[{"metadata":{"uid":"p","name":"web-123","ownerReferences":[{"kind":"ReplicaSet","name":"rs","uid":"rs","controller":true}]},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True"}],"containerStatuses":[{"name":"nginx","restartCount":3}]}}]}`)
				case "/apis/apps/v1/namespaces/lab/replicasets/rs":
					fmt.Fprintf(w, `{"metadata":{"uid":"rs","ownerReferences":[{"uid":%q,"kind":"Deployment","controller":true}]}}`, owner)
				case "/apis/metrics.k8s.io/v1beta1/namespaces/lab/pods/web-123":
					if owner != "dep" {
						t.Error("read foreign metrics")
					}
					fmt.Fprintf(w, `{"kind":"PodMetrics","apiVersion":"metrics.k8s.io/v1beta1","metadata":{"uid":"p","name":"web-123","namespace":"lab"},"timestamp":%q,"window":"10s","containers":[{"name":"nginx","usage":{"cpu":"12m","memory":"64Mi"}}]}`, time.Now().UTC().Format(time.RFC3339))
				default:
					t.Error(r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			c := kube.NewClients(server.URL, server.Client())
			a, err := c.AppsV1()
			if err != nil {
				t.Fatal(err)
			}
			dep, err := a.Deployments("lab").Get(t.Context(), in.Name, meta.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			result := marketRuntime(t.Context(), c, "lab", in, dep)
			if owner == "dep" {
				if result.Health != "Healthy" || result.Usage == nil || *result.Usage.Memory != 67108864 || *result.Restarts != 3 {
					t.Fatalf("%+v", result)
				}
			} else if result.Pod != "" || result.Usage != nil || result.Health != "Unknown" {
				t.Fatalf("foreign pod %+v", result)
			}
		})
	}
}
