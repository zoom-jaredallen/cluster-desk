package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	networking "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"strings"
	"testing"
)

const routeJSON = `[{"namespace":"media","release":"demo","packageDigest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","ingress":"web","uid":"ingress-uid","host":"media.example.org","generation":1}]`

func TestApplicationLaunchBindings(t *testing.T) {
	for _, raw := range []string{"", "[]", routeJSON} {
		if _, err := ParseApplicationRoutes(raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"wrong", "null", "[{}]", strings.Replace(routeJSON, "media.example.org", "127.0.0.1", 1), strings.Replace(routeJSON, "media.example.org", "app.ns.svc.cluster.local", 1), strings.Replace(routeJSON, "media.example.org", "a.b@foo.org", 1), strings.Replace(routeJSON, "media.example.org", "foo.org/path", 1), strings.Replace(routeJSON, "ingress-uid", "", 1), strings.Replace(routeJSON, "packageDigest", "digest", 1), routeJSON[:len(routeJSON)-1] + "," + routeJSON[1:]} {
		if _, err := ParseApplicationRoutes(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
func TestApplicationLaunchIdentity(t *testing.T) {
	routes, err := ParseApplicationRoutes(routeJSON)
	if err != nil {
		t.Fatal(err)
	}
	route := routes[0]
	rec := applicationRecord{Scope: applicationScope{Namespace: "media"}, Operation: client.ApplicationOperation{Name: "demo", Namespace: "media", UID: "helm-uid", State: "endpointsReady", Package: client.ApplicationPin{Id: "demo", Digest: route.PackageDigest}}, observedService: "demo-web", HTTPPort: 80, UIDs: map[string]string{"Service/demo-web": "service-uid"}}
	typ := networking.PathTypePrefix
	path := networking.HTTPIngressPath{Path: "/", PathType: &typ, Backend: networking.IngressBackend{Service: &networking.IngressServiceBackend{Name: "demo-web", Port: networking.ServiceBackendPort{Number: 80}}}}
	ing := &networking.Ingress{ObjectMeta: meta.ObjectMeta{Name: "web", Namespace: "media", UID: "ingress-uid", Generation: 1}, Spec: networking.IngressSpec{TLS: []networking.IngressTLS{{Hosts: []string{route.Host}, SecretName: "tls"}}, Rules: []networking.IngressRule{{Host: route.Host, IngressRuleValue: networking.IngressRuleValue{HTTP: &networking.HTTPIngressRuleValue{Paths: []networking.HTTPIngressPath{path}}}}}}, Status: networking.IngressStatus{LoadBalancer: networking.IngressLoadBalancerStatus{Ingress: []networking.IngressLoadBalancerIngress{{IP: "192.168.1.22"}}}}}
	if got := route.address(rec, ing); got != "https://media.example.org/" {
		t.Fatal(got)
	}
	for name, alter := range map[string]func(*applicationRecord, *networking.Ingress){
		"controller": func(r *applicationRecord, _ *networking.Ingress) { r.Operation.UID = "" },
		"namespace":  func(r *applicationRecord, _ *networking.Ingress) { r.Scope.Namespace = "other" },
		"package":    func(r *applicationRecord, _ *networking.Ingress) { r.Operation.Package.Digest = "other" },
		"not ready":  func(r *applicationRecord, _ *networking.Ingress) { r.Operation.State = "investigate" },
		"service":    func(r *applicationRecord, _ *networking.Ingress) { r.observedService = "" },
		"port":       func(r *applicationRecord, _ *networking.Ingress) { r.HTTPPort = 3000 },
		"replaced":   func(_ *applicationRecord, i *networking.Ingress) { i.UID = "replacement" },
		"edited":     func(_ *applicationRecord, i *networking.Ingress) { i.Generation++ },
		"deleted":    func(_ *applicationRecord, i *networking.Ingress) { i.DeletionTimestamp = &meta.Time{} },
		"TLS":        func(_ *applicationRecord, i *networking.Ingress) { i.Spec.TLS = nil },
		"host":       func(_ *applicationRecord, i *networking.Ingress) { i.Spec.Rules[0].Host = "other.example.org" },
		"ambiguous": func(_ *applicationRecord, i *networking.Ingress) {
			i.Spec.Rules = append(i.Spec.Rules, i.Spec.Rules[0])
		},
		"pending": func(_ *applicationRecord, i *networking.Ingress) { i.Status = networking.IngressStatus{} },
	} {
		t.Run(name, func(t *testing.T) {
			r, i := rec, ing.DeepCopy()
			alter(&r, i)
			if x := route.address(r, i); x != "" {
				t.Fatal(x)
			}
		})
	}
}
