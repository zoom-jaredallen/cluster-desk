package app

import (
	"bytes"
	"clusterdesk.local/clusterdesk/api/client"
	"testing"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestApplicationRuntimeFingerprint(t *testing.T) {
	f := applicationFixture(t)
	hashes, err := runtimeFingerprints(f.render)
	if err != nil || len(hashes) != 3 {
		t.Fatal("private inventory", err)
	}
	for _, test := range []struct{ before, after, object string }{
		{"readOnly: true", "readOnly: false", "Deployment/test"},
		{"ClusterIP", "NodePort", "Service/test"},
		{"Token: false", "Token: true", "ServiceAccount/test"},
	} {
		changed, err := runtimeFingerprints(bytes.ReplaceAll(f.render, []byte(test.before), []byte(test.after)))
		if err != nil || hashes[test.object] == changed[test.object] {
			t.Fatal("missed drift", test.object)
		}
	}
}

func TestPrivateStatefulApplication(t *testing.T) {
	f := applicationFixture(t)
	raw := bytes.ReplaceAll(f.render, []byte("kind: Deployment"), []byte("kind: StatefulSet"))
	raw = bytes.ReplaceAll(raw, []byte("  replicas: 1"), []byte("  replicas: 1\n  serviceName: test"))
	if _, n, svc, ok := privateWorkload(raw); !ok || n != 1 || svc != "test" {
		t.Fatal("existing claims with a matching Service")
	}
	h, err := runtimeFingerprints(raw)
	if err != nil || h["StatefulSet/test"] == "" {
		t.Fatal("missing StatefulSet inventory")
	}
	shifted := bytes.ReplaceAll(raw, []byte("serviceName: test"), []byte("serviceName: test\n  ordinals: {start: 1}"))
	changed, err := runtimeFingerprints(shifted)
	if err != nil || changed["StatefulSet/test"] == h["StatefulSet/test"] {
		t.Error("missed shifted Pod ordinal")
	}
	for _, bad := range []string{"other", "test\n  volumeClaimTemplates: [{metadata: {name: config}}]"} {
		if _, _, _, ok := privateWorkload(bytes.ReplaceAll(raw, []byte("serviceName: test"), []byte("serviceName: "+bad))); ok {
			t.Fatal("invalid governing service or unexpected provisioning")
		}
	}
}

func TestStatefulEndpointOwner(t *testing.T) {
	pod := &core.Pod{ObjectMeta: meta.ObjectMeta{Name: "server-0", Namespace: "media", UID: "installed"}}
	ref := &core.ObjectReference{Kind: "Pod", Name: pod.Name, Namespace: pod.Namespace, UID: pod.UID}
	if !matchesStatefulPod(ref, pod) {
		t.Fatal("expected owner")
	}
	ref.UID = "foreign"
	if matchesStatefulPod(ref, pod) || matchesStatefulPod(nil, pod) {
		t.Fatal("accepted unrelated Pod")
	}
}

func TestApplicationRuntimeEmptyTemplateAnnotations(t *testing.T) {
	// Helm can render an explicit empty annotation map. API responses omit
	// it when there are no annotations, including on StatefulSet templates.
	template := core.PodTemplateSpec{}
	initial := workloadFingerprint(template, nil, nil)
	template.Annotations = map[string]string{}
	if workloadFingerprint(template, nil, nil) != initial {
		t.Fatal("an omitted empty annotation map reported as drift")
	}
	template.Annotations["example.com/change"] = "injected"
	if workloadFingerprint(template, nil, nil) == initial {
		t.Fatal("a non-empty annotation was ignored")
	}
}

func TestPrivateHTTPHandoff(t *testing.T) {
	f := applicationFixture(t)
	p, ok := f.pkg.Template.Profile(f.in.Profile)
	if !ok {
		t.Fatal("profile")
	}
	method := client.ApplicationMethod{Endpoint: "web", Audience: "cluster", ServiceType: "ClusterIP", Route: "none", Tls: p.TLS[0].ID}
	port := reviewedHTTPPort(p, []client.ApplicationMethod{method})
	if port != 8096 {
		t.Fatal("missing private HTTP port", port)
	}
	service := &core.Service{ObjectMeta: meta.ObjectMeta{Name: "test", Namespace: "media", UID: "service"}, Spec: core.ServiceSpec{Type: "ClusterIP", Ports: []core.ServicePort{{Port: 8096, Protocol: "TCP"}}}}
	rec := applicationRecord{Scope: applicationScope{Namespace: "media"}, Operation: client.ApplicationOperation{State: "endpointsReady", UID: "controller"}, UIDs: map[string]string{"Service/test": "service"}, HTTPPort: port}
	if privateServiceName(rec, service) != "test" {
		t.Fatal("missing verified Service")
	}
	for _, change := range []func(*core.Service){
		func(s *core.Service) { s.UID = "other" }, func(s *core.Service) { s.Namespace = "other" }, func(s *core.Service) { s.Spec.Ports[0].Protocol = "UDP" }, func(s *core.Service) { s.Spec.Ports[0].Port++ }, func(s *core.Service) { s.Spec.Type = "LoadBalancer" },
	} {
		altered := service.DeepCopy()
		change(altered)
		if privateServiceName(rec, altered) != "" {
			t.Fatal("wrong Service, port or exposure accepted")
		}
	}
	rec.Operation.State = "investigate"
	if privateServiceName(rec, service) != "" {
		t.Fatal("stale observation")
	}
	method.Audience = "lan"
	if reviewedHTTPPort(p, []client.ApplicationMethod{method}) != 0 {
		t.Fatal("LAN method accepted")
	}
}

func TestControllerArchive(t *testing.T) {
	rec := applicationRecord{Operation: client.ApplicationOperation{Name: "sample", UID: "release"}, Scope: applicationScope{Namespace: "private"}, ArchiveDigest: "sha256:" + deskDigest([]byte("chart"))}
	cm := &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: "chart-content-sample", Namespace: "private", UID: "map", OwnerReferences: []meta.OwnerReference{{Kind: "HelmChart", APIVersion: "helm.cattle.io/v1", Name: "sample", UID: "release"}}}, Data: map[string]string{"sample.tgz.base64": "Y2hhcnQ="}}
	if !matchesControllerArchive(cm, rec) {
		t.Fatal("missing matching archive")
	}
	for _, change := range []func(*core.ConfigMap){
		func(c *core.ConfigMap) { c.OwnerReferences[0].UID = "another" },
		func(c *core.ConfigMap) { c.Data["sample.tgz.base64"] = "aGVsbG8=" },
		func(c *core.ConfigMap) { c.Data["another"] = "1" },
		func(c *core.ConfigMap) { c.BinaryData = map[string][]byte{"another": {1}} },
		func(c *core.ConfigMap) { c.Namespace = "another" },
	} {
		c := cm.DeepCopy()
		change(c)
		if matchesControllerArchive(c, rec) {
			t.Error("accepted foreign archive or extra controller input")
		}
	}
}
