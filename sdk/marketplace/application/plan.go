package application

import (
	"fmt"
	kversion "k8s.io/apimachinery/pkg/util/version"
	"slices"
	"strings"
	"time"
)

type Status string

const (
	Eligible   Status = "eligible"
	NeedsInput Status = "needsInput"
	Unverified Status = "unverified"
	Blocked    Status = "blocked"
)

type State string

const (
	Satisfied    State = "satisfied"
	Missing      State = "missing"
	Incompatible State = "incompatible"
	Denied       State = "denied"
	Unknown      State = "unknown"
)

func (p *Plan) issue(check string, state State) {
	status := Blocked
	remedy := "Resolve this requirement or change your selection."
	switch state {
	case Unknown, Denied:
		status = Unverified
		remedy = "Refresh or request authorized verification."
	case "input":
		status = NeedsInput
		remedy = "Complete this selection."
	}
	order := []Status{Eligible, NeedsInput, Unverified, Blocked}
	if slices.Index(order, status) > slices.Index(order, p.Status) {
		p.Status = status
	}
	p.Reasons = append(p.Reasons, Reason{check, state, remedy})
}
func (s Snapshot) fact(k string) Evidence {
	f := s.Facts[k]
	if f.Stale || !one(string(f.State), "satisfied", "missing", "incompatible", "denied", "unknown") {
		return Evidence{State: Unknown}
	}
	return f
}
func (p *Plan) need(s Snapshot, k string) {
	if f := s.fact(k); f.State != Satisfied {
		p.issue(k, f.State)
	}
}

func (t Template) Profile(name string) (Profile, bool) {
	for _, p := range t.Spec.Deployment.Profiles {
		if p.ID == name {
			return p, true
		}
	}
	return Profile{}, false
}

// Evaluate is a simulation. Even a complete result cannot authorize a write.
func Evaluate(t Template, sc Scenario) Plan {
	p := Plan{Simulation: true, Status: Eligible, Selected: map[string]string{}, Reasons: []Reason{}, Warnings: []Reason{}, Alternatives: []Alternative{}, Pending: []string{}}
	i, s, a := sc.Intent, sc.Snapshot, sc.Policy
	prof, ok := t.Profile(i.Profile)
	if t.Validate() != nil || !ok {
		p.issue("profile", Incompatible)
		return p
	}
	if !a.Allow || a.Revision == "" || a.PackageDigest != Digest(t) || i.Namespace != a.Namespace || !id(i.Namespace) || !id(i.Release) || len(i.Release) > 53 || i.Cluster == "" || !slices.Contains(t.Spec.Compatibility.Reconcilers, s.Reconciler) || !slices.Contains(t.Spec.Deployment.Namespace.Choices, "existing") {
		p.issue("policy", Incompatible)
		return p
	}
	if s.NamespaceUID == "" {
		p.issue("namespace", Unknown)
	}
	for _, k := range []string{"scope", "placement", "quota", "compatibility", "images", "authorization"} {
		p.need(s, k)
	}
	if n := prof.Permissions.ExistingServiceAccount; n != "" {
		k := "binding/service-account/" + n
		p.need(s, k)
		if f := s.fact(k); f.State == Satisfied && f.Identity == "" {
			p.issue(k, Unknown)
		}
	}
	p.effects(prof, s.Rendered, a)
	p.Elevated = sorted(s.Rendered.Elevated)
	if s.LastExecution != nil {
		if _, err := time.Parse(time.RFC3339, s.LastExecution.Observed); err != nil || !one(s.LastExecution.Outcome, "failed", "succeeded", "running") {
			p.issue("execution", Incompatible)
		} else {
			p.LastExecution = s.LastExecution
		}
	}
	values := p.bind(prof, i, s)
	p.dependencies(prof, i, s, values)
	p.network(prof, i, s)
	for _, h := range prof.Health.Checks {
		p.Pending = append(p.Pending, strings.TrimPrefix(h.Endpoint+"/"+h.Type, "/"))
	}
	if p.Status == Eligible {
		// Normalize unordered render inventories without mutating caller-owned slices.
		r := s.Rendered
		r.Resources = sorted(r.Resources)
		r.Elevated = sorted(r.Elevated)
		r.Images = sorted(r.Images)
		r.Ports = sortedPorts(r.Ports)
		a.RequiredImages = sorted(a.RequiredImages)
		s.Rendered = r
		a.Elevated = sorted(a.Elevated)
		p.Digest = Digest([]any{"alpha-plan-1", i, s, a, p.Selected, values})
	}
	return p
}
func sorted(x []string) []string { r := slices.Clone(x); slices.Sort(r); return r }
func (p *Plan) effects(prof Profile, r Effects, a Policy) {
	perm := prof.Permissions
	if !slices.Equal(sorted(perm.InstallerResources), sorted(r.Resources)) || r.RuntimeAPI != perm.RuntimeAPIAccess || r.RuntimeAPI && !a.RuntimeAPI {
		p.issue("permissions", Incompatible)
	}
	for _, v := range r.Elevated {
		if !slices.Contains(perm.ElevatedAccess, v) || !slices.Contains(a.Elevated, v) {
			p.issue("elevated", Incompatible)
		}
	}
	if !slices.Equal(r.Workloads, prof.Health.Workloads) || !slices.Equal(r.Mounts, prof.Storage) {
		p.issue("workload", Incompatible)
	}
	if !unique(a.RequiredImages) || !slices.Equal(sorted(r.Images), sorted(a.RequiredImages)) {
		p.issue("image-lock", Incompatible)
	}
	if len(r.Images) == 0 || !sha.MatchString(r.Digest) {
		p.issue("render", Unknown)
	}
}
func (p *Plan) bind(prof Profile, i Intent, s Snapshot) map[string]any {
	values := map[string]any{}
	inputs := slices.Clone(prof.Configuration.Inputs)
	for _, c := range prof.Credentials {
		inputs = append(inputs, Input{ID: c.ID, Type: "existingSecret", Required: true})
	}
	recognized := 0
	for _, f := range inputs {
		v, has := i.Answers[f.ID]
		if has {
			recognized++
		}
		if f.When != nil && values[f.When.Field] != f.When.Equals {
			if has {
				p.issue("hidden/"+f.ID, Incompatible)
			}
			continue
		}
		if !has {
			v = f.Default
		}
		if v == nil {
			if f.Required {
				p.issue("input/"+f.ID, "input")
			}
			continue
		}
		if !validValue(f, v) {
			p.issue("input/"+f.ID, Incompatible)
			continue
		}
		values[f.ID] = v
		if one(f.Type, "existingFilesystemClaim", "configMapRef", "existingSecret", "storageClass") {
			k := "binding/" + f.ID + "/" + v.(string)
			p.need(s, k)
			if f := s.fact(k); f.State == Satisfied && f.Identity == "" {
				p.issue(k, Unknown)
			}
		}
	}
	if recognized != len(i.Answers) {
		p.issue("unknown input", Incompatible)
	}
	for _, g := range prof.Configuration.DistinctInputs {
		seen := map[any]bool{}
		for _, id := range g {
			v := values[id]
			if v == nil {
				continue
			}
			if seen[v] {
				p.issue("distinctInputs", Incompatible)
			}
			seen[v] = true
		}
	}
	return values
}
func (p *Plan) dependencies(prof Profile, i Intent, s Snapshot, values map[string]any) {
	known := 0
	for _, d := range prof.Dependencies {
		k := "dependency/" + d.Capability
		f := s.fact(k)
		requested, exists := i.Features[d.ID]
		if exists && d.Class == "optional" {
			known++
		}
		if d.When != nil {
			if _, ok := values[d.When.Field]; !ok {
				p.issue("input/"+d.When.Field, "input")
				continue
			}
			if values[d.When.Field] != d.When.Equals {
				continue
			}
		}
		if d.Class == "conflicting" {
			if f.State == Missing {
				continue
			}
			if f.State == Satisfied {
				f.State = Incompatible
			}
		}
		if f.State == Satisfied {
			if !slices.Contains(d.Providers, f.Provider) {
				f.State = Incompatible
			}
			if d.MinimumVersion != "" {
				actual, e := kversion.ParseSemantic(f.Version)
				if e != nil {
					f.State = Unknown
				} else if floor, err := kversion.ParseSemantic(d.MinimumVersion); err != nil || actual.LessThan(floor) {
					f.State = Incompatible
				}
			}
		}
		if f.State == Satisfied {
			continue
		}
		if d.Class == "recommended" || d.Class == "optional" && !requested {
			p.Warnings = append(p.Warnings, Reason{k, f.State, "Continue without this capability."})
			continue
		}
		p.issue(k, f.State)
	}
	if known != len(i.Features) {
		p.issue("unknown feature", Incompatible)
	}
}
func (p *Plan) network(prof Profile, i Intent, s Snapshot) {
	counts := 0
	var expected []Exposure
	for _, e := range prof.Networking.Endpoints {
		audience, chosen := i.Audiences[e.ID]
		option, explicit := i.Options[e.ID]
		if chosen {
			counts++
		} else {
			audience = e.DefaultAudience
		}
		if explicit {
			counts++
		}
		if audience == "" {
			p.issue("audience/"+e.ID, "input")
			continue
		}
		choices := []Option{}
		for _, o := range e.Options {
			if o.Audience == audience && (!explicit || option == o.ID) {
				choices = append(choices, o)
			}
		}
		if len(choices) == 0 {
			p.issue("option/"+e.ID, Incompatible)
			continue
		}
		slices.SortFunc(choices, func(a, b Option) int {
			if a.ID == b.ID {
				return 0
			}
			if a.ID == e.Preferred[audience] {
				return -1
			}
			if b.ID == e.Preferred[audience] {
				return 1
			}
			return strings.Compare(a.ID, b.ID)
		})
		var rejected []Reason
		for _, o := range choices {
			test := Plan{Status: Eligible}
			prefix := "network/" + e.ID + "/" + o.ID + "/"
			for _, k := range []string{"scope", "authorization", "binding", "ports-free"} {
				test.need(s, prefix+k)
			}
			for _, port := range e.Ports {
				test.need(s, prefix+fmt.Sprintf("%s/%d", port.Transport, port.ServicePort))
			}
			if e.StableAddress {
				test.need(s, prefix+"stable")
			}
			if o.Route == "ingress" {
				test.need(s, prefix+"ingress")
			}
			for _, tls := range prof.TLS {
				if tls.ID == o.TLS && tls.Termination != "none" {
					test.need(s, prefix+"certificate")
				}
			}
			for _, r := range o.Requirements {
				test.need(s, prefix+r)
			}
			if test.Status == Eligible && p.Selected[e.ID] == "" {
				p.Selected[e.ID] = o.ID
				for _, port := range e.Ports {
					expected = append(expected, Exposure{e.ID, port.Transport, port.ServicePort, o.Audience, o.ServiceType, o.Route, o.TLS})
				}
				continue
			}
			p.Alternatives = append(p.Alternatives, Alternative{e.ID, o.ID, test.Status, test.Reasons})
			rejected = append(rejected, test.Reasons...)
		}
		if p.Selected[e.ID] == "" {
			for _, r := range rejected {
				p.issue(r.Check, r.State)
			}
		}
	}
	if len(p.Selected) == len(prof.Networking.Endpoints) && !slices.Equal(sortedPorts(s.Rendered.Ports), sortedPorts(expected)) {
		p.issue("unexpected exposure", Incompatible)
	}
	if counts != len(i.Audiences)+len(i.Options) {
		p.issue("unknown endpoint", Incompatible)
	}
	if len(prof.Networking.Endpoints) > 1 {
		p.need(s, "combined-exposure")
	}
}

func sortedPorts(ports []Exposure) []Exposure {
	out := slices.Clone(ports)
	slices.SortFunc(out, func(a, b Exposure) int { return strings.Compare(string(canonical(a)), string(canonical(b))) })
	return out
}
