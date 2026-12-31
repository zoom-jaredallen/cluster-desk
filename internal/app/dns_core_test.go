package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const coreTestMain = `.:53 {
    errors
    health
    ready
    kubernetes lab.internal in-addr.arpa ip6.arpa {
        pods insecure
        fallthrough in-addr.arpa ip6.arpa
    }
    hosts /etc/coredns/NodeHosts {
        ttl 60
        reload 15s
        fallthrough
    }
    cache 30
    reload
    import /etc/coredns/custom/*.override
    forward . /etc/resolv.conf
}
import /etc/coredns/custom/*.server
`

type coreFixture struct {
	main, custom *core.ConfigMap
	service      *core.Service
	deploy       *apps.Deployment
	denied       bool
	patchStatus  int
}

func newCoreFixture() coreFixture {
	metadata := func(name string) meta.ObjectMeta {
		return meta.ObjectMeta{Name: name, Namespace: "kube-system", UID: "uid", ResourceVersion: "17"}
	}
	f := coreFixture{
		main:    &core.ConfigMap{ObjectMeta: metadata("coredns"), Data: map[string]string{"Corefile": coreTestMain}},
		custom:  &core.ConfigMap{ObjectMeta: metadata("coredns-custom"), Data: map[string]string{"ad.server": "ad.test:53 {\n errors\n cache 30\n forward . 192.0.2.55\n}\n", "clusterdesk-pods.server": coreTestServer, "clusterdesk-pods.zone": coreTestEmpty}},
		service: &core.Service{ObjectMeta: metadata("kube-dns"), Spec: core.ServiceSpec{Type: core.ServiceTypeClusterIP, ClusterIP: "10.43.0.10", Selector: map[string]string{"k8s-app": "kube-dns"}, Ports: []core.ServicePort{{Port: 53, Protocol: "UDP"}, {Port: 53, Protocol: "TCP"}}}},
		deploy:  &apps.Deployment{ObjectMeta: metadata("coredns"), Status: apps.DeploymentStatus{ReadyReplicas: 1, AvailableReplicas: 1}},
	}
	tpl := &f.deploy.Spec.Template
	tpl.Labels = map[string]string{"k8s-app": "kube-dns"}
	tpl.Spec.Containers = []core.Container{{Name: "coredns", Args: []string{"-conf", "/etc/coredns/Corefile"}, VolumeMounts: []core.VolumeMount{{Name: "main", MountPath: "/etc/coredns"}, {Name: "custom", MountPath: "/etc/coredns/custom"}}}}
	tpl.Spec.Volumes = []core.Volume{
		{Name: "main", VolumeSource: core.VolumeSource{ConfigMap: &core.ConfigMapVolumeSource{LocalObjectReference: core.LocalObjectReference{Name: "coredns"}, Items: []core.KeyToPath{{Key: "Corefile", Path: "Corefile"}}}}},
		{Name: "custom", VolumeSource: core.VolumeSource{ConfigMap: &core.ConfigMapVolumeSource{LocalObjectReference: core.LocalObjectReference{Name: "coredns-custom"}}}},
	}
	return f
}

func (f coreFixture) clients(t *testing.T) (*kube.Clients, chan string) {
	t.Helper()
	srv, patches := f.upstream(t)
	return kube.NewClients(srv.URL, srv.Client()), patches
}

func (f coreFixture) upstream(t *testing.T) (*httptest.Server, chan string) {
	t.Helper()
	const base = "/api/v1/namespaces/kube-system/"
	const custom = base + "configmaps/coredns-custom"
	data := map[string][]byte{}
	for path, obj := range map[string]any{custom: f.custom, base + "configmaps/coredns": f.main, base + "services/kube-dns": f.service, "/apis/apps/v1/namespaces/kube-system/deployments/coredns": f.deploy} {
		data[path], _ = json.Marshal(obj)
	}
	patches := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == base+"configmaps/"+dnsRegistryName {
			certTestError(w, 404, "absent")
			return
		}
		if r.URL.Path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
			var q struct {
				Spec struct {
					ResourceAttributes struct{ Name, Namespace, Resource, Verb string }
				}
			}
			if json.NewDecoder(r.Body).Decode(&q) != nil {
				t.Error("invalid access review")
			}
			a := q.Spec.ResourceAttributes
			if a.Name != "coredns-custom" || a.Namespace != "kube-system" || a.Resource != "configmaps" || a.Verb != "patch" {
				t.Error(a)
			}
			fmt.Fprint(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":true}}`)
			return
		}
		if strings.Contains(r.URL.Path, "/kustomizations/") {
			w.WriteHeader(403)
			return
		}
		body, ok := data[r.URL.Path]
		if !ok {
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		if r.URL.Path == custom && f.denied {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"message":"PRIVATE"}`)
			return
		}
		if string(body) == "null" {
			w.WriteHeader(404)
			return
		}
		if r.Method != "GET" {
			if r.Method != "PATCH" || r.URL.Path != custom || r.Header.Get("Content-Type") != "application/json-patch+json" {
				t.Errorf("unexpected write %s %s", r.Method, r.URL.Path)
			}
			b, _ := io.ReadAll(r.Body)
			patches <- string(b)
			if f.patchStatus != 0 {
				w.WriteHeader(f.patchStatus)
				fmt.Fprint(w, `{"message":"PRIVATE"}`)
				return
			}
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, patches
}

func coreIntent() client.DNSIntent {
	return client.DNSIntent{Action: "create", Destination: "pods", Name: "build.pods.home.arpa", Type: "A", Values: []string{"192.0.2.5"}, Ttl: 300}
}

func coreError(t *testing.T, err error, code int) {
	t.Helper()
	var status *kube.Error
	if !errors.As(err, &status) || status.Code != code || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatalf("want safe status %d, got %v", code, err)
	}
}

func TestDNSCoreBootstrap(t *testing.T) {
	for _, missing := range []bool{true, false} {
		f := newCoreFixture()
		if missing {
			f.custom = nil
		} else {
			delete(f.custom.Data, "clusterdesk-pods.server")
			delete(f.custom.Data, "clusterdesk-pods.zone")
		}
		c, writes := f.clients(t)
		b := coreTestZone().binding
		d, err := dnsCore(t.Context(), c, b, nil)
		if err != nil || !d.Destination.CanReview || d.Destination.CanLookup || d.Destination.Policy != "bootstrap" {
			t.Fatal(d, err)
		}
		s, err := dnsCore(t.Context(), c, b, &client.DNSIntent{Destination: "pods", Action: "bootstrap"})
		if err != nil || s.Execute != nil || s.Review.Mode != "git" || len(writes) != 0 {
			t.Fatal(s, err)
		}
		var fragment struct{ Data map[string]string }
		if json.Unmarshal([]byte(s.Review.Fragment), &fragment) != nil || len(fragment.Data) != 2 || fragment.Data["clusterdesk-pods.server"] != coreTestServer || fragment.Data["clusterdesk-pods.zone"] != coreTestEmpty {
			t.Fatal(s.Review.Fragment)
		}
		in := coreIntent()
		if _, err = dnsCore(t.Context(), c, b, &in); err == nil {
			t.Fatal("create without bootstrap")
		}
	}
}

func TestDNSCoreDirectAndLookup(t *testing.T) {
	f := newCoreFixture()
	c, writes := f.clients(t)
	b := coreTestZone().binding
	resolver, serial, err := dnsCoreAuthority(t.Context(), c, b)
	if err != nil || resolver != "10.43.0.10" || serial != 1 {
		t.Fatal(resolver, serial, err)
	}
	in := coreIntent()
	s, err := dnsCore(t.Context(), c, b, &in)
	if err != nil || s.Execute == nil || s.Bind == "" || s.Review.Mode != "direct" || len(writes) != 0 || !s.Destination.CanLookup {
		t.Fatal(s, err)
	}
	if err := s.Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(writes) != 1 {
		t.Fatal("expected one patch")
	}
	var ops []struct{ Op, Path, Value string }
	if err := json.Unmarshal([]byte(<-writes), &ops); err != nil {
		t.Fatal(err)
	}
	zone := strings.Replace(coreTestEmpty, " 1 ", " 2 ", 1) + "build.pods.home.arpa. 300 IN A 192.0.2.5\n"
	if len(ops) != 4 {
		t.Fatal(ops)
	}
	for i, want := range [][3]string{{"test", "/metadata/uid", "uid"}, {"test", "/metadata/resourceVersion", "17"}, {"test", "/data/clusterdesk-pods.zone", coreTestEmpty}, {"replace", "/data/clusterdesk-pods.zone", zone}} {
		if [3]string{ops[i].Op, ops[i].Path, ops[i].Value} != want {
			t.Fatal(ops)
		}
	}
	f.custom.Data["clusterdesk-pods.zone"] = zone
	f.custom.ResourceVersion = "18"
	c, writes = f.clients(t)
	d, err := dnsCore(t.Context(), c, b, nil)
	if err != nil || len(d.Records) != 1 || !d.Records[0].Editable || d.Records[0].Revision != "18" {
		t.Fatal(d, err)
	}
	_, err = dnsCore(t.Context(), c, b, &in)
	coreError(t, err, 409)
	in.Action = "update"
	in.UID = "uid"
	in.Revision = "17"
	in.SourceName = "coredns-custom"
	in.Ttl = 60
	_, err = dnsCore(t.Context(), c, b, &in)
	coreError(t, err, 409)
	in.Revision = "18"
	update, err := dnsCore(t.Context(), c, b, &in)
	if err != nil || !strings.Contains(update.Review.After, "60 IN A") || update.Bind == s.Bind {
		t.Fatal(update, err)
	}
	in.Action = "delete"
	in.Ttl = 300
	del, err := dnsCore(t.Context(), c, b, &in)
	if err != nil || del.Review.Confirm != in.Name || !strings.Contains(del.Review.After, " 3 3600") || strings.Contains(del.Review.After, in.Name) || len(writes) != 0 {
		t.Fatal(del, err)
	}
}

func TestDNSCoreOwnership(t *testing.T) {
	for _, owner := range []string{"flux", "helm", "reference", "binding", "observe"} {
		t.Run(owner, func(t *testing.T) {
			f := newCoreFixture()
			b := coreTestZone().binding
			switch owner {
			case "flux":
				f.custom.Labels = map[string]string{"kustomize.toolkit.fluxcd.io/name": "infra"}
			case "helm":
				f.custom.Annotations = map[string]string{"meta.helm.sh/release-name": "dns"}
			case "reference":
				f.custom.OwnerReferences = []meta.OwnerReference{{Kind: "Controller"}}
			case "binding":
				b.Mode = "git"
				b.GitURL = "https://example.test/infra"
			case "observe":
				b.Mode = "observe"
			}
			c, writes := f.clients(t)
			in := coreIntent()
			s, err := dnsCore(t.Context(), c, b, &in)
			if len(writes) != 0 || s.Execute != nil {
				t.Fatal("unsafe write")
			}
			if owner == "observe" {
				coreError(t, err, 403)
				return
			}
			if err != nil || s.Review.Mode != "git" || s.Review.GitURL != b.GitURL || !strings.Contains(s.Review.Before, "17") || !strings.Contains(s.Review.Fragment, "clusterdesk-pods.zone") || strings.Contains(s.Review.Fragment, ".server") || strings.Contains(fmt.Sprint(s.Review), "192.0.2.55") {
				t.Fatal(s, err)
			}
		})
	}
}

func TestDNSCoreUnsafeConfig(t *testing.T) {
	for name, change := range map[string]func(*coreFixture){
		"server drift":  func(f *coreFixture) { f.custom.Data["clusterdesk-pods.server"] += "\n" },
		"partial setup": func(f *coreFixture) { delete(f.custom.Data, "clusterdesk-pods.zone") },
		"cluster domain": func(f *coreFixture) {
			f.main.Data["Corefile"] = strings.Replace(coreTestMain, "lab.internal", "home.arpa", 1)
		},
		"nested import": func(f *coreFixture) { f.custom.Data["extra.server"] = "import /elsewhere" },
		"missing import": func(f *coreFixture) {
			f.main.Data["Corefile"] = strings.Replace(coreTestMain, "import /etc/coredns/custom/*.server", "# removed", 1)
		},
		"overlap": func(f *coreFixture) { f.custom.Data["extra.server"] = "child.PODS.home.arpa.:53 {\n errors\n}\n" },
		"forward": func(f *coreFixture) { f.custom.Data["extra.override"] = "forward home.arpa 192.0.2.55\n" },
		"binary":  func(f *coreFixture) { f.custom.BinaryData = map[string][]byte{"extra.server": {1}} },
		"subpath": func(f *coreFixture) { f.deploy.Spec.Template.Spec.Containers[0].VolumeMounts[1].SubPath = "x" },
		"restricted projection": func(f *coreFixture) {
			f.deploy.Spec.Template.Spec.Volumes[1].ConfigMap.Items = []core.KeyToPath{{Key: "ad.server", Path: "ad.server"}}
		},
		"wrong Corefile": func(f *coreFixture) { f.deploy.Spec.Template.Spec.Containers[0].Args = []string{"-conf", "/other"} },
		"headless":       func(f *coreFixture) { f.service.Spec.ClusterIP = "None" },
		"immutable":      func(f *coreFixture) { f.custom.Immutable = new(true) },
		"serial overflow": func(f *coreFixture) {
			f.custom.Data["clusterdesk-pods.zone"] = strings.Replace(coreTestEmpty, " 1 ", " 4294967295 ", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCoreFixture()
			change(&f)
			c, writes := f.clients(t)
			b := coreTestZone().binding
			d, err := dnsCore(t.Context(), c, b, nil)
			if err != nil || d.Destination.CanReview || d.Destination.Status != "blocked" || d.Destination.Message == "" || slices.ContainsFunc(d.Records, func(r client.DNSRecord) bool { return r.Editable }) {
				t.Fatal(d, err)
			}
			in := coreIntent()
			if s, err := dnsCore(t.Context(), c, b, &in); err == nil || s.Execute != nil || len(writes) != 0 {
				t.Fatal("unsafe change")
			}
		})
	}
}

func TestDNSCoreUpstreamErrors(t *testing.T) {
	f := newCoreFixture()
	f.denied = true
	c, _ := f.clients(t)
	b := coreTestZone().binding
	_, err := dnsCore(t.Context(), c, b, nil)
	coreError(t, err, 403)
	f.denied = false
	f.patchStatus = 422
	c, writes := f.clients(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := dnsCore(ctx, c, b, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	in := coreIntent()
	s, err := dnsCore(t.Context(), c, b, &in)
	if err != nil {
		t.Fatal(err)
	}
	coreError(t, s.Execute(t.Context()), 409)
	if len(writes) != 1 {
		t.Fatal("unexpected retry")
	}
}

func TestDNSCoreReadOnlyInventoryAndWarnings(t *testing.T) {
	f := newCoreFixture()
	f.custom.Data["clusterdesk-pods.zone"] += "build.pods.home.arpa. 300 IN A 192.0.2.5\n"
	f.custom.Immutable = new(true)
	c, _ := f.clients(t)
	b := coreTestZone().binding
	s, err := dnsCore(t.Context(), c, b, nil)
	if err != nil || !s.Destination.CanLookup || s.Destination.CanReview || len(s.Records) != 1 || s.Records[0].Editable || len(s.Warnings) == 0 {
		t.Fatal(s, err)
	}
	f.custom.Immutable = nil
	f.deploy = nil
	c, _ = f.clients(t)
	s, err = dnsCore(t.Context(), c, b, nil)
	if err != nil || s.Destination.CanLookup || len(s.Records) != 1 || s.Records[0].Editable || len(s.Warnings) == 0 {
		t.Fatal(s, err)
	}
}

func TestDNSCoreAdditionalGuardrails(t *testing.T) {
	b := coreTestZone().binding
	in := coreIntent()
	for name, change := range map[string]func(*coreFixture){
		"inline host collision": func(f *coreFixture) {
			f.main.Data["Corefile"] = strings.Replace(coreTestMain, "ttl 60", "192.0.2.55 build.pods.home.arpa\n ttl 60", 1)
		},
		"alternate file consumer": func(f *coreFixture) {
			f.custom.Data["other.server"] = "other.test {\n file /etc/coredns/custom/clusterdesk-pods.zone other.test\n}\n"
		},
		"NodeHosts":        func(f *coreFixture) { f.main.Data["NodeHosts"] = "192.0.2.55 BUILD.pods.home.arpa.\n" },
		"missing revision": func(f *coreFixture) { f.custom.ResourceVersion = "" },
		"no ready replica": func(f *coreFixture) { f.deploy.Status.ReadyReplicas = 0 },
		"service selector": func(f *coreFixture) { f.service.Spec.Selector["k8s-app"] = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newCoreFixture()
			change(&f)
			c, _ := f.clients(t)
			if s, err := dnsCore(t.Context(), c, b, &in); err == nil || s.Execute != nil {
				t.Fatal("unsafe change")
			}
		})
	}
	f := newCoreFixture()
	f.custom.Annotations = map[string]string{"helm.cattle.io/chart": "owner"}
	c, _ := f.clients(t)
	s, err := dnsCore(t.Context(), c, b, &in)
	if err != nil || s.Execute != nil || s.Review.Mode != "git" {
		t.Fatal(s, err)
	}
}

func TestDNSCoreDeniedPatchAndReplacedSource(t *testing.T) {
	f := newCoreFixture()
	f.patchStatus = 403
	b := coreTestZone().binding
	c, writes := f.clients(t)
	in := coreIntent()
	s, err := dnsCore(t.Context(), c, b, &in)
	if err != nil {
		t.Fatal(err)
	}
	coreError(t, s.Execute(t.Context()), 403)
	if len(writes) != 1 {
		t.Fatal("unexpected retry")
	}
	f.custom.Data["clusterdesk-pods.zone"] += "build.pods.home.arpa. 300 IN A 192.0.2.5\n"
	c, _ = f.clients(t)
	in.Action = "delete"
	in.UID = "replaced"
	in.Revision = "17"
	_, err = dnsCore(t.Context(), c, b, &in)
	coreError(t, err, 409)
	in.UID = "uid"
	in.Values = []string{"192.0.2.6"}
	_, err = dnsCore(t.Context(), c, b, &in)
	coreError(t, err, 409)
}

func TestDNSIndependentHosts(t *testing.T) {
	p := coreImports{zone: "pods.home.arpa"}
	for _, tc := range []struct {
		name string
		ok   bool
	}{{"guard.other.test", true}, {"vm.pods.home.arpa", false}} {
		block := "other.test:53 {\n hosts {\n 192.0.2.7 " + tc.name + "\n }\n}\n"
		if p.scan(block, "server") != tc.ok {
			t.Errorf("unexpected import result for %s", tc.name)
		}
	}
}
