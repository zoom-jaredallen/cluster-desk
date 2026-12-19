package application

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	apps "k8s.io/api/apps/v1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	kyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

type Report struct {
	Effects   Effects  `json:"effects"`
	Objects   []string `json:"objects"`
	Installer []Rule   `json:"installer"`
}
type Rule struct {
	Resource string   `json:"resource"`
	Scope    string   `json:"scope"`
	Verbs    []string `json:"verbs"`
}
type inventory struct {
	templates map[string]TemplateClaim
	schedule  string
	configs   map[string][]string
	accounts  map[string]bool
	services  []core.Service
	pods      []core.PodTemplateSpec
	workloads map[string]int
	objects   map[string]bool
}

// Inspect supports the private, tokenless, namespaced deployment adapter.
// Unsupported kinds, hooks and privileges are rejected before packaging.
func Inspect(raw []byte, t Template, s Scenario) (Report, error) {
	var r Report
	p, ok := t.Profile(s.Intent.Profile)
	if !ok || Evaluate(t, s).Status != Eligible || len(raw) > 4<<20 {
		return r, errors.New("invalid simulation")
	}
	if len(p.Dependencies) > 0 || p.Permissions.RuntimeAPIAccess || len(p.Permissions.ElevatedAccess) > 0 {
		return r, errors.New("requires separate capability adapter")
	}
	inv := inventory{accounts: map[string]bool{}, workloads: map[string]int{}, objects: map[string]bool{}}
	reader := kyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(raw)))
	resources := map[string]bool{}
	for {
		doc, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(inv.objects) >= 128 {
			return r, errors.New("invalid or oversized render")
		}
		if len(bytes.TrimSpace(doc)) == 0 {
			continue
		}
		kind, err := inv.add(doc, s.Intent)
		if err != nil {
			return r, err
		}
		resources[kind] = true
	}
	if name := p.Permissions.ExistingServiceAccount; name != "" {
		// Evaluate already required a live, identity-bound account fact.
		// A release may never also create or take ownership of that account.
		if len(inv.accounts) != 0 || name == "default" {
			return r, errors.New("conflicting account ownership")
		}
		inv.accounts[name] = true
	}
	if !inv.tokenlessAccounts() {
		return r, errors.New("require a dedicated tokenless account for every workload")
	}
	r.Objects = slices.Sorted(maps.Keys(inv.objects))
	r.Effects.Resources = slices.Sorted(maps.Keys(resources))
	for _, kind := range r.Effects.Resources {
		r.Installer = append(r.Installer, Rule{kind, s.Intent.Namespace, []string{"get", "list", "watch", "create", "patch", "update", "delete"}})
	}
	for _, w := range p.Health.Workloads {
		if inv.workloads[w.Kind] != w.Count || w.Kind == "CronJob" && w.Schedule != inv.schedule {
			return r, errors.New("workload count mismatch")
		}
		delete(inv.workloads, w.Kind)
		r.Effects.Workloads = append(r.Effects.Workloads, w)
	}
	if len(inv.workloads) != 0 {
		return r, errors.New("undeclared workload")
	}
	images := map[string]bool{}
	mounts := map[string]bool{}
	for _, pod := range inv.pods {
		if err := inv.inspectPod(pod.Spec, p, s.Intent, images, mounts); err != nil {
			return r, err
		}
	}
	if len(mounts) != len(p.Storage) {
		return r, errors.New("missing claim mount")
	}
	r.Effects.Mounts = p.Storage
	r.Effects.Images = slices.Sorted(maps.Keys(images))
	r.Effects.Elevated = []string{}
	r.Effects.Ports = []Exposure{}
	for _, svc := range inv.services {
		ports, err := inv.inspectService(svc, p)
		if err != nil {
			return r, err
		}
		r.Effects.Ports = append(r.Effects.Ports, ports...)
	}
	r.Effects.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	s.Snapshot.Rendered = r.Effects
	if plan := Evaluate(t, s); plan.Status != Eligible {
		return r, fmt.Errorf("render differs from approved effects: %s", plan.Reasons[0].Check)
	}
	return r, nil
}

func (inv *inventory) add(doc []byte, i Intent) (string, error) {
	var head struct {
		meta.TypeMeta `json:",inline"`
		Metadata      meta.ObjectMeta `json:"metadata"`
	}
	invalid := errors.New("unsupported object, identity, namespace or hook")
	if yaml.Unmarshal(doc, &head) != nil {
		return "", invalid
	}
	m := head.Metadata
	identity := head.Kind + "/" + m.Name
	if m.Name == "" || m.Namespace != "" && m.Namespace != i.Namespace || inv.objects[identity] || len(m.OwnerReferences) > 0 || len(m.Finalizers) > 0 || len(m.Annotations) > 0 {
		return "", invalid
	}
	inv.objects[identity] = true
	switch head.APIVersion + "/" + head.Kind {
	case "batch/v1/CronJob":
		var cron batch.CronJob
		if yaml.UnmarshalStrict(doc, &cron) != nil {
			return "", invalid
		}
		spec := cron.Spec
		job := spec.JobTemplate.Spec
		if spec.Suspend == nil || !*spec.Suspend || spec.ConcurrencyPolicy != batch.ForbidConcurrent || spec.Schedule == "" || spec.TimeZone != nil || job.ActiveDeadlineSeconds == nil || *job.ActiveDeadlineSeconds < 1 || *job.ActiveDeadlineSeconds > 300 || job.Template.Spec.RestartPolicy != core.RestartPolicyNever || job.Parallelism != nil || job.Completions != nil || job.ManagedBy != nil || job.Selector != nil || inv.schedule != "" {
			return "", invalid
		}
		inv.schedule = spec.Schedule
		inv.pods = append(inv.pods, job.Template)
		inv.workloads[head.Kind]++
		return "cronjobs.batch", nil
	case "v1/ConfigMap":
		var cm core.ConfigMap
		if yaml.UnmarshalStrict(doc, &cm) != nil || len(cm.Data) == 0 || len(cm.BinaryData) > 0 || len(doc) > 256<<10 {
			return "", invalid
		}
		if inv.configs == nil {
			inv.configs = map[string][]string{}
		}
		inv.configs[m.Name] = slices.Sorted(maps.Keys(cm.Data))
		return "configmaps", nil
	case "v1/ServiceAccount":
		var sa core.ServiceAccount
		if yaml.UnmarshalStrict(doc, &sa) != nil || m.Name == "default" || sa.AutomountServiceAccountToken != nil && *sa.AutomountServiceAccountToken || len(sa.Secrets)+len(sa.ImagePullSecrets) > 0 {
			return "", errors.New("unverified service account")
		}
		inv.accounts[m.Name] = sa.AutomountServiceAccountToken != nil
		return "serviceaccounts", nil
	case "v1/Service":
		var svc core.Service
		if yaml.UnmarshalStrict(doc, &svc) != nil {
			return "", invalid
		}
		inv.services = append(inv.services, svc)
		return "services", nil
	case "apps/v1/Deployment":
		var d apps.Deployment
		if yaml.UnmarshalStrict(doc, &d) != nil {
			return "", invalid
		}
		inv.pods = append(inv.pods, d.Spec.Template)
		inv.workloads[head.Kind]++
		return "deployments.apps", nil
	case "apps/v1/StatefulSet":
		var d apps.StatefulSet
		if yaml.UnmarshalStrict(doc, &d) != nil {
			return "", invalid
		}
		pod, claims, ok := StatefulClaims(&d)
		if !ok || len(claims) > 0 && inv.templates != nil {
			return "", invalid
		}
		if len(claims) > 0 {
			inv.templates = claims
		}
		d.Spec.Template.Spec = pod
		inv.pods = append(inv.pods, d.Spec.Template)
		inv.workloads[head.Kind]++
		return "statefulsets.apps", nil
	}
	return "", invalid
}

// Every rendered account must be used and every user must opt out of API tokens.
// A Pod override takes precedence over the account default.
func (inv inventory) tokenlessAccount(pod core.PodSpec) bool {
	disabled, found := inv.accounts[pod.ServiceAccountName]
	if !found || pod.ServiceAccountName == "" || pod.ServiceAccountName == "default" {
		return false
	}
	if pod.AutomountServiceAccountToken != nil {
		return !*pod.AutomountServiceAccountToken
	}
	return disabled
}

func (inv inventory) tokenlessAccounts() bool {
	seen := map[string]bool{}
	for _, t := range inv.pods {
		if !inv.tokenlessAccount(t.Spec) {
			return false
		}
		seen[t.Spec.ServiceAccountName] = true
	}
	return len(seen) > 0 && len(seen) == len(inv.accounts)
}

func (inv inventory) inspectPod(pod core.PodSpec, p Profile, i Intent, images, mounts map[string]bool) error {
	unsafe := errors.New("unapproved workload access")
	if !inv.tokenlessAccount(pod) {
		return unsafe
	}
	if len(pod.ResourceClaims) > 0 || pod.Resources != nil || pod.HostNetwork || pod.HostPID || pod.HostIPC || pod.NodeName != "" || pod.RuntimeClassName != nil || len(pod.ImagePullSecrets)+len(pod.EphemeralContainers) > 0 || len(pod.Containers) == 0 {
		return unsafe
	}
	if sc := pod.SecurityContext; sc != nil && len(sc.Sysctls) > 0 {
		return unsafe
	}
	vols := map[string]core.Volume{}
	unmounted := map[string]bool{}
	bindings, err := inv.attachments(p, i)
	if err != nil {
		return err
	}
	for _, v := range pod.Volumes {
		if v.Name == "" || vols[v.Name].Name != "" {
			return unsafe
		}
		src := v.VolumeSource
		count := 0
		for _, present := range []bool{src.EmptyDir != nil, src.PersistentVolumeClaim != nil, src.Secret != nil, src.ConfigMap != nil} {
			if present {
				count++
			}
		}
		src.EmptyDir = nil
		src.PersistentVolumeClaim = nil
		src.Secret = nil
		src.ConfigMap = nil
		if count != 1 || src != (core.VolumeSource{}) {
			return unsafe
		}
		if v.EmptyDir == nil {
			unmounted[v.Name] = true
		}
		vols[v.Name] = v
	}
	for _, c := range slices.Concat(pod.InitContainers, pod.Containers) {
		if len(c.Resources.Claims) > 0 {
			return unsafe
		}
		for _, list := range []core.ResourceList{c.Resources.Limits, c.Resources.Requests} {
			for key := range list {
				if key != core.ResourceCPU && key != core.ResourceMemory && key != core.ResourceEphemeralStorage {
					return unsafe
				}
			}
		}
		images[c.Image] = true
		if !strings.Contains(c.Image, "@sha256:") || len(c.VolumeDevices) > 0 || !bindings.imports(c) {
			return unsafe
		}
		for _, e := range c.Env {
			if !bindings.environment(e) {
				return unsafe
			}
		}
		if sc := c.SecurityContext; sc != nil && (sc.Privileged != nil && *sc.Privileged || sc.AllowPrivilegeEscalation != nil && *sc.AllowPrivilegeEscalation || sc.Capabilities != nil && len(sc.Capabilities.Add) > 0 || sc.ProcMount != nil) {
			return unsafe
		}
		for _, port := range c.Ports {
			if port.HostPort != 0 || port.HostIP != "" {
				return unsafe
			}
		}
		for _, m := range c.VolumeMounts {
			v, exists := vols[m.Name]
			if !exists || m.MountPropagation != nil || m.SubPath != "" && v.ConfigMap == nil && v.PersistentVolumeClaim == nil || m.SubPathExpr != "" {
				return unsafe
			}
			if v.EmptyDir != nil {
				continue
			}
			delete(unmounted, v.Name)
			if v.ConfigMap != nil || v.Secret != nil {
				if !bindings.mount(v, m) {
					return unsafe
				}
				continue
			}
			claim := v.PersistentVolumeClaim
			idx := slices.IndexFunc(p.Storage, func(b Mount) bool {
				if b.SubPath != m.SubPath || b.Mount != m.MountPath || b.ReadOnly != (m.ReadOnly || claim.ReadOnly) {
					return false
				}
				template, managed := inv.templates[claim.ClaimName]
				if !managed {
					return b.ClaimTemplate == "" && i.Answers[b.Input] == claim.ClaimName
				}
				return v.Name == template.Template && b.ClaimTemplate == v.Name && b.MinimumCapacity == template.Size
			})
			if idx < 0 {
				return errors.New("unapproved claim or mount mode")
			}
			mounts[p.Storage[idx].Mount] = true
		}
	}
	if len(unmounted) != 0 || !bindings.complete() {
		return errors.New("unmounted volume or unused reference")
	}
	return nil
}
func (inv inventory) inspectService(svc core.Service, p Profile) ([]Exposure, error) {
	s := svc.Spec
	invalid := errors.New("unapproved service exposure or ambiguous port binding")
	if s.Type != core.ServiceTypeClusterIP || len(s.ExternalIPs) > 0 || s.ExternalName != "" || s.LoadBalancerIP != "" || len(s.Selector) == 0 || len(s.Ports) == 0 {
		return nil, invalid
	}
	var out []Exposure
	for _, port := range s.Ports {
		proto := string(port.Protocol)
		if proto == "" {
			proto = "TCP"
		}
		if port.NodePort != 0 {
			return nil, invalid
		}
		matched := 0
		for _, e := range p.Networking.Endpoints {
			if e.Service != "" && e.Service != svc.Name {
				continue
			}
			for _, b := range e.Ports {
				if b.ServicePortName != port.Name || b.Transport != proto || b.ServicePort != int(port.Port) {
					continue
				}
				target := b.TargetPort
				if target == 0 {
					target = b.ServicePort
				}
				var paths []string
				for _, check := range p.Health.Checks {
					if check.RequireReadinessProbe && check.Endpoint == e.ID {
						paths = append(paths, check.Path)
					}
				}
				if !inv.resolves(s.Selector, port, target, proto, paths...) {
					return nil, invalid
				}
				for _, o := range e.Options {
					if o.Audience == "cluster" && o.ServiceType == "ClusterIP" && o.Route == "none" {
						if !slices.ContainsFunc(p.TLS, func(t TLS) bool { return t.ID == o.TLS && t.Termination == "none" }) {
							return nil, errors.New("native TLS requires a verified binding adapter")
						}
						matched++
						out = append(out, Exposure{e.ID, proto, int(port.Port), o.Audience, o.ServiceType, o.Route, o.TLS})
					}
				}
			}
		}
		if matched != 1 {
			return nil, invalid
		}
	}
	return out, nil
}
func (inv inventory) resolves(selector map[string]string, port core.ServicePort, target int, proto string, paths ...string) bool {
	matches := 0
	for _, pod := range inv.pods {
		selected := true
		for k, v := range selector {
			if val, ok := pod.Labels[k]; !ok || val != v {
				selected = false
			}
		}
		if !selected {
			continue
		}
		for _, c := range pod.Spec.Containers {
			for _, cp := range c.Ports {
				if cp.Protocol == "" {
					cp.Protocol = core.ProtocolTCP
				}
				if int(cp.ContainerPort) != target || string(cp.Protocol) != proto {
					continue
				}
				if port.TargetPort.StrVal != "" && cp.Name == port.TargetPort.StrVal || port.TargetPort.StrVal == "" && (port.TargetPort.IntVal == cp.ContainerPort || port.TargetPort.IntVal == 0 && cp.ContainerPort == port.Port) {
					for _, path := range paths {
						if !matchesHTTPReadiness(c.ReadinessProbe, cp, path) {
							return false
						}
					}
					matches++
				}
			}
		}
	}
	return matches == 1
}

// Require an upstream kubelet probe on the actual serving container. Do not
// accept a header, alternate host or sidecar that changes the destination.
func matchesHTTPReadiness(p *core.Probe, port core.ContainerPort, path string) bool {
	if p == nil || p.HTTPGet == nil || p.Exec != nil || p.TCPSocket != nil || p.GRPC != nil {
		return false
	}
	h := p.HTTPGet
	if h.Host != "" || len(h.HTTPHeaders) > 0 || h.Path != path || h.Scheme != "" && h.Scheme != core.URISchemeHTTP {
		return false
	}
	return h.Port.Type == intstr.Int && h.Port.IntVal == port.ContainerPort && port.ContainerPort > 0 || h.Port.Type == intstr.String && port.Name != "" && h.Port.StrVal == port.Name
}
