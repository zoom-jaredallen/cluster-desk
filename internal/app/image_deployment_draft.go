package app

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation"
)

const imageSelector = "clusterdesk.local/workload"
const imageOperation = "clusterdesk.local/image-operation"

func imageMetadata(ns, name string) meta.ObjectMeta {
	return meta.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{"app.kubernetes.io/name": name, imageSelector: "deployment-" + name}, Annotations: map[string]string{imageOperation: "review"}}
}

func imageWorkload(d client.ImageDeploymentDraftV1) (*apps.Deployment, error) {
	repo, digest, _ := strings.Cut(d.Image, "@")
	if !kube.Label(d.Namespace) || !kube.Label(d.Name) || len(d.Name) > 52 || !validWorkImage(d.Image) || strings.Contains(path.Base(repo), ":") || !imageDigestPattern.MatchString(digest) {
		return nil, kube.E(400, "Choose a valid namespace, a name of up to 52 characters and an image pinned by SHA-256 digest.")
	}
	if d.Replicas < 1 || !validReplicas(&d.Replicas) || !slices.Contains([]string{"", "arm64", "amd64"}, d.Architecture) {
		return nil, kube.E(400, "Choose 1–1000 replicas and a supported architecture.")
	}
	if len(d.Ports) > 32 || len(d.Environment) > 64 || len(d.Mounts) > 16 || len(d.Command) > 64 || len(d.Args) > 128 {
		return nil, kube.E(400, "Reduce the number of container settings.")
	}
	for _, items := range [][]string{d.Command, d.Args} {
		for _, s := range items {
			if len(s) > 4096 || strings.ContainsRune(s, 0) {
				return nil, kube.E(400, "Check container commands and arguments.")
			}
		}
	}
	if len(d.Command) > 0 && strings.TrimSpace(d.Command[0]) == "" {
		return nil, kube.E(400, "Specify the executable to run.")
	}
	no := false
	c := core.Container{Name: "main", Image: d.Image, Command: d.Command, Args: d.Args, SecurityContext: &core.SecurityContext{AllowPrivilegeEscalation: &no, SeccompProfile: &core.SeccompProfile{Type: core.SeccompProfileTypeRuntimeDefault}}}
	p := core.PodSpec{AutomountServiceAccountToken: &no}
	if len(d.Tolerations) > 8 {
		return nil, kube.E(400, "Use at most eight explicit worker tolerations.")
	}
	for _, t := range d.Tolerations {
		if len(validation.IsQualifiedName(t.Key)) != 0 || len(validation.IsValidLabelValue(t.Value)) != 0 || t.Operator != "Equal" || t.Effect != "NoSchedule" {
			return nil, kube.E(400, "Use a named NoSchedule taint with the Equal operator.")
		}
		p.Tolerations = append(p.Tolerations, core.Toleration{Key: t.Key, Operator: core.TolerationOpEqual, Value: t.Value, Effect: core.TaintEffectNoSchedule})
	}
	if d.Architecture != "" {
		p.NodeSelector = map[string]string{core.LabelArchStable: d.Architecture}
	}
	if d.WorkersOnly != nil && *d.WorkersOnly {
		term := core.NodeSelectorTerm{}
		for _, key := range []string{"node-role.kubernetes.io/control-plane", "node-role.kubernetes.io/master"} {
			term.MatchExpressions = append(term.MatchExpressions, core.NodeSelectorRequirement{Key: key, Operator: core.NodeSelectorOpDoesNotExist})
		}
		p.Affinity = &core.Affinity{NodeAffinity: &core.NodeAffinity{RequiredDuringSchedulingIgnoredDuringExecution: &core.NodeSelector{NodeSelectorTerms: []core.NodeSelectorTerm{term}}}}
	}
	if d.PullSecret != "" {
		if !kube.Name(d.PullSecret) {
			return nil, kube.E(400, "Choose a pull Secret in this namespace.")
		}
		p.ImagePullSecrets = []core.LocalObjectReference{{Name: d.PullSecret}}
	}
	for i, port := range d.Ports {
		if port < 1 || port > 65535 || slices.Contains(d.Ports[:i], port) {
			return nil, kube.E(400, "Choose unique TCP ports between 1 and 65535.")
		}
		c.Ports = append(c.Ports, core.ContainerPort{ContainerPort: int32(port), Protocol: core.ProtocolTCP})
	}
	if d.ServicePort != nil || d.TargetPort != nil {
		if d.ServicePort == nil || d.TargetPort == nil || *d.ServicePort < 1 || *d.ServicePort > 65535 || !slices.Contains(d.Ports, *d.TargetPort) || !validServiceName(d.Name) {
			return nil, kube.E(400, "Use a name starting with a letter, a valid Service port and a declared target port.")
		}
	}
	var err error
	if c.ReadinessProbe, err = imageProbe(d.Readiness, d.Ports); err != nil {
		return nil, err
	}
	if c.LivenessProbe, err = imageProbe(d.Liveness, d.Ports); err != nil {
		return nil, err
	}
	if c.Resources, err = imageResources(d); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, ref := range d.Environment {
		if names[ref.Name] || len(ref.Name) > 128 || len(validation.IsEnvVarName(ref.Name)) > 0 || !kube.Name(ref.Source) || len(validation.IsConfigMapKey(ref.Key)) > 0 {
			return nil, kube.E(400, "Check environment variable names and namespace-local key references.")
		}
		names[ref.Name] = true
		source := core.LocalObjectReference{Name: ref.Source}
		from := &core.EnvVarSource{}
		switch ref.Kind {
		case "ConfigMap":
			from.ConfigMapKeyRef = &core.ConfigMapKeySelector{LocalObjectReference: source, Key: ref.Key}
		case "Secret":
			from.SecretKeyRef = &core.SecretKeySelector{LocalObjectReference: source, Key: ref.Key}
		default:
			return nil, kube.E(400, "Choose a ConfigMap or Secret key.")
		}
		c.Env = append(c.Env, core.EnvVar{Name: ref.Name, ValueFrom: from})
	}
	for i, m := range d.Mounts {
		dest := m.MountPath
		if !kube.Name(m.Claim) || len(dest) > 256 || !path.IsAbs(dest) || path.Clean(dest) != dest || dest == "/" || strings.ContainsAny(dest, "\x00\r\n:") {
			return nil, kube.E(400, "Check claim names and absolute mount paths.")
		}
		for _, other := range d.Mounts[:i] {
			if strings.HasPrefix(dest+"/", other.MountPath+"/") || strings.HasPrefix(other.MountPath+"/", dest+"/") {
				return nil, kube.E(400, "Mount paths must not overlap.")
			}
		}
		name := fmt.Sprintf("claim-%d", i)
		p.Volumes = append(p.Volumes, core.Volume{Name: name, VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: m.Claim, ReadOnly: m.ReadOnly}}})
		c.VolumeMounts = append(c.VolumeMounts, core.VolumeMount{Name: name, MountPath: dest, ReadOnly: m.ReadOnly})
	}
	p.Containers = []core.Container{c}
	replicas := int32(d.Replicas)
	m := imageMetadata(d.Namespace, d.Name)
	return &apps.Deployment{ObjectMeta: m, Spec: apps.DeploymentSpec{Replicas: &replicas, Selector: &meta.LabelSelector{MatchLabels: map[string]string{imageSelector: m.Labels[imageSelector]}}, Template: core.PodTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: m.Labels}, Spec: p}}}, nil
}

func imageProbe(in *client.ImageHTTPProbe, ports []int) (*core.Probe, error) {
	if in == nil {
		return nil, nil
	}
	u, err := url.ParseRequestURI(in.Path)
	if err != nil || u.IsAbs() || !strings.HasPrefix(in.Path, "/") || strings.HasPrefix(in.Path, "//") || len(in.Path) > 256 || strings.ContainsAny(in.Path, "?#") || !slices.Contains(ports, in.Port) || in.InitialDelaySeconds < 0 || in.InitialDelaySeconds > 3600 || in.PeriodSeconds < 1 || in.PeriodSeconds > 3600 {
		return nil, kube.E(400, "Choose a local HTTP probe path, a declared port, a delay of 0–3600 seconds and an interval of 1–3600 seconds.")
	}
	return &core.Probe{ProbeHandler: core.ProbeHandler{HTTPGet: &core.HTTPGetAction{Path: in.Path, Port: intstr.FromInt(in.Port)}}, InitialDelaySeconds: int32(in.InitialDelaySeconds), PeriodSeconds: int32(in.PeriodSeconds)}, nil
}

func imageResources(d client.ImageDeploymentDraftV1) (core.ResourceRequirements, error) {
	out := core.ResourceRequirements{Requests: core.ResourceList{}, Limits: core.ResourceList{}}
	for _, row := range []struct {
		key             core.ResourceName
		req, limit, max string
	}{{core.ResourceCPU, d.CPURequest, d.CPULimit, "128"}, {core.ResourceMemory, d.MemoryRequest, d.MemoryLimit, "1Ti"}} {
		valid := func(v resource.Quantity) bool {
			if v.Sign() <= 0 || v.Cmp(resource.MustParse(row.max)) > 0 {
				return false
			}
			if row.key == core.ResourceCPU {
				return v.Cmp(*resource.NewMilliQuantity(v.MilliValue(), resource.DecimalSI)) == 0
			}
			return v.Cmp(*resource.NewQuantity(v.Value(), resource.BinarySI)) == 0
		}
		if len(row.req) > 32 || len(row.limit) > 32 {
			return out, kube.E(400, "Check the length of resource quantities.")
		}
		req, err := resource.ParseQuantity(row.req)
		if err != nil || !valid(req) {
			return out, kube.E(400, "Specify positive requests of at most 128 CPUs and 1 TiB memory, in whole millicores and bytes.")
		}
		out.Requests[row.key] = req
		if row.limit != "" {
			limit, err := resource.ParseQuantity(row.limit)
			if err != nil || !valid(limit) || req.Cmp(limit) > 0 {
				return out, kube.E(400, "Check CPU and memory limits. Limits must cover requests.")
			}
			out.Limits[row.key] = limit
		}
	}
	return out, nil
}

func (s *Server) imageCheck(ctx context.Context, d client.ImageDeploymentDraftV1) ([]string, error) {
	if d.Selection == nil {
		return []string{"Registry verification skipped for this explicit digest. Check Linux architecture support and pull access."}, nil
	}
	profiles, err := s.imageProfiles(d.Namespace)
	if err != nil {
		return nil, err
	}
	in := d.Selection
	src, err := registryByID(profiles, in.Profile, s.ImageRegistryDir)
	if err != nil {
		return nil, err
	}
	proof, err := src.resolve(ctx, d.Namespace, in.Repository, in.Reference)
	if err != nil {
		return nil, err
	}
	if d.Image != src.host+"/"+in.Repository+"@"+proof.digest || in.ExpectedDigest != "" && in.ExpectedDigest != proof.digest {
		return nil, kube.E(409, "The registry selection changed. Resolve the image and review its digest again.")
	}
	if len(proof.platforms) == 0 || d.Architecture != "" && !slices.Contains(proof.platforms, d.Architecture) {
		return nil, kube.E(409, "This image has no verified Linux platform matching the placement. Choose a compatible image or architecture.")
	}
	if d.Architecture == "" && (!slices.Contains(proof.platforms, "amd64") || !slices.Contains(proof.platforms, "arm64")) {
		return nil, kube.E(409, "Choose an architecture supported by this image before scheduling on mixed nodes.")
	}
	if proof.incomplete {
		return []string{"Some platform descriptors are unavailable. Only verified architectures were considered."}, nil
	}
	return nil, nil
}
