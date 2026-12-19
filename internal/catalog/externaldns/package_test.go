package externaldns

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
)

func TestSignatureAndProviders(t *testing.T) {
	p, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"unifi", "route53", "cloudflare"} {
		objs, err := p.Render(provider, "cd-dns-home", "home.example.org", "exampleowner", "192.168.1.1", "Z1234")
		if err != nil || len(objs) != 4 {
			t.Fatal(provider, err, len(objs))
		}
		for _, o := range objs {
			if o.GetNamespace() != "cd-dns-home" || (o.GetName() != "external-dns" && o.GetName() != "external-dns-viewer") {
				t.Fatal(o.GetName(), o.GetNamespace())
			}
			raw, _ := o.MarshalJSON()
			if bytes.Contains(raw, []byte("placeholder")) || strings.Contains(string(raw), "ClusterRole") {
				t.Fatal(string(raw))
			}
		}
	}
	bad := append([]byte(nil), bundle...)
	bad[4] ^= 1
	if _, e := verify(bad); e == nil {
		t.Fatal("unsigned mutation accepted")
	}
}

func TestSignedDNSRollout(t *testing.T) {
	p, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"unifi", "route53", "cloudflare"} {
		t.Run(provider, func(t *testing.T) {
			objects, err := p.Render(provider, "cd-dns-home", "home.example.org", "exampleowner", "console.example.org", "Z1234")
			if err != nil {
				t.Fatal(err)
			}
			data, err := objects[3].MarshalJSON()
			if err != nil {
				t.Fatal(err)
			}
			var deploy apps.Deployment
			if err := json.Unmarshal(data, &deploy); err != nil {
				t.Fatal(err)
			}
			if deploy.Spec.Strategy.Type != apps.RecreateDeploymentStrategyType || (deploy.Spec.Replicas != nil && *deploy.Spec.Replicas != 1) {
				t.Fatal("credential changes must not overlap writers")
			}
			for _, c := range deploy.Spec.Template.Spec.Containers {
				port, path := "http", "/healthz"
				if c.Name == "webhook" {
					port, path = "http-webhook", "/readyz"
				}
				check := func(name string, p *core.Probe, endpoint string, period, failures int32) {
					t.Helper()
					if p == nil || p.HTTPGet == nil || p.HTTPGet.Port.String() != port || p.HTTPGet.Path != endpoint || p.PeriodSeconds != period || p.FailureThreshold != failures || p.TimeoutSeconds != 5 || p.SuccessThreshold != 1 {
						t.Errorf("%s %s probe = %+v", c.Name, name, p)
					}
				}
				check("startup", c.StartupProbe, "/healthz", 5, 60)
				check("liveness", c.LivenessProbe, "/healthz", 10, 6)
				check("readiness", c.ReadinessProbe, path, 5, 2)
			}
		})
	}
}

func TestDNSRollbackTrustIsLimitedToPreviousBundle(t *testing.T) {
	prior, e := Previous()
	if e != nil || prior.Template.Metadata.Version != "1.0.2" || prior.Digest != PreviousDigest {
		t.Fatal("previous release unavailable", e)
	}
	current, e := Load()
	if e != nil || current.Template.Metadata.Version != "1.4.0" || current.Digest != CurrentDigest {
		t.Fatal("review the next upgrade pair", e)
	}
	if _, e := verify(previous); e == nil {
		t.Fatal("previous bundle accepted as current")
	}
	if !reflect.DeepEqual(current.Lock.Images, prior.Lock.Images) || !reflect.DeepEqual(current.CRD, prior.CRD) {
		t.Fatal("probe migration cannot change images or shared API")
	}
	for _, provider := range []string{"unifi", "route53"} {
		normalized := func(pkg *Package) []byte {
			objects, e := pkg.Render(provider, "cd-dns-home", "example.org", "owner", "console.example.org", "Z1")
			if e != nil {
				t.Fatal(e)
			}
			containers := objects[3].Object["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)["containers"].([]any)
			for _, container := range containers {
				c := container.(map[string]any)
				for _, name := range []string{"livenessProbe", "readinessProbe", "startupProbe"} {
					delete(c, name)
				}
			}
			raw, e := json.Marshal(objects)
			if e != nil {
				t.Fatal(e)
			}
			return raw
		}
		if !bytes.Equal(normalized(current), normalized(prior)) {
			t.Fatalf("%s has changes outside the migration", provider)
		}
	}
}

func TestDNSOnboardingBundle(t *testing.T) {
	p, e := Release(OnboardingDigest)
	if e != nil || p.Template.Metadata.Version != "1.1.0" {
		t.Fatal("expected signed onboarding release", e)
	}
	b, e := Release(BaselineDigest)
	if e != nil || !reflect.DeepEqual(b.Renders, p.Renders) || !reflect.DeepEqual(b.Lock, p.Lock) || !reflect.DeepEqual(b.CRD, p.CRD) {
		t.Fatal("1.1.0 must preserve 1.0.3 workloads")
	}
	if _, e := verify(baseline); e == nil {
		t.Fatal("accepted baseline as current")
	}
}

func TestDNSCloudflareBundle(t *testing.T) {
	p, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	prior, e := Release(OnboardingDigest)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(prior.Lock, p.Lock) || !reflect.DeepEqual(prior.CRD, p.CRD) || len(p.Renders) != 3 {
		t.Fatal("unexpected workload change")
	}
	for id, render := range prior.Renders {
		if !reflect.DeepEqual(render, p.Renders[id]) {
			t.Fatalf("changed %s", id)
		}
	}
	objects, e := p.Render("cloudflare", "cd-dns-cf", "desk.test", "cd-owner", "", "zoneid")
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := objects[3].MarshalJSON()
	var dep apps.Deployment
	if json.Unmarshal(raw, &dep) != nil {
		t.Fatal("deployment")
	}
	c := dep.Spec.Template.Spec.Containers[0]
	for _, arg := range []string{"--zone-id-filter=zoneid", "--domain-filter=desk.test", "--txt-owner-id=cd-owner", "--policy=upsert-only", "--registry=txt", "--managed-record-types=A", "--provider=cloudflare"} {
		if !strings.Contains(string(raw), `"`+arg+`"`) {
			t.Fatal(arg)
		}
	}
	if len(c.Env) != 1 || c.Env[0].Name != "CF_API_TOKEN" || c.Env[0].ValueFrom.SecretKeyRef.Key != "CF_API_TOKEN" || c.Env[0].Value != "" {
		t.Fatal("token binding")
	}
}

func TestDNSExperienceUpgradePreservesProviders(t *testing.T) {
	prior, e := Release(CloudflareDigest)
	if e != nil || prior.Template.Metadata.Version != "1.2.0" {
		t.Fatal("1.2.0 unavailable", e)
	}
	current, e := Load()
	if e != nil || !reflect.DeepEqual(current.Renders, prior.Renders) || !reflect.DeepEqual(current.Lock, prior.Lock) || !reflect.DeepEqual(current.CRD, prior.CRD) {
		t.Fatal("unexpected changes to provider runtime", e)
	}
	if _, e := verify(cloudflare); e == nil {
		t.Fatal("previous package accepted as current")
	}
}

func TestDNSAuthBundle(t *testing.T) {
	old, e := Release(ExperienceDigest)
	if e != nil || len(old.Authentication) != 0 {
		t.Fatal(e)
	}
	p, e := Load()
	if e != nil || !reflect.DeepEqual(p.Renders, old.Renders) || !reflect.DeepEqual(p.Lock, old.Lock) {
		t.Fatal("changed workload", e)
	}
	render := func(pkg *Package, host, id string) bool {
		o, e := pkg.RenderWithConsole("unifi", "cd-dns-ui", "desk.test", "owner", host, "site", id)
		if e != nil {
			return false
		}
		raw, _ := json.Marshal(o)
		return bytes.Contains(raw, []byte("UNIFI_CONSOLE_ID")) && bytes.Contains(raw, []byte(id))
	}
	if !render(p, "api.ui.com", "ab:cd") || render(old, "api.ui.com", "ab:cd") || render(p, "api.ui.com", "../path") || render(p, "local.test", "ab:cd") || render(p, "local.test", "") {
		t.Fatal("connector scope")
	}
}
