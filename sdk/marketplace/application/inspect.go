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
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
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
	if len(p.Credentials) > 0 || len(p.Dependencies) > 0 || p.Permissions.RuntimeAPIAccess || len(p.Permissions.ElevatedAccess) > 0 {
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
	if len(inv.accounts) != 1 {
		return r, errors.New("require one dedicated account")
	}
	r.Objects = slices.Sorted(maps.Keys(inv.objects))
	r.Effects.Resources = slices.Sorted(maps.Keys(resources))
	for _, kind := range r.Effects.Resources {
		r.Installer = append(r.Installer, Rule{kind, s.Intent.Namespace, []string{"get", "list", "watch", "create", "patch", "update", "delete"}})
	}
	for _, w := range p.Health.Workloads {
		if inv.workloads[w.Kind] != w.Count {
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
		if yaml.UnmarshalStrict(doc, &d) != nil || len(d.Spec.VolumeClaimTemplates) > 0 {
			return "", invalid
		}
		inv.pods = append(inv.pods, d.Spec.Template)
		inv.workloads[head.Kind]++
		return "statefulsets.apps", nil
	}
	return "", invalid
}

func (inv inventory) inspectPod(pod core.PodSpec, p Profile, i Intent, images, mounts map[string]bool) error {
	unsafe := errors.New("unapproved workload access")
	// A Pod-level false takes precedence over an unset service account
	// default. Require a rendered dedicated account for every workload.
	disabled, found := inv.accounts[pod.ServiceAccountName]
	if !found || pod.AutomountServiceAccountToken == nil && !disabled || pod.AutomountServiceAccountToken != nil && *pod.AutomountServiceAccountToken {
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
	for _, v := range pod.Volumes {
		if v.Name == "" || vols[v.Name].Name != "" || v.PersistentVolumeClaim == nil && v.EmptyDir == nil {
			return unsafe
		}
		if v.PersistentVolumeClaim != nil {
			unmounted[v.Name] = true
		}
		source := v.VolumeSource
		source.PersistentVolumeClaim = nil
		source.EmptyDir = nil
		if source != (core.VolumeSource{}) || v.EmptyDir != nil && v.PersistentVolumeClaim != nil {
			return unsafe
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
		if !strings.Contains(c.Image, "@sha256:") || len(c.EnvFrom)+len(c.VolumeDevices) > 0 {
			return unsafe
		}
		for _, e := range c.Env {
			if e.ValueFrom != nil {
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
			if !exists || m.MountPropagation != nil || m.SubPath != "" || m.SubPathExpr != "" {
				return unsafe
			}
			if v.EmptyDir != nil {
				continue
			}
			delete(unmounted, v.Name)
			claim := v.PersistentVolumeClaim
			idx := slices.IndexFunc(p.Storage, func(b Mount) bool {
				return b.Mount == m.MountPath && i.Answers[b.Input] == claim.ClaimName && b.ReadOnly == (m.ReadOnly || claim.ReadOnly)
			})
			if idx < 0 {
				return errors.New("unapproved claim or mount mode")
			}
			mounts[p.Storage[idx].Input] = true
		}
	}
	if len(unmounted) != 0 {
		return errors.New("unmounted volume claim")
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
				if !inv.resolves(s.Selector, port, target, proto) {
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
func (inv inventory) resolves(selector map[string]string, port core.ServicePort, target int, proto string) bool {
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
					matches++
				}
			}
		}
	}
	return matches == 1
}
