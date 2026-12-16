package app

import (
	"bytes"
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
