package app

import (
	"bytes"
	"clusterdesk.local/clusterdesk/api/client"
	"testing"

	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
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
	if _, n, svc, ok := privateWorkload(raw); !ok || n != 1 || len(svc) != 1 || svc[0] != "test" {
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

func TestPrivatePodAdmissionDrift(t *testing.T) {
	disabled, enabled := false, true
	base := core.Container{Name: "app", Image: "registry.example/app@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Args: []string{"run"}}
	init := *base.DeepCopy()
	init.Name = "seed"
	spec := core.PodSpec{ServiceAccountName: "demo", AutomountServiceAccountToken: &disabled, Containers: []core.Container{base}, InitContainers: []core.Container{init}}
	for _, mode := range []string{"scheduled", "token", "account", "debug", "init", "sidecar", "mount", "volume", "command", "privileged", "host", "image", "requests"} {
		t.Run(mode, func(t *testing.T) {
			pod := spec.DeepCopy()
			pod.NodeName = "worker"
			seconds := int64(300)
			pod.Tolerations = []core.Toleration{{Key: core.TaintNodeUnreachable, Operator: core.TolerationOpExists, Effect: core.TaintEffectNoExecute, TolerationSeconds: &seconds}}
			c := &pod.Containers[0]
			switch mode {
			case "token":
				pod.AutomountServiceAccountToken = &enabled
			case "account":
				pod.ServiceAccountName = "different"
			case "debug":
				pod.EphemeralContainers = []core.EphemeralContainer{{}}
			case "init":
				pod.InitContainers[0].Args = []string{"modified"}
			case "sidecar":
				pod.Containers = append(pod.Containers, base)
			case "mount":
				c.VolumeMounts = []core.VolumeMount{{Name: "other", MountPath: "/new"}}
			case "volume":
				pod.Volumes = []core.Volume{{Name: "unexpected"}}
			case "command":
				c.Command = []string{"different"}
			case "privileged":
				c.SecurityContext = &core.SecurityContext{Privileged: &enabled}
			case "host":
				pod.HostNetwork = true
			case "image":
				c.Image = "example:latest"
			case "requests":
				c.Resources.Claims = []core.ResourceClaim{{Name: "device"}}
			}
			if matchesPrivateExecution(spec, *pod) != (mode == "scheduled") {
				t.Fatal(mode)
			}
		})
	}
}

func TestPrivatePodResourceDefaults(t *testing.T) {
	want := core.PodSpec{ServiceAccountName: "private", Containers: []core.Container{{Name: "demo", Resources: core.ResourceRequirements{Limits: core.ResourceList{core.ResourceMemory: resource.MustParse("256Mi")}}}}}
	got := want.DeepCopy()
	got.Containers[0].Resources.Requests = got.Containers[0].Resources.Limits.DeepCopy()
	if !matchesPrivateExecution(want, *got) || want.Containers[0].Resources.Requests != nil {
		t.Fatal("request default or mutated original")
	}
	got.Containers[0].Resources.Requests[core.ResourceMemory] = resource.MustParse("128Mi")
	if matchesPrivateExecution(want, *got) {
		t.Fatal("accepted modified resource request")
	}
}

func TestPrivateDiscoveryService(t *testing.T) {
	f := applicationFixture(t)
	raw := bytes.ReplaceAll(f.render, []byte("kind: Deployment"), []byte("kind: StatefulSet"))
	raw = bytes.ReplaceAll(raw, []byte("  replicas: 1"), []byte("  replicas: 1\n  serviceName: peer"))
	second := []byte("\n---\napiVersion: v1\nkind: Service\nmetadata: {name: peer}\nspec: {type: ClusterIP, clusterIP: None, publishNotReadyAddresses: true}\n")
	pair := append(raw, second...)
	if _, _, svc, ok := privateWorkload(pair); !ok || len(svc) != 2 || svc[0] != "test" || svc[1] != "peer" {
		t.Fatal("failed to distinguish primary and discovery services")
	}
	for _, invalid := range [][]byte{raw, append(bytes.Clone(pair), second...), bytes.ReplaceAll(pair, []byte("clusterIP: None"), []byte("clusterIP: 10.0.0.1")), bytes.ReplaceAll(pair, []byte("serviceName: peer"), []byte("serviceName: test"))} {
		if _, _, _, ok := privateWorkload(invalid); ok {
			t.Fatal("ambiguous or unrelated discovery service")
		}
	}
}

func TestDiscoveryAddressMustBelongToPod(t *testing.T) {
	pod := &core.Pod{Status: core.PodStatus{PodIPs: []core.PodIP{{IP: "10.0.0.1"}, {IP: "fd00::a"}}}}
	if !matchesPodAddresses([]string{"fd00::a"}, pod) || matchesPodAddresses([]string{"10.0.0.1", "10.0.0.2"}, pod) || matchesPodAddresses(nil, pod) || matchesPodAddresses([]string{"10.0.0.1"}, nil) {
		t.Fatal("unverified discovery address")
	}
}

func TestApplicationRetainedTemplateInventory(t *testing.T) {
	f := applicationFixture(t)
	raw := bytes.ReplaceAll(f.render, []byte("kind: Deployment"), []byte("kind: StatefulSet"))
	raw = bytes.ReplaceAll(raw, []byte("  replicas: 1"), []byte(`  replicas: 1
  serviceName: test
  volumeClaimTemplates:
    - metadata: {name: config}
      spec:
        accessModes: [ReadWriteOnce]
        storageClassName: local-path
        resources: {requests: {storage: 1Gi}}`))
	raw = bytes.ReplaceAll(raw, []byte("        - {name: config, persistentVolumeClaim: {claimName: settings}}"), nil)
	if _, _, _, ok := privateWorkload(raw); ok {
		t.Fatal("implicit storage approval")
	}
	claims := map[string]a.TemplateClaim{}
	pod, _, _, ok := workloadWithClaims(raw, claims)
	if !ok || len(claims) != 1 || claims["config-test-0"].Class != "local-path" {
		t.Fatal("expected retained claim")
	}
	swapped := pod.Spec.DeepCopy()
	swapped.Volumes[0], swapped.Volumes[1] = swapped.Volumes[1], swapped.Volumes[0]
	if !matchesPrivateExecution(pod.Spec, *swapped) {
		t.Fatal("volume ordering is not a mount change")
	}
	swapped.Volumes[0].PersistentVolumeClaim.ClaimName = "unapproved"
	if matchesPrivateExecution(pod.Spec, *swapped) {
		t.Fatal("substituted volume")
	}
	hashes, err := runtimeFingerprints(raw)
	if err != nil || hashes["StatefulSet/test"] == "" {
		t.Fatal("missing template fingerprint")
	}
	for _, edit := range []string{"2Gi", "3Gi"} {
		changed, err := runtimeFingerprints(bytes.ReplaceAll(raw, []byte("1Gi"), []byte(edit)))
		if err != nil || changed["StatefulSet/test"] == hashes["StatefulSet/test"] {
			t.Fatal("unobserved storage change")
		}
	}
}

func TestDownwardAPIAdmissionDefaults(t *testing.T) {
	fingerprint := func(version, path string) string {
		field := &core.ObjectFieldSelector{APIVersion: version, FieldPath: path}
		env := core.EnvVar{Name: "POD_IP", ValueFrom: &core.EnvVarSource{FieldRef: field}}
		template := core.PodTemplateSpec{Spec: core.PodSpec{Containers: []core.Container{{Name: "grafana", Env: []core.EnvVar{env}}}}}
		return workloadFingerprint(template, nil, nil)
	}
	actual := fingerprint("v1", "status.podIP")
	if actual != fingerprint("", "status.podIP") {
		t.Fatal("API default changed the reviewed field reference")
	}
	if actual == fingerprint("v2", "status.podIP") || actual == fingerprint("v1", "status.hostIP") {
		t.Fatal("lost the reviewed field identity")
	}
}

func TestObservedWebBackend(t *testing.T) {
	s := &core.Service{ObjectMeta: meta.ObjectMeta{Namespace: "lab", UID: "svc"}, Spec: core.ServiceSpec{Selector: map[string]string{"app": "media"}, Ports: []core.ServicePort{{Port: 80, TargetPort: intstr.FromString("http")}}}}
	d := &apps.Deployment{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "media", UID: "dep"}}
	d.Spec.Template.Labels = map[string]string{"app": "media"}
	d.Spec.Template.Spec.Containers = []core.Container{{Ports: []core.ContainerPort{{Name: "http", ContainerPort: 8096}}}}
	got := observedWebBackend(s, d, nil)
	if got.ServiceUID != "svc" || got.Kind != "Deployment" || got.UID != "dep" || got.TargetPort == nil || *got.TargetPort != 8096 {
		t.Fatalf("wrong target %+v", got)
	}
	d.Spec.Template.Spec.Containers = append(d.Spec.Template.Spec.Containers, d.Spec.Template.Spec.Containers[0])
	if observedWebBackend(s, d, nil).TargetPort != nil {
		t.Fatal("ambiguous named port")
	}
	s.Spec.Ports[0].TargetPort = intstr.FromInt(8080)
	if got := observedWebBackend(s, nil, &apps.StatefulSet{ObjectMeta: d.ObjectMeta, Spec: apps.StatefulSetSpec{Template: d.Spec.Template}}); got.Kind != "StatefulSet" || *got.TargetPort != 8080 {
		t.Fatal("numeric port")
	}
	d.UID = ""
	if observedWebBackend(s, d, nil).UID != "" {
		t.Fatal("missing identity")
	}
	d.UID = "dep"
	d.Spec.Template.Labels = nil
	if observedWebBackend(s, d, nil).UID != "" {
		t.Fatal("selector mismatch")
	}
}
