// Package externaldns verifies the bundled, offline ExternalDNS application.
package externaldns

import (
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	app "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// One development publisher for this specific bundled recipe only.
const publisher = "9e3fd280f54e31a93182a04f4e02b736c336f0f270f6aa3775e7a337d19f450d"
const experienceKey = "5c839bf2c79553e63abeb95399911f506bd46c381f2f3024c1bfe2409a7ae9b4"
const cloudflareKey = "d1ce034211ad5abe50bff3c5abc62ae264980ce5077d3581cbe4ea8c7f5eec98"
const onboardingKey = "444c4d242bb7597d3d553ab5fa09d11649e0c8b16d9461707edca69ea27f0721"
const baselineKey = "e1ae1b975c13c46643e4c82f75f18c7300e9cfc2a289dde5d9f66eebcea6f1a5"

//go:embed package.json
var bundle []byte

//go:embed package.sig
var signature string

//go:embed experience.json
var experience []byte

//go:embed experience.sig
var experienceSignature string

type Package struct {
	Authentication []string
	ConsoleEnv     string
	Template       app.Template
	Lock           app.Lock
	Renders        map[string][]u.Unstructured
	CRD            u.Unstructured
	Digest         string
}

func Load() (*Package, error) { return verify(bundle) }
func verify(data []byte) (*Package, error) {
	p, e := verifySigned(data, publisher, signature)
	if e != nil || p.Digest != CurrentDigest || p.Template.Metadata.Version != "1.4.0" {
		return nil, errors.New("invalid ExternalDNS 1.4.0 bundle")
	}
	return p, nil
}

func verifySigned(data []byte, signer, signature string) (*Package, error) {
	pub, _ := hex.DecodeString(signer)
	sig, err := hex.DecodeString(strings.TrimSpace(signature))
	invalid := errors.New("ExternalDNS package verification failed")
	if err != nil || !ed25519.Verify(pub, data, sig) {
		return nil, invalid
	}
	var p Package
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	if err := p.Template.Validate(); err != nil {
		return nil, err
	}
	if err := p.Lock.Validate(p.Template); err != nil {
		return nil, err
	}
	if p.Template.Metadata.ID != "external-dns" || p.CRD.GetName() != "dnsendpoints.externaldns.k8s.io" {
		return nil, invalid
	}
	providers := map[string]int{"route53": 1, "unifi": 2}
	switch p.Template.Metadata.Version {
	case "1.4.0":
		if !slices.Equal(p.Authentication, []string{"unifi-local", "unifi-cloud", "aws-keys", "aws-stack", "cloudflare-account", "cloudflare-user", "kubernetes-secret"}) || p.ConsoleEnv != "UNIFI_CONSOLE_ID" {
			return nil, invalid
		}
		fallthrough
	case "1.2.0", "1.3.0":
		providers["cloudflare"] = 1
	case "1.0.2", "1.0.3", "1.1.0":
	default:
		return nil, invalid
	}
	if len(p.Renders) != len(providers) || len(p.Template.Spec.Deployment.Profiles) != len(providers) || len(p.Lock.Images) != 2 {
		return nil, invalid
	}
	for provider, count := range providers {
		objects, err := p.Render(provider, "cd-dns-verify", "desk.test", "verified", "console.desk.test", "Z1")
		if err != nil {
			return nil, invalid
		}
		pod, ok, err := u.NestedMap(objects[3].Object, "spec", "template", "spec")
		if !ok || err != nil || pod["initContainers"] != nil {
			return nil, invalid
		}
		containers, ok, err := u.NestedSlice(pod, "containers")
		if err != nil || !ok || len(containers) != count {
			return nil, invalid
		}
		for i, raw := range containers {
			container, ok := raw.(map[string]any)
			lock := p.Lock.Images[i]
			if !ok || container["image"] != lock.Ref || lock.Platforms["arm64"] == "" || lock.Platforms["amd64"] == "" {
				return nil, invalid
			}
		}
	}
	p.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(data))
	return &p, nil
}

// Only substitute string leaves. No YAML, expressions or user-supplied keys.
func bind(v any, r *strings.Replacer) any {
	switch x := v.(type) {
	case string:
		return r.Replace(x)
	case map[string]any:
		for k, val := range x {
			x[k] = bind(val, r)
		}
	case []any:
		for i, val := range x {
			x[i] = bind(val, r)
		}
	}
	return v
}

func (p *Package) Render(provider, ns, zone, owner, host, target string) ([]*u.Unstructured, error) {
	profile, ok := p.Template.Profile(provider)
	objs := p.Renders[provider]
	invalid := errors.New("Unsupported DNS controller profile")
	if !ok || !profile.Permissions.RuntimeAPIAccess || len(objs) != 4 {
		return nil, invalid
	}
	r := strings.NewReplacer("nsplaceholder", ns, "zone.placeholder", zone, "ownerplaceholder", owner, "host.placeholder", host, "siteplaceholder", target)
	out := make([]*u.Unstructured, 0, len(objs))
	for i, kind := range []string{"ServiceAccount", "Role", "RoleBinding", "Deployment"} {
		o := objs[i].DeepCopy()
		if o.GetKind() != kind {
			return nil, invalid
		}
		bind(o.Object, r)
		o.SetNamespace(ns)
		// Resources are created by this adapter, never adopted by Helm.
		labels := o.GetLabels()
		labels["app.kubernetes.io/managed-by"] = "clusterdesk"
		delete(labels, "helm.sh/chart")
		labels["clusterdesk.local/dns-profile"] = owner
		o.SetLabels(labels)
		out = append(out, o)
	}
	return out, nil
}

// The previous development bundle was re-signed for rollback. This separate
// verifier has no authority to replace the current package or sign new releases.
const PreviousDigest = "sha256:f715a7545b7b0188b98ed391162562a26e1ca9ac9b604fa86ea084ed56aec67b"
const CurrentDigest = "sha256:4b601267e366e6776296fc350fdc4c25705878bb65544fdb12def95446da296c"
const ExperienceDigest = "sha256:9f9e3a1910be8ff3725590b849901b73246c3d477a98c57ff89e17af97081f9f"
const CloudflareDigest = "sha256:b719a5bd333619b6f6272951a8c2c7702032abe0101559a1abe61c557534e983"
const OnboardingDigest = "sha256:925444886996e698bf7a8bd87895efab4d7a8e1d172e36045ce536470f5d239f"
const BaselineDigest = "sha256:beafea7d7df9cc839fddfcec5e9ddd481b160538c8d7dd6bb803cbd4440d190c"

//go:embed previous.json
var previous []byte

//go:embed previous.sig
var previousSignature string

func Previous() (*Package, error) {
	p, e := verifySigned(previous, "1caddb14b7855192bb4a8252f0aa28379b79bc1ba0830d23c808368932c07fed", previousSignature)
	if e != nil || p.Digest != PreviousDigest || p.Template.Metadata.Version != "1.0.2" {
		return nil, errors.New("invalid ExternalDNS rollback bundle")
	}
	return p, nil
}

//go:embed baseline.json
var baseline []byte

//go:embed baseline.sig
var baselineSignature string

//go:embed onboarding.json
var onboarding []byte

//go:embed onboarding.sig
var onboardingSignature string

//go:embed cloudflare.json
var cloudflare []byte

//go:embed cloudflare.sig
var cloudflareSignature string

// Release accepts only the reviewed development releases. Each historic
// signature has independent trust and cannot authorize a new bundle.
func Release(pin string) (*Package, error) {
	switch pin {
	case CurrentDigest:
		return Load()
	case PreviousDigest:
		return Previous()
	case ExperienceDigest:
		p, e := verifySigned(experience, experienceKey, experienceSignature)
		if e == nil && p.Digest == pin && p.Template.Metadata.Version == "1.3.0" {
			return p, nil
		}
	case CloudflareDigest:
		p, e := verifySigned(cloudflare, cloudflareKey, cloudflareSignature)
		if e == nil && p.Digest == pin && p.Template.Metadata.Version == "1.2.0" {
			return p, nil
		}
	case OnboardingDigest:
		p, e := verifySigned(onboarding, onboardingKey, onboardingSignature)
		if e == nil && p.Digest == pin && p.Template.Metadata.Version == "1.1.0" {
			return p, nil
		}
	case BaselineDigest:
		p, e := verifySigned(baseline, baselineKey, baselineSignature)
		if e == nil && p.Digest == pin && p.Template.Metadata.Version == "1.0.3" {
			return p, nil
		}
	}
	return nil, errors.New("unknown ExternalDNS release")
}

var consoleID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9:_-]{0,127}$")

func ValidConsoleID(id string) bool { return consoleID.MatchString(id) }

func (p *Package) RenderWithConsole(provider, ns, zone, owner, host, target, id string) ([]*u.Unstructured, error) {
	objects, err := p.Render(provider, ns, zone, owner, host, target)
	if err != nil || id == "" {
		return objects, err
	}
	invalid := errors.New("Unsupported UniFi cloud connector")
	if provider != "unifi" || host != "api.ui.com" || !ValidConsoleID(id) || !slices.Contains(p.Authentication, "unifi-cloud") {
		return nil, invalid
	}
	path := []string{"spec", "template", "spec", "containers"}
	containers, ok, e := u.NestedSlice(objects[3].Object, path...)
	if e != nil || !ok || len(containers) != 2 {
		return nil, invalid
	}
	webhook, ok := containers[1].(map[string]any)
	if !ok {
		return nil, invalid
	}
	env, ok := webhook["env"].([]any)
	if !ok {
		return nil, invalid
	}
	webhook["env"] = append(env, map[string]any{"name": p.ConsoleEnv, "value": id})
	if e = u.SetNestedSlice(objects[3].Object, containers, path...); e != nil {
		return nil, e
	}
	return objects, nil
}
