package app

import (
	"strings"
	"testing"

	core "k8s.io/api/core/v1"
)

func TestPromotionRequiresEveryReviewedRoute(t *testing.T) {
	probes := fixtureRouteProbes(t)
	expected := promotionChecks(probes, "lab", map[string]bool{"store": true})
	service, ingress := &traceObject{}, &traceObject{}
	service.Name, service.UID = "store", "s-store"
	service.Service.ClusterIP = "10.96.2.34"
	service.Service.Selector = map[string]string{"app": "store"}
	ingress.Name, ingress.UID = "shop", "i"
	row := diagnosedRoute{service: service, ingress: ingress, pathType: "Prefix", port: core.ServicePort{Port: 80, Protocol: core.ProtocolTCP}}
	row.path.Protocol, row.path.Host, row.path.Path = "HTTPS", "shop.test", "/"
	rows := []diagnosedRoute{row}
	if got := promotionRouteMatches(expected, probes, "lab", rows); len(got) != 2 {
		t.Fatalf("expected both probes, got %d", len(got))
	}
	if got := promotionRouteMatches(expected, probes[:1], "lab", rows); len(got) > 0 {
		t.Fatal("dropped external probe accepted")
	}
	ingress.UID = "replacement"
	if got := promotionRouteMatches(expected, probes, "lab", rows); len(got) > 0 {
		t.Fatal("internal success can hide replaced Ingress")
	}
}

func TestPromotionBindingRetention(t *testing.T) {
	value := strings.Repeat("x", 1<<20)
	b := promotionBindings{}
	keys, err := promotionKeys(&b, map[string]string{"large": value})
	if err != nil || !keys["large"] || len(keys) != 1 {
		t.Fatal("missing key evidence")
	}
	for range 4095 {
		if _, err := promotionKeys(&b, map[string][]byte{"large": nil}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := promotionKeys(&b, map[string]string{"large": value}); err == nil {
		t.Fatal("unbounded binding cache")
	}
}
