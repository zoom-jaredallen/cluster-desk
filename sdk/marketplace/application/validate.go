package application

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
)

var (
	sha     = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
	version = regexp.MustCompile("^(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)$")
	key     = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
)

func id(s string) bool                     { return len(validation.IsDNS1123Label(s)) == 0 }
func one(s string, allowed ...string) bool { return slices.Contains(allowed, s) }
func unique(list []string) bool {
	seen := map[string]bool{}
	for _, v := range list {
		if strings.TrimSpace(v) == "" || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
func allowed(list []string, choices ...string) bool {
	if len(list) == 0 || !unique(list) {
		return false
	}
	for _, s := range list {
		if !one(s, choices...) {
			return false
		}
	}
	return true
}
func validURL(s string, oci bool) bool {
	u, e := url.Parse(s)
	return e == nil && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "https" || oci && u.Scheme == "oci")
}
func local(s string) bool {
	return strings.HasPrefix(s, "/") && path.Clean(s) == s && !strings.ContainsAny(s, "%\\?#:\r\n\t ")
}
func (t Template) Validate() error {
	m, d, c, n := t.Metadata, t.Spec.Distribution, t.Spec.Compatibility, t.Spec.Deployment.Namespace
	if t.APIVersion != Version || t.Kind != "ApplicationTemplate" {
		return fmt.Errorf("unsupported apiVersion or kind")
	}
	if m.Website != "" && !ValidWebsite(m.Website) {
		return fmt.Errorf("invalid project website")
	}
	if !id(m.ID) || !version.MatchString(m.Version) || m.Title == "" || m.Description == "" || len(m.Categories) == 0 || !unique(m.Categories) || !validURL(m.Documentation, false) || m.Icon != "" && m.Icon != "icon.svg" {
		return fmt.Errorf("invalid metadata")
	}
	if !validURL(d.Repository, true) || !id(d.Name) || !version.MatchString(d.Version) || (d.UpstreamStable != "" && !version.MatchString(strings.TrimPrefix(d.UpstreamStable, "v"))) || !sha.MatchString(d.ArchiveDigest) || strings.HasPrefix(strings.ToLower(d.Repository), "oci:") && !sha.MatchString(d.ManifestDigest) || d.ManifestDigest != "" && !sha.MatchString(d.ManifestDigest) {
		return fmt.Errorf("invalid distribution pin")
	}
	if c.OS != "linux" || len(c.Architectures) != 2 || !allowed(c.Architectures, "arm64", "amd64") || !allowed(c.Reconcilers, "k3s", "flux") {
		return fmt.Errorf("invalid compatibility")
	}
	for _, v := range []string{c.MinimumHost, c.MinimumKubernetes} {
		if v != "" && !version.MatchString(v) {
			return fmt.Errorf("invalid minimum version")
		}
	}
	if n.ChartDefault != "" && (!id(n.ChartDefault) || n.ChartDefault == "default" || strings.HasPrefix(n.ChartDefault, "kube-")) {
		return fmt.Errorf("invalid chart namespace default")
	}
	if !id(n.SuggestedName) || n.SuggestedName == "default" || !one(n.PreferredIsolation, "dedicated", "shared") || !allowed(n.Choices, "existing", "create") {
		return fmt.Errorf("invalid namespace guidance")
	}
	profiles := t.Spec.Deployment.Profiles
	if len(profiles) == 0 || len(profiles) > 32 {
		return fmt.Errorf("expected 1 to 32 profiles")
	}
	seen := map[string]bool{}
	for i, p := range profiles {
		if !id(p.ID) || seen[p.ID] {
			return fmt.Errorf("profiles[%d].id invalid or duplicate", i)
		}
		seen[p.ID] = true
		if err := p.validate(); err != nil {
			return fmt.Errorf("profiles[%d]: %w", i, err)
		}
	}
	return nil
}

func (r Resources) valid() bool {
	if r.Workload == "" {
		return false
	}
	var last []resource.Quantity
	scope := ""
	for _, s := range []*Size{r.Minimum, r.Recommended} {
		if s == nil {
			continue
		}
		if r.Evidence == "" || !one(s.Scope, "pod", "installation") || scope != "" && scope != s.Scope {
			return false
		}
		scope = s.Scope
		for i, v := range []string{s.CPU, s.Memory, s.Storage} {
			q, err := resource.ParseQuantity(v)
			if err != nil || q.Sign() < 0 || i != 2 && q.IsZero() || i < len(last) && q.Cmp(last[i]) < 0 {
				return false
			}
			last = append(last, q)
		}
	}
	return true
}

func (p Profile) validate() error {
	if !p.Resources.valid() {
		return fmt.Errorf("invalid resources or missing evidence")
	}
	if err := p.bindings(); err != nil {
		return err
	}
	if err := p.endpoints(); err != nil {
		return err
	}
	a := p.Permissions
	if n := a.ExistingServiceAccount; n != "" {
		if !id(n) || n == "default" || !slices.Contains(a.HostReads, "serviceaccounts") || slices.Contains(a.InstallerResources, "serviceaccounts") || a.RuntimeAPIAccess ||
			slices.ContainsFunc(p.Credentials, func(c Credential) bool { return c.ID == "service-account" }) || slices.ContainsFunc(p.Configuration.Inputs, func(f Input) bool { return f.ID == "service-account" }) {
			return fmt.Errorf("invalid retained service account")
		}
	}
	if !unique(a.HostReads) || !unique(a.InstallerResources) || len(a.InstallerResources) == 0 || !unique(a.ElevatedAccess) {
		return fmt.Errorf("invalid permission inventory")
	}
	if len(p.Health.Workloads) == 0 || len(p.Health.Checks) == 0 || len(p.Qualification.Scenarios) == 0 || !unique(p.Qualification.Scenarios) || !unique(p.Qualification.Exclusions) {
		return fmt.Errorf("missing health or qualification scenarios")
	}
	for _, w := range p.Health.Workloads {
		if !one(w.Kind, "Deployment", "StatefulSet", "DaemonSet", "CronJob", "Job") || w.Count < 1 || (w.Kind == "CronJob") != (w.Schedule != "") {
			return fmt.Errorf("invalid workload")
		}
	}
	return nil
}
func validValue(f Input, v any) bool {
	s, _ := v.(string)
	switch f.Type {
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "integer":
		i, ok := v.(int64)
		return ok && f.Minimum != nil && f.Maximum != nil && i >= int64(*f.Minimum) && i <= int64(*f.Maximum)
	case "enum":
		return slices.Contains(f.Choices, s)
	case "quantity":
		q, err := resource.ParseQuantity(s)
		return err == nil && q.Sign() > 0
	case "text":
		return len(s) > 0 && len(s) <= 256 && !strings.ContainsAny(s, "{}\r\n")
	default:
		return len(validation.IsDNS1123Subdomain(s)) == 0
	}
}
func conditionOK(c *Condition, fields map[string]Input) bool {
	if c == nil {
		return true
	}
	f, ok := fields[c.Field]
	return ok && one(f.Type, "boolean", "enum", "integer") && validValue(f, c.Equals)
}
func (p Profile) bindings() error {
	cfg := p.Configuration
	if strings.Contains(string(canonical(cfg.FixedValues)), "{{") {
		return fmt.Errorf("fixedValues: template expressions forbidden")
	}
	fields := map[string]Input{}
	paths := [][]string{}
	for i, f := range cfg.Inputs {
		if !id(f.ID) || fields[f.ID].ID != "" || f.Label == "" || f.Help == "" || !one(f.Type, "boolean", "integer", "text", "enum", "quantity", "existingFilesystemClaim", "configMapRef", "storageClass") || !conditionOK(f.When, fields) {
			return fmt.Errorf("inputs[%d]: invalid field or condition", i)
		}
		if f.Type == "integer" && (f.Minimum == nil || f.Maximum == nil || *f.Minimum > *f.Maximum) || f.Type == "enum" && (len(f.Choices) == 0 || !unique(f.Choices)) || f.Type == "configMapRef" && (len(f.RequiredKeys) == 0 || !unique(f.RequiredKeys) || f.Scope != "namespace" || !one(f.Reload, "restart", "automatic")) {
			return fmt.Errorf("inputs[%d]: invalid constraints", i)
		}
		if f.Default != nil && (one(f.Type, "existingFilesystemClaim", "storageClass", "configMapRef") || !validValue(f, f.Default)) {
			return fmt.Errorf("inputs[%d]: invalid default", i)
		}
		fields[f.ID] = f
		paths = append(paths, f.ValuesPath)
	}
	for _, g := range cfg.DistinctInputs {
		if len(g) < 2 || !unique(g) {
			return fmt.Errorf("invalid distinctInputs")
		}
		for _, v := range g {
			if fields[v].ID == "" {
				return fmt.Errorf("unknown distinctInput")
			}
		}
	}
	for i, c := range p.Credentials {
		if !id(c.ID) || fields[c.ID].ID != "" || c.Purpose == "" || !allowed(c.Sources, "existingSecret", "generatedSecret") || len(c.RequiredKeys) == 0 || !unique(c.RequiredKeys) || c.Rotation == "" || slices.Contains(c.Sources, "generatedSecret") && c.Recovery == "" {
			return fmt.Errorf("credentials[%d]: invalid reference", i)
		}
		paths = append(paths, c.SecretNamePath)
		fields[c.ID] = Input{ID: c.ID, Type: "existingSecret"}
	}
	for _, e := range p.Networking.Endpoints {
		if e.ServiceTypePath != nil {
			paths = append(paths, e.ServiceTypePath)
		}
	}
	for i, b := range paths {
		if len(b) == 0 || len(b) > 12 {
			return fmt.Errorf("invalid valuesPath")
		}
		var cur any = cfg.FixedValues
		for j, k := range b {
			if !key.MatchString(k) || one(k, "__proto__", "constructor", "prototype") {
				return fmt.Errorf("invalid valuesPath segment")
			}
			if cur == nil {
				continue
			}
			if list, ok := cur.([]any); ok {
				idx, err := strconv.Atoi(k)
				if err != nil || strconv.Itoa(idx) != k || idx < 0 || idx >= len(list) || j == len(b)-1 || list[idx] == nil {
					return fmt.Errorf("valuesPath requires an existing fixed array element")
				}
				cur = list[idx]
				continue
			}
			m, ok := cur.(map[string]any)
			if !ok {
				return fmt.Errorf("valuesPath crosses locked value")
			}
			v, found := m[k]
			if found && (j == len(b)-1 || v == nil) {
				return fmt.Errorf("valuesPath overlaps fixedValues")
			}
			cur = v
		}
		for _, a := range paths[:i] {
			n := min(len(a), len(b))
			if slices.Equal(a[:n], b[:n]) {
				return fmt.Errorf("overlapping valuesPath")
			}
		}
	}
	if err := p.storage(fields); err != nil {
		return err
	}
	return p.dependencies(fields)
}
func (p Profile) storage(fields map[string]Input) error {
	claims := map[string]Mount{}
	mounts := map[string]bool{}
	for _, m := range p.Storage {
		if m.ClaimTemplate != "" {
			if !id(m.ClaimTemplate) || m.Input != m.ClaimTemplate || fields[m.Input].ID != "" || m.MinimumCapacity == "" || m.AccessMode != "ReadWriteOnce" || m.ReadOnly {
				return fmt.Errorf("invalid retained template")
			}
		} else if fields[m.Input].Type != "existingFilesystemClaim" {
			return fmt.Errorf("expected existing claim")
		}
		if mounts[m.Mount] || m.SubPath != "" && !id(m.SubPath) || !local(m.Mount) || m.Mount == "/" || m.Purpose == "" || !one(m.AccessMode, "", "ReadWriteOnce", "ReadOnlyMany", "ReadWriteMany", "ReadWriteOncePod") {
			return fmt.Errorf("invalid storage binding")
		}
		if m.MinimumCapacity != "" {
			q, e := resource.ParseQuantity(m.MinimumCapacity)
			if e != nil || q.Sign() <= 0 {
				return fmt.Errorf("invalid capacity")
			}
		}
		// The same claim can seed an initializer and serve the main
		// container. Only the path can vary between these bindings.
		binding := m
		binding.Mount = ""
		binding.SubPath = ""
		if prev, ok := claims[m.Input]; ok && prev != binding {
			return fmt.Errorf("inconsistent claim settings")
		}
		claims[m.Input] = binding
		mounts[m.Mount] = true
		if !slices.Contains(p.Lifecycle.RetainExistingClaims, m.Input) {
			return fmt.Errorf("must retain existing claims")
		}
	}
	for _, f := range p.Configuration.Inputs {
		if f.Type == "existingFilesystemClaim" && claims[f.ID].Input == "" {
			return fmt.Errorf("unbound claim")
		}
	}
	for _, group := range [][]string{p.Lifecycle.RetainExistingClaims, p.Lifecycle.BackupInputs} {
		if !unique(group) {
			return fmt.Errorf("duplicate lifecycle input")
		}
		for _, v := range group {
			if fields[v].ID == "" && claims[v].ClaimTemplate == "" {
				return fmt.Errorf("unknown lifecycle input")
			}
		}
	}
	return nil
}
func (p Profile) dependencies(fields map[string]Input) error {
	seen := map[string]bool{}
	for i, d := range p.Dependencies {
		if !id(d.ID) || hasKey(seen, d.ID) || !id(d.Capability) || !one(d.Kind, "application", "service", "api", "controller", "storage", "hardware", "network", "account", "configuration") || !one(d.Class, "required", "conditional", "recommended", "optional", "conflicting") || !allowed(d.Providers, "installedApplication", "externalService", "cluster", "device") || (d.Class == "conditional") != (d.When != nil) || !conditionOK(d.When, fields) || d.MinimumVersion != "" && !version.MatchString(d.MinimumVersion) {
			return fmt.Errorf("dependencies[%d]: invalid capability", i)
		}
		for _, r := range d.Requires {
			if !seen[r] {
				return fmt.Errorf("dependencies[%d]: prerequisite must be earlier and required", i)
			}
		}
		seen[d.ID] = d.Class == "required"
	}
	return nil
}

func hasKey(seen map[string]bool, key string) bool { _, ok := seen[key]; return ok }

// ValidWebsite restricts project links to plain HTTPS destinations.
func ValidWebsite(website string) bool {
	home, err := url.Parse(website)
	return err == nil && validURL(website, false) && len(website) <= 512 &&
		!strings.ContainsAny(website, "\\?#") && home.Port() == "" && home.RawPath == "" &&
		!strings.Contains(home.Path, "//") && !strings.Contains(home.Path, ":")
}
