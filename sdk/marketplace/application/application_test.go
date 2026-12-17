package application

import (
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"os"
	"strings"
	"testing"
)

func example(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/jellyfin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTemplate(t *testing.T) {
	raw := string(example(t))
	if _, err := Parse([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{
		{"documentation: https://github.com/jellyfin/jellyfin-helm", "documentation: https://jellyfin.org/\n  website: https://example.org/redirect?url=https://other.org"},
		{"documentation: https://github.com/jellyfin/jellyfin-helm", "documentation: https://jellyfin.org/\n  website: https://user@example.org/"},
		{"archiveDigest:", "upstreamStable: 9.9.9-rc.1\n    archiveDigest:"},
		{"v1alpha1", "v2"}, {"https://jellyfin.github.io", "OCI://jellyfin.github.io"}, {"kind:", "extra: true\nkind:"}, {"kind:", "kind: ApplicationTemplate\nkind:"},
		{"kind: ApplicationTemplate", "Kind: ApplicationTemplate"}, {"Media]", "&ref Media, *ref]"},
		{"[arm64, amd64]", "[amd64]"}, {"credentials: []", "credentials: null"},
		{"[persistence, config, existingClaim]", "[image]"}, {"[persistence, config, existingClaim]", "[persistence, media, readOnly]"},
		{"path: /,", "path: //evil,"}, {"path: /,", "path: /%2e%2e/,"}, {"500m", "{{ tpl }}"},
		{"required: true", "required: \"true\""}, {"servicePort: 8096", "servicePort: 99999"},
		{"minimum: null", "minimum: {scope: pod, cpu: -1, memory: 1Gi, storage: 1Gi}"},
		{"tls: edge", "tls: missing"}, {"id: media", "id: config"}, {"runtimeApiAccess: false", "runtimeApiAccess: null"},
		{"kind: ApplicationTemplate", "kind: ApplicationTemplate\n---"},
	} {
		in := strings.Replace(raw, pair[0], pair[1], 1)
		if in == raw {
			t.Fatalf("bad test %s", pair[0])
		}
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("accepted %s", pair[1])
		}
	}
}

type exampleCase struct {
	Expected map[string]string `json:"expected"`
	Name     string            `json:"name"`
	Template Template          `json:"template"`
	Pass     Scenario          `json:"pass"`
	Fail     Scenario          `json:"fail"`
	Want     Status            `json:"want"`
	Reason   string            `json:"reason"`
}

func casesForTest(t *testing.T) []exampleCase {
	var cases []exampleCase
	b, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = Decode(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 11 {
		t.Fatal(len(cases))
	}
	return cases
}
func TestReferenceCases(t *testing.T) {
	for _, c := range casesForTest(t) {
		t.Run(c.Name, func(t *testing.T) {
			if err := c.Template.Validate(); err != nil {
				t.Fatal(err)
			}
			good := Evaluate(c.Template, c.Pass)
			if good.Status != Eligible || good.Digest == "" || !good.Simulation {
				t.Fatalf("positive %+v", good)
			}
			for _, e := range c.Template.Spec.Deployment.Profiles[0].Networking.Endpoints {

				if good.Selected[e.ID] != c.Expected[e.ID] {
					t.Fatalf("unexpected method %v", good.Selected)
				}
			}
			if c.Name == "renovate" && (good.LastExecution == nil || good.LastExecution.Outcome != "failed" || len(good.Selected) != 0 || good.Pending[0] != "jobSuccess") {
				t.Fatalf("job success still requires observation")
			}
			bad := Evaluate(c.Template, c.Fail)
			if bad.Status != c.Want || !strings.Contains(string(canonical(bad.Reasons)), c.Reason) || bad.Digest != "" {
				t.Fatalf("negative %+v", bad)
			}
		})
	}
}

func TestMaterialFacts(t *testing.T) {
	c := casesForTest(t)[1]
	s := c.Pass
	original := Evaluate(c.Template, s)
	r := s.Snapshot.Rendered.Resources
	r[0], r[1] = r[1], r[0]
	if Evaluate(c.Template, s).Digest != original.Digest {
		t.Fatal("order changed digest")
	}
	facts := s.Snapshot.Facts
	k := "binding/config/settings"
	facts[k] = Evidence{State: Satisfied, Identity: "replacement"}
	if got := Evaluate(c.Template, s); got.Digest == "" || got.Digest == original.Digest {
		t.Fatal("replacement must change digest")
	}
	facts[k] = Evidence{State: Satisfied, Stale: true}
	if got := Evaluate(c.Template, s); got.Status != Unverified {
		t.Fatal(got)
	}
	facts["placement"] = Evidence{State: Incompatible}
	if got := Evaluate(c.Template, s); got.Status != Blocked {
		t.Fatal(got)
	}
	delete(s.Intent.Answers, "config")
	facts["placement"] = Evidence{State: Satisfied}
	if got := Evaluate(c.Template, s); got.Status != NeedsInput {
		t.Fatal(got)
	}
	s.Intent.Answers["unknown"] = "do-not-echo"
	if got := Evaluate(c.Template, s); got.Status != Blocked || strings.Contains(string(canonical(got)), "do-not-echo") {
		t.Fatal("untrusted answer")
	}
}

func TestDependencyRules(t *testing.T) {
	c := casesForTest(t)[6]
	s := c.Pass
	deps := c.Template.Spec.Deployment.Profiles[0].Dependencies
	k := "dependency/postgres"
	s.Snapshot.Facts[k] = Evidence{State: Satisfied, Provider: "externalService", Version: "15.0.0"}
	if got := Evaluate(c.Template, s); got.Status != Blocked {
		t.Fatal(got)
	}
	deps[0].Requires = []string{deps[1].ID}
	if c.Template.Validate() == nil {
		t.Fatal("cycle accepted")
	}
	deps[0].Requires = nil
	deps[2].Class = "conflicting"
	s.Policy.PackageDigest = Digest(c.Template)
	s.Snapshot.Facts[k] = Evidence{State: Satisfied, Provider: "externalService", Version: "16.0.0"}
	if got := Evaluate(c.Template, s); got.Status != Blocked {
		t.Fatal(got)
	}
	s.Snapshot.Facts["dependency/cache"] = Evidence{State: Denied}
	if got := Evaluate(c.Template, s); got.Status != Unverified {
		t.Fatal(got)
	}
	s.Snapshot.Facts["dependency/cache"] = Evidence{State: Missing}
	if got := Evaluate(c.Template, s); got.Status != Eligible {
		t.Fatal(got)
	}
}

func TestUnsafeEndpointAlternatives(t *testing.T) {
	c := casesForTest(t)[0]
	web := &c.Template.Spec.Deployment.Profiles[0].Networking.Endpoints[0]
	option := web.Options[1]
	option.ID = "cleartext"
	option.TLS = "offInternal"
	web.Options = append(web.Options, option)
	if c.Template.Validate() == nil {
		t.Fatal("same-audience downgrade allowed")
	}
	web.Options = web.Options[:2]
	web.Ports = append(web.Ports, web.Ports[0])
	web.Ports[1].ServicePortName = "duplicate"
	web.Options = web.Options[:1]
	delete(web.Preferred, "lan")
	if c.Template.Validate() == nil {
		t.Fatal("duplicate port accepted")
	}
}

func TestConditionalInputAndOptionalDependency(t *testing.T) {
	c := casesForTest(t)[0]
	p := &c.Template.Spec.Deployment.Profiles[0]
	p.Configuration.Inputs = []Input{
		{ID: "extra", Type: "boolean", Label: "Extra", Help: "Enable feature", Required: true, ValuesPath: []string{"enabled"}},
		{ID: "label", Type: "text", Label: "Label", Help: "Feature name", Required: true, ValuesPath: []string{"label"}, When: &Condition{Field: "extra", Equals: true}},
	}
	p.Dependencies = []Dependency{{ID: "broker", Kind: "service", Class: "optional", Capability: "mqtt", Providers: []string{"externalService"}}}
	c.Pass.Policy.PackageDigest = Digest(c.Template)
	c.Pass.Intent.Answers = map[string]any{"extra": false, "label": "untrusted"}
	if got := Evaluate(c.Template, c.Pass); got.Status != Blocked {
		t.Fatal(got)
	}
	delete(c.Pass.Intent.Answers, "label")
	if got := Evaluate(c.Template, c.Pass); got.Status != Eligible || len(got.Warnings) != 1 {
		t.Fatal(got)
	}
	c.Pass.Intent.Features = map[string]bool{"broker": true}
	if got := Evaluate(c.Template, c.Pass); got.Status != Unverified {
		t.Fatal(got)
	}
}

func TestUndeclaredEffectsAndPrerequisite(t *testing.T) {
	cases := casesForTest(t)
	c := cases[6]
	c.Pass.Snapshot.Rendered.Images = []string{"immich"}
	if got := Evaluate(c.Template, c.Pass); got.Status != Blocked || got.Digest != "" {
		t.Fatal("helper loss allowed")
	}
	c = cases[6]
	c.Template.Spec.Deployment.Profiles[0].Dependencies[0].Class = "optional"
	c.Pass.Policy.PackageDigest = Digest(c.Template)
	delete(c.Pass.Snapshot.Facts, "dependency/postgres")
	if got := Evaluate(c.Template, c.Pass); got.Status != Blocked || got.Digest != "" {
		t.Fatal("optional prerequisite allowed")
	}
	c = cases[7]
	c.Pass.Snapshot.Rendered.Ports = append(c.Pass.Snapshot.Rendered.Ports, Exposure{Endpoint: "admin", Transport: "TCP", Port: 80, Audience: "lan"})
	if got := Evaluate(c.Template, c.Pass); got.Status != Blocked || got.Digest != "" {
		t.Fatal("extra exposure allowed")
	}
}

func TestSeparateProfiles(t *testing.T) {
	cases := casesForTest(t)
	ha := cases[5]
	ha.Fail.Intent.Profile = "manual"
	if got := Evaluate(ha.Template, ha.Fail); got.Status != Eligible {
		t.Fatal(got)
	}
	c := cases[9]
	agent, _ := c.Template.Profile("agent")
	s := c.Pass
	s.Intent.Profile = agent.ID
	s.Snapshot.Rendered.Workloads = agent.Health.Workloads
	s.Snapshot.Rendered.Resources = agent.Permissions.InstallerResources
	s.Snapshot.Rendered.Elevated = agent.Permissions.ElevatedAccess
	s.Snapshot.Rendered.Images = []string{"agent"}
	s.Policy.RequiredImages = []string{"agent"}
	if got := Evaluate(c.Template, s); got.Status != Blocked {
		t.Fatal(got)
	}
	s.Policy.Elevated = []string{"hostPath"}
	if got := Evaluate(c.Template, s); got.Status != Eligible || len(got.Elevated) != 1 || got.Elevated[0] != "hostPath" {
		t.Fatal(got)
	}
}

func TestPrivateAdapterRejectsNativeTLS(t *testing.T) {
	c := casesForTest(t)[1]
	p := &c.Template.Spec.Deployment.Profiles[0]
	p.TLS[0] = TLS{ID: "offInternal", Termination: "application", CertificateSources: []string{"existingSecret"}, Renewal: "restart", SecretType: "kubernetes.io/tls", CertificateKey: "tls.crt", PrivateKey: "tls.key", Mounts: []string{"/tls"}}
	c.Pass.Policy.PackageDigest = Digest(c.Template)
	if err := c.Template.Validate(); err != nil {
		t.Fatal(err)
	}
	inv := inventory{pods: []core.PodTemplateSpec{{ObjectMeta: meta.ObjectMeta{Labels: map[string]string{"app": "a"}}, Spec: core.PodSpec{Containers: []core.Container{{Ports: []core.ContainerPort{{ContainerPort: 8096, Protocol: "TCP"}}}}}}}}
	svc := core.Service{Spec: core.ServiceSpec{Type: "ClusterIP", Selector: map[string]string{"app": "a"}, Ports: []core.ServicePort{{Name: "service", Port: 8096}}}}
	if _, err := inv.inspectService(svc, *p); err == nil || !strings.Contains(err.Error(), "native TLS") {
		t.Fatal(err)
	}
}

func TestExistingArrayBinding(t *testing.T) {
	c := casesForTest(t)[1]
	p := &c.Template.Spec.Deployment.Profiles[0]
	cfg := &p.Configuration
	cfg.FixedValues["extraVolumes"] = []any{map[string]any{"name": "media", "persistentVolumeClaim": map[string]any{"readOnly": true}}}
	path := []string{"extraVolumes", "0", "persistentVolumeClaim", "claimName"}
	cfg.Inputs[1].ValuesPath = path
	if err := c.Template.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Pass.Policy.PackageDigest = Digest(c.Template)
	values, err := Values(c.Template, c.Pass)
	if err != nil {
		t.Fatal(err)
	}
	claim := func(tree map[string]any) map[string]any {
		return tree["extraVolumes"].([]any)[0].(map[string]any)["persistentVolumeClaim"].(map[string]any)
	}
	if claim(values)["claimName"] != c.Pass.Intent.Answers["media"] || claim(values)["readOnly"] != true || claim(cfg.FixedValues)["claimName"] != nil {
		t.Fatal("unbounded binding or mutated locked values")
	}
	for _, invalid := range [][]string{{"extraVolumes", "0"}, {"extraVolumes", "01", "claimName"}, {"extraVolumes", "1", "claimName"}, {"extraVolumes", "0", "persistentVolumeClaim", "readOnly"}, {"extraVolumes", "-1", "claimName"}, {"extraVolumes", "0", "name", "overwrite"}} {
		cfg.Inputs[1].ValuesPath = invalid
		if c.Template.Validate() == nil {
			t.Fatal("accepted invalid list mutation", invalid)
		}
	}
}

func TestImplicitContainerProtocol(t *testing.T) {
	inv := inventory{pods: []core.PodTemplateSpec{{ObjectMeta: meta.ObjectMeta{Labels: map[string]string{"app": "example"}}, Spec: core.PodSpec{Containers: []core.Container{{Ports: []core.ContainerPort{{ContainerPort: 32400}}}}}}}}
	resolve := func(protocol string) bool {
		return inv.resolves(map[string]string{"app": "example"}, core.ServicePort{Port: 32400}, 32400, protocol)
	}
	if !resolve("TCP") || resolve("UDP") {
		t.Fatal("omitted Kubernetes container protocol must resolve only as TCP")
	}
}

func TestTokenlessPodOverride(t *testing.T) {
	var inv = inventory{accounts: map[string]bool{}, objects: map[string]bool{}}
	sa := []byte("apiVersion: v1\nkind: ServiceAccount\nmetadata: {name: dedicated}")
	if _, err := inv.add(sa, Intent{}); err != nil {
		t.Fatal(err)
	}
	pod := core.PodSpec{ServiceAccountName: "dedicated", Containers: []core.Container{{Name: "demo", Image: "example@sha256:" + strings.Repeat("a", 64)}}}
	inspect := func() error { return inv.inspectPod(pod, Profile{}, Intent{}, map[string]bool{}, map[string]bool{}) }
	if inspect() == nil {
		t.Fatal("omitted automount at both levels")
	}
	disabled := false
	pod.AutomountServiceAccountToken = &disabled
	if err := inspect(); err != nil {
		t.Fatal(err)
	}
	enabled := true
	pod.AutomountServiceAccountToken = &enabled
	if inspect() == nil {
		t.Fatal("enabled pod token")
	}
}

func TestChartNamespaceDefault(t *testing.T) {
	raw := string(example(t))
	for _, name := range []string{"media-home", "Bad Name", "kube-system", "../other", "default"} {
		_, err := Parse([]byte(strings.Replace(raw, "suggestedName: jellyfin", "suggestedName: jellyfin\n      chartDefault: "+name, 1)))
		if (err == nil) != (name == "media-home") {
			t.Errorf("chart default %q: %v", name, err)
		}
	}
}

func TestOneClaimMultiplePaths(t *testing.T) {
	raw := string(example(t))
	for _, c := range []struct {
		path  string
		ro    string
		valid bool
	}{{"/seed", "false", true}, {"/config", "false", false}, {"/seed", "true", false}} {
		text := strings.Replace(raw, "mount: /config, readOnly: false}", "mount: /config, readOnly: false}\n          - {input: config, purpose: settings, mount: "+c.path+", readOnly: "+c.ro+"}", 1)
		if _, err := Parse([]byte(text)); (err == nil) != c.valid {
			t.Errorf("%s %s: %v", c.path, c.ro, err)
		}
	}
}

func TestClaimPathEvidence(t *testing.T) {
	inv := inventory{accounts: map[string]bool{"private": true}}
	mounts := map[string]bool{}
	profile := Profile{Storage: []Mount{{Input: "config", Mount: "/seed"}, {Input: "config", Mount: "/data"}}}
	claim := &core.PersistentVolumeClaimVolumeSource{ClaimName: "settings"}
	pod := core.PodSpec{ServiceAccountName: "private", Volumes: []core.Volume{{Name: "data", VolumeSource: core.VolumeSource{PersistentVolumeClaim: claim}}}}
	container := func(mount string) core.Container {
		return core.Container{Image: "example@sha256:" + strings.Repeat("a", 64), VolumeMounts: []core.VolumeMount{{Name: "data", MountPath: mount}}}
	}
	pod.Containers = []core.Container{container("/data")}
	visit := func() error {
		return inv.inspectPod(pod, profile, Intent{Answers: map[string]any{"config": "settings"}}, map[string]bool{}, mounts)
	}
	if err := visit(); err != nil || mounts["/seed"] || !mounts["/data"] {
		t.Fatal("missing initializer must not count", err)
	}
	pod.InitContainers = []core.Container{container("/seed")}
	if err := visit(); err != nil || len(mounts) != 2 || !mounts["/seed"] {
		t.Fatal("missing mount evidence", err)
	}
	pod.InitContainers[0].VolumeMounts[0].ReadOnly = true
	if visit() == nil {
		t.Fatal("unexpected mount mode")
	}
}
