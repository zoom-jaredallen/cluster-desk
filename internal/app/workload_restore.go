package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/utils/ptr"
)

var maxProtectionVolume = resource.MustParse("64Gi")

// Persist only fields that can safely be recreated for the qualified private
// profile. In particular, commands, environment literals, probe headers,
// identity, placement, external exposure and Pod annotations are omitted.
func protectionPod(in core.PodSpec) (*core.PodSpec, string) {
	if in.HostIPC || in.HostPID || in.HostNetwork || len(in.Containers) != 1 || len(in.InitContainers) > 0 || len(in.EphemeralContainers) > 0 || in.RuntimeClassName != nil || len(in.ResourceClaims) > 0 {
		return nil, "Private startup supports one ordinary container, without host access or init containers."
	}
	c := in.Containers[0]
	if len(c.Command)+len(c.Args)+len(c.VolumeDevices) > 0 || c.Lifecycle != nil || !protectionImage.MatchString(c.Image) {
		return nil, "Private startup requires a digest-pinned image with its default entry point and filesystem mounts."
	}
	if c.SecurityContext != nil && (ptr.Deref(c.SecurityContext.Privileged, false) || c.SecurityContext.WindowsOptions != nil || c.SecurityContext.ProcMount != nil || c.SecurityContext.SELinuxOptions != nil) {
		return nil, "The source container requests privileges outside the private startup profile."
	}
	if in.SecurityContext != nil && (in.SecurityContext.WindowsOptions != nil || in.SecurityContext.SELinuxOptions != nil || len(in.SecurityContext.Sysctls) > 0) {
		return nil, "The source Pod security settings are outside the private startup profile."
	}
	for _, v := range c.Env {
		if v.Value != "" || v.ValueFrom == nil || v.ValueFrom.SecretKeyRef == nil && v.ValueFrom.ConfigMapKeyRef == nil {
			return nil, "Private startup requires environment values to come from named ConfigMap or Secret references."
		}
	}
	for _, p := range c.Ports {
		if p.HostPort != 0 || p.HostIP != "" {
			return nil, "Host ports are outside the private startup profile."
		}
	}
	for _, m := range c.VolumeMounts {
		if m.SubPath != "" || m.SubPathExpr != "" || m.MountPropagation != nil {
			return nil, "Private startup does not support subpaths or shared mount propagation."
		}
	}
	for _, v := range in.Volumes {
		if v.PersistentVolumeClaim == nil && v.ConfigMap == nil && v.Secret == nil && v.EmptyDir == nil {
			return nil, "A volume source cannot be safely recreated for private startup."
		}
	}
	if c.ReadinessProbe == nil || c.ReadinessProbe.HTTPGet == nil {
		return nil, "Private startup requires a supported HTTP readiness endpoint."
	}
	probe := c.ReadinessProbe.HTTPGet
	if probe.Host != "" || len(probe.HTTPHeaders) > 0 || probe.Scheme != "" && probe.Scheme != core.URISchemeHTTP || !slices.Contains([]string{"/", "/health", "/healthz", "/ready", "/readyz"}, probe.Path) {
		return nil, "The readiness endpoint must be an approved local HTTP path without custom headers."
	}
	cOut := core.Container{Name: c.Name, Image: c.Image, ImagePullPolicy: core.PullIfNotPresent, Ports: c.Ports, VolumeMounts: c.VolumeMounts,
		Resources: c.Resources, Env: c.Env, EnvFrom: c.EnvFrom, ReadinessProbe: &core.Probe{ProbeHandler: core.ProbeHandler{HTTPGet: &core.HTTPGetAction{Path: probe.Path, Port: probe.Port, Scheme: core.URISchemeHTTP}}, TimeoutSeconds: 2, PeriodSeconds: 5},
		SecurityContext: protectionSecurity(false), TerminationMessagePath: "/dev/termination-log", TerminationMessagePolicy: core.TerminationMessageReadFile,
	}
	if sc := c.SecurityContext; sc != nil {
		cOut.SecurityContext.RunAsUser, cOut.SecurityContext.RunAsGroup, cOut.SecurityContext.RunAsNonRoot = sc.RunAsUser, sc.RunAsGroup, sc.RunAsNonRoot
		cOut.SecurityContext.ReadOnlyRootFilesystem = sc.ReadOnlyRootFilesystem
	}
	p := &core.PodSpec{Volumes: in.Volumes, Containers: []core.Container{cOut}, ImagePullSecrets: in.ImagePullSecrets,
		AutomountServiceAccountToken: ptr.To(false), EnableServiceLinks: ptr.To(false), SecurityContext: &core.PodSecurityContext{SeccompProfile: &core.SeccompProfile{Type: core.SeccompProfileTypeRuntimeDefault}}}
	if sc := in.SecurityContext; sc != nil {
		p.SecurityContext.RunAsUser, p.SecurityContext.RunAsGroup, p.SecurityContext.RunAsNonRoot = sc.RunAsUser, sc.RunAsGroup, sc.RunAsNonRoot
		p.SecurityContext.FSGroup, p.SecurityContext.FSGroupChangePolicy = sc.FSGroup, sc.FSGroupChangePolicy
	}
	return p.DeepCopy(), ""
}

func protectionSecurity(worker bool) *core.SecurityContext {
	sc := &core.SecurityContext{Privileged: ptr.To(false), AllowPrivilegeEscalation: ptr.To(false),
		Capabilities: &core.Capabilities{Drop: []core.Capability{"ALL"}}, SeccompProfile: &core.SeccompProfile{Type: core.SeccompProfileTypeRuntimeDefault}}
	if worker {
		sc.RunAsUser = ptr.To(int64(0))
		sc.ReadOnlyRootFilesystem = ptr.To(true)
		sc.Capabilities.Add = []core.Capability{"DAC_OVERRIDE", "CHOWN", "FOWNER"}
	}
	return sc
}

func (rec protectionRecord) destinationObjects() (*core.PersistentVolumeClaim, *apps.Deployment, *netv1.NetworkPolicy) {
	ns, name := rec.Request.DestinationNamespace, rec.Request.DestinationName
	manifest := rec.Manifest
	var claim *core.PersistentVolumeClaim
	if c := manifest.Claim; c != nil {
		claim = &core.PersistentVolumeClaim{ObjectMeta: rec.objectMeta(ns, rec.claimName()), Spec: core.PersistentVolumeClaimSpec{
			StorageClassName: ptr.To(rec.Request.StorageClass), VolumeMode: ptr.To(core.PersistentVolumeFilesystem), AccessModes: []core.PersistentVolumeAccessMode{c.Mode},
			Resources: core.VolumeResourceRequirements{Requests: core.ResourceList{core.ResourceStorage: resource.MustParse(c.Size)}},
		}}
	}
	if manifest.Pod == nil {
		return claim, nil, nil
	}
	pod := manifest.Pod.DeepCopy()
	match := map[string]string{protectionRehearsal: rec.Request.RequestID}
	for i := range pod.Volumes {
		if v := pod.Volumes[i].PersistentVolumeClaim; v != nil {
			v.ClaimName = rec.claimName()
		}
		if v := pod.Volumes[i].ConfigMap; v != nil {
			v.Name = rec.configName(v.Name)
		}
	}
	for i := range pod.Containers {
		for j := range pod.Containers[i].Env {
			if ref := pod.Containers[i].Env[j].ValueFrom.ConfigMapKeyRef; ref != nil {
				ref.Name = rec.configName(ref.Name)
			}
		}
		for j := range pod.Containers[i].EnvFrom {
			if ref := pod.Containers[i].EnvFrom[j].ConfigMapRef; ref != nil {
				ref.Name = rec.configName(ref.Name)
			}
		}
	}
	d := &apps.Deployment{ObjectMeta: rec.objectMeta(ns, name), Spec: apps.DeploymentSpec{Replicas: ptr.To(int32(1)),
		Selector: &meta.LabelSelector{MatchLabels: match}, ProgressDeadlineSeconds: ptr.To(int32(300)),
		Strategy: apps.DeploymentStrategy{Type: apps.RecreateDeploymentStrategyType},
		Template: core.PodTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: match}, Spec: *pod},
	}}
	policy := &netv1.NetworkPolicy{ObjectMeta: rec.objectMeta(ns, name), Spec: netv1.NetworkPolicySpec{
		PodSelector: *d.Spec.Selector.DeepCopy(), PolicyTypes: []netv1.PolicyType{netv1.PolicyTypeIngress, netv1.PolicyTypeEgress},
	}}
	return claim, d, policy
}

func (rec protectionRecord) claimName() string { return rec.Request.DestinationName + "-data" }
func (rec protectionRecord) configName(name string) string {
	return rec.Request.DestinationName + "-cfg-" + setupDigest(name)[:10]
}

// A namespace operator explicitly designates a rehearsal namespace and is
// responsible for enforcing NetworkPolicy there. Reject an existing policy or
// Service that could allow connectivity for the exact new Pod selector.
func (rec protectionRecord) checkIsolation(ctx context.Context, k *kube.Clients, ns string, podLabels map[string]string) error {
	c, err := k.CoreV1()
	if err != nil {
		return err
	}
	if err := rec.verifyRehearsalScope(ctx, c, ns, "Choose a separate namespace approved for network-isolated rehearsals."); err != nil {
		return err
	}
	net, err := k.NetworkingV1()
	if err != nil {
		return err
	}
	pol, err := net.NetworkPolicies(ns).List(ctx, meta.ListOptions{Limit: 100})
	if err != nil {
		return protectionAPIError(err, "Rehearsal policies")
	}
	svcs, err := c.Services(ns).List(ctx, meta.ListOptions{Limit: 100})
	if err != nil {
		return protectionAPIError(err, "Rehearsal Services")
	}
	if pol.Continue != "" || svcs.Continue != "" {
		return kube.E(409, "Cannot confirm isolation in a namespace with more than 100 policies or Services.")
	}
	set := labels.Set(podLabels)
	for _, v := range pol.Items {
		selector, err := meta.LabelSelectorAsSelector(&v.Spec.PodSelector)
		if err != nil || selector.Matches(set) && (len(v.Spec.Ingress) > 0 || len(v.Spec.Egress) > 0) {
			return kube.E(409, "A NetworkPolicy could allow traffic to or from the private rehearsal.")
		}
	}
	for _, v := range svcs.Items {
		if len(v.Spec.Selector) > 0 && labels.SelectorFromSet(v.Spec.Selector).Matches(set) {
			return kube.E(409, "An existing Service selects the rehearsal Pod.")
		}
	}
	for _, name := range rec.Manifest.Secrets {
		if !strings.HasPrefix(name, "desk-repo-") && readConfigReference(ctx, k, ns, "Secret", name).State == "present" {
			continue
		}
		return kube.E(409, "Required application Secret references must be provisioned independently in the rehearsal namespace.")
	}
	return nil
}

func protectionCreate[T meta.Object](want T, rec protectionRecord, dry bool, get func() (T, error), create func(T, meta.CreateOptions) (T, error)) (T, error) {
	existing, err := get()
	if err == nil {
		if dry || !rec.owns(existing, want.GetNamespace(), want.GetName()) {
			return existing, kube.E(409, "The reviewed resource name is already occupied.")
		}
		return existing, nil
	}
	if !protectionMissing(err) {
		return existing, protectionAPIError(err, "Target resource")
	}
	options := meta.CreateOptions{FieldManager: protectionManager}
	if dry {
		options.DryRun = []string{meta.DryRunAll}
	}
	got, err := create(want, options)
	if err != nil {
		return got, protectionAPIError(err, "Target resource")
	}
	if !dry && !rec.owns(got, want.GetNamespace(), want.GetName()) {
		return got, kube.E(409, "Target admission changed its reviewed ownership.")
	}
	return got, nil
}

func (rec *protectionRecord) createClaim(ctx context.Context, k *kube.Clients, dry bool) error {
	claim, _, _ := rec.destinationObjects()
	if claim == nil {
		return nil
	}
	c, err := k.CoreV1()
	if err != nil {
		return err
	}
	api := c.PersistentVolumeClaims(claim.Namespace)
	got, err := protectionCreate(claim, *rec, dry, func() (*core.PersistentVolumeClaim, error) { return api.Get(ctx, claim.Name, meta.GetOptions{}) }, func(v *core.PersistentVolumeClaim, o meta.CreateOptions) (*core.PersistentVolumeClaim, error) {
		return api.Create(ctx, v, o)
	})
	if err != nil {
		return err
	}
	if got.Spec.StorageClassName == nil || *got.Spec.StorageClassName != rec.Request.StorageClass || got.Spec.DataSource != nil || got.Spec.DataSourceRef != nil || !slices.Equal(got.Spec.AccessModes, claim.Spec.AccessModes) || got.Spec.VolumeMode == nil || *got.Spec.VolumeMode != core.PersistentVolumeFilesystem || got.Spec.Selector != nil {
		return kube.E(409, "Claim admission changed the reviewed storage or data source.")
	}
	if !dry {
		if rec.ClaimUID != "" && rec.ClaimUID != string(got.UID) {
			return kube.E(409, "The new claim was replaced.")
		}
		rec.ClaimUID = string(got.UID)
	}
	return nil
}

func (rec *protectionRecord) startPrivate(ctx context.Context, k *kube.Clients, dry bool) error {
	_, d, policy := rec.destinationObjects()
	if d == nil {
		return kube.E(409, "The archived manifest cannot start the supported private application profile.")
	}
	if err := rec.checkIsolation(ctx, k, d.Namespace, d.Spec.Template.Labels); err != nil {
		return err
	}
	appsClient, err := k.AppsV1()
	if err != nil {
		return err
	}
	netClient, err := k.NetworkingV1()
	if err != nil {
		return err
	}
	c, err := k.CoreV1()
	if err != nil {
		return err
	}
	ns := d.Namespace
	policies := netClient.NetworkPolicies(ns)
	gotPolicy, err := protectionCreate(policy, *rec, dry, func() (*netv1.NetworkPolicy, error) { return policies.Get(ctx, policy.Name, meta.GetOptions{}) }, func(v *netv1.NetworkPolicy, o meta.CreateOptions) (*netv1.NetworkPolicy, error) {
		return policies.Create(ctx, v, o)
	})
	if err != nil {
		return err
	}
	if setupDigest(gotPolicy.Spec) != setupDigest(policy.Spec) {
		return kube.E(409, "NetworkPolicy admission changed the reviewed isolation.")
	}
	for name, data := range rec.Manifest.Configs {
		cm := &core.ConfigMap{ObjectMeta: rec.objectMeta(ns, rec.configName(name)), Data: data, Immutable: ptr.To(true)}
		api := c.ConfigMaps(ns)
		got, err := protectionCreate(cm, *rec, dry, func() (*core.ConfigMap, error) { return api.Get(ctx, cm.Name, meta.GetOptions{}) }, func(v *core.ConfigMap, o meta.CreateOptions) (*core.ConfigMap, error) { return api.Create(ctx, v, o) })
		if err != nil {
			return err
		}
		if !ptr.Deref(got.Immutable, false) || setupDigest(got.Data) != setupDigest(cm.Data) || len(got.BinaryData) > 0 {
			return kube.E(409, "ConfigMap admission changed the archived configuration.")
		}
	}
	api := appsClient.Deployments(ns)
	if !dry {
		if _, err := rec.admitPrivate(ctx, api, d); err != nil {
			return err
		}
	}
	got, err := protectionCreate(d, *rec, dry, func() (*apps.Deployment, error) { return api.Get(ctx, d.Name, meta.GetOptions{}) }, func(v *apps.Deployment, o meta.CreateOptions) (*apps.Deployment, error) { return api.Create(ctx, v, o) })
	if err != nil {
		return err
	}
	if !protectionPrivateMatches(d, got) {
		return kube.E(409, "Admission changed the private application safety profile.")
	}
	if !dry {
		rec.TargetUID = string(got.UID)
		rec.TargetDigest = setupDigest(got.Spec)
	}
	return nil
}

type privateDeploymentClient interface {
	Create(context.Context, *apps.Deployment, meta.CreateOptions) (*apps.Deployment, error)
}

func (rec protectionRecord) admitPrivate(ctx context.Context, api privateDeploymentClient, d *apps.Deployment) (*apps.Deployment, error) {
	want := d.DeepCopy()
	want.Name = ""
	want.GenerateName = "desk-rehearsal-review-"
	got, err := api.Create(ctx, want, meta.CreateOptions{DryRun: []string{meta.DryRunAll}, FieldManager: protectionManager})
	if err != nil {
		return got, protectionAPIError(err, "Private Deployment")
	}
	if !protectionPrivateMatches(d, got) {
		return got, kube.E(409, "Admission changed the private application safety profile.")
	}
	return got, nil
}

func protectionPrivateMatches(want, got *apps.Deployment) bool {
	return got.Namespace == want.Namespace && ptr.Deref(got.Spec.Replicas, 0) == 1 &&
		setupDigest(want.Spec.Selector) == setupDigest(got.Spec.Selector) && maps.Equal(want.Spec.Template.Labels, got.Spec.Template.Labels) &&
		got.Spec.Template.Spec.NodeName == "" && protectionPrivatePodMatches(want.Spec.Template.Spec, got.Spec.Template.Spec)
}

func protectionPrivatePodMatches(a, b core.PodSpec) bool {
	account := a.ServiceAccountName
	if account == "" {
		account = "default"
	}
	if b.HostNetwork || b.HostIPC || b.HostPID || ptr.Deref(b.AutomountServiceAccountToken, true) || ptr.Deref(b.EnableServiceLinks, true) ||
		len(b.InitContainers)+len(b.EphemeralContainers) > 0 || b.RuntimeClassName != nil || ptr.Deref(b.ShareProcessNamespace, false) ||
		len(a.Containers) != 1 || len(b.Containers) != 1 || len(b.Volumes) != len(a.Volumes) || len(b.HostAliases) > 0 || b.DNSConfig != nil || b.DNSPolicy != "" && b.DNSPolicy != core.DNSClusterFirst || b.Subdomain != "" ||
		b.ServiceAccountName != "" && b.ServiceAccountName != account || b.DeprecatedServiceAccount != "" && b.DeprecatedServiceAccount != account ||
		setupDigest(a.SecurityContext) != setupDigest(b.SecurityContext) || setupDigest(a.ImagePullSecrets) != setupDigest(b.ImagePullSecrets) {
		return false
	}
	for i, v := range b.Volumes {
		if !protectionVolumeMatches(a.Volumes[i], v) {
			return false
		}
	}
	x, y := a.Containers[0], b.Containers[0]
	if y.Name != x.Name || y.Image != x.Image || len(y.Command)+len(y.Args)+len(y.VolumeDevices) > 0 || len(y.Ports) != len(x.Ports) ||
		!protectionProbeMatches(x.ReadinessProbe, y.ReadinessProbe) || y.StartupProbe != nil || y.LivenessProbe != nil || y.Lifecycle != nil ||
		setupDigest(x.SecurityContext) != setupDigest(y.SecurityContext) || setupDigest(x.Env) != setupDigest(y.Env) ||
		setupDigest(x.EnvFrom) != setupDigest(y.EnvFrom) || setupDigest(x.VolumeMounts) != setupDigest(y.VolumeMounts) {
		return false
	}
	for i, port := range y.Ports {
		if port.HostPort != 0 || port.HostIP != "" || port.Name != x.Ports[i].Name || port.ContainerPort != x.Ports[i].ContainerPort {
			return false
		}
	}
	return true
}

func protectionProbeMatches(a, b *core.Probe) bool {
	if a == nil || a.HTTPGet == nil || b == nil || b.HTTPGet == nil || b.Exec != nil || b.TCPSocket != nil || b.GRPC != nil {
		return false
	}
	x, y := a.DeepCopy(), b.DeepCopy()
	for _, p := range []*core.Probe{x, y} {
		if p.SuccessThreshold == 0 {
			p.SuccessThreshold = 1
		}
		if p.FailureThreshold == 0 {
			p.FailureThreshold = 3
		}
	}
	return setupDigest(x) == setupDigest(y)
}

// Deployment status can lag the live Pod and does not attest to Pod admission.
// Observe the single matching Pod and its ReplicaSet before recording recovery.
func observePrivatePod(ctx context.Context, k *kube.Clients, d *apps.Deployment) (string, string, *core.Pod) {
	selector, err := meta.LabelSelectorAsSelector(d.Spec.Selector)
	if err != nil || selector.Empty() {
		return "failed", "The private Deployment selector changed.", nil
	}
	c, err := k.CoreV1()
	if err != nil {
		return "running", "The private application Pod cannot be inspected.", nil
	}
	pods, err := c.Pods(d.Namespace).List(ctx, meta.ListOptions{LabelSelector: selector.String(), Limit: 2})
	if err != nil || pods.Continue != "" {
		return "running", "The private application Pod cannot be confirmed. Check Pod access and matching Pods.", nil
	}
	if len(pods.Items) != 1 {
		return "running", "Waiting for exactly one private application Pod.", nil
	}
	pod := &pods.Items[0]
	owner := meta.GetControllerOf(pod)
	if !rolloutIdentity(pod, d.Namespace, "") || pod.DeletionTimestamp != nil || owner == nil || owner.Kind != "ReplicaSet" || owner.APIVersion != apps.SchemeGroupVersion.String() || !kube.Name(owner.Name) || owner.UID == "" {
		return "failed", "The private Pod identity or ReplicaSet controller could not be verified.", nil
	}
	match := maps.Clone(d.Spec.Template.Labels)
	hash := pod.Labels[apps.DefaultDeploymentUniqueLabelKey]
	if match == nil || !kube.Label(hash) {
		return "failed", "The private Pod's rollout labels changed.", nil
	}
	match[apps.DefaultDeploymentUniqueLabelKey] = hash
	if !maps.Equal(pod.Labels, match) || !protectionPrivatePodMatches(d.Spec.Template.Spec, pod.Spec) {
		return "failed", "The admitted private Pod differs from the reviewed execution profile or HTTP readiness probe.", nil
	}
	a, err := k.AppsV1()
	if err != nil {
		return "running", "The private ReplicaSet cannot be inspected.", nil
	}
	rs, err := a.ReplicaSets(d.Namespace).Get(ctx, owner.Name, meta.GetOptions{})
	if err != nil {
		return "running", "The private ReplicaSet cannot be confirmed. Check ReplicaSet access.", nil
	}
	parent := meta.GetControllerOf(rs)
	if !rolloutIdentity(rs, d.Namespace, owner.Name) || rs.UID != owner.UID || rs.DeletionTimestamp != nil || parent == nil ||
		parent.Kind != "Deployment" || parent.APIVersion != apps.SchemeGroupVersion.String() || parent.Name != d.Name || parent.UID != d.UID ||
		rs.Spec.Selector == nil || len(rs.Spec.Selector.MatchExpressions) != 0 || !maps.Equal(rs.Spec.Selector.MatchLabels, match) ||
		!maps.Equal(rs.Spec.Template.Labels, match) || rs.Spec.Template.Spec.NodeName != "" || !protectionPrivatePodMatches(d.Spec.Template.Spec, rs.Spec.Template.Spec) {
		return "failed", "The private Pod's ReplicaSet no longer matches the reviewed Deployment and selector.", nil
	}
	ready := slices.ContainsFunc(pod.Status.Conditions, func(c core.PodCondition) bool { return c.Type == core.PodReady && c.Status == core.ConditionTrue })
	if pod.Status.Phase == core.PodRunning && pod.Spec.NodeName != "" && ready && len(pod.Status.ContainerStatuses) == 1 {
		container := pod.Status.ContainerStatuses[0]
		if container.Name == pod.Spec.Containers[0].Name && container.Ready && container.State.Running != nil {
			return "complete", "Fresh bytes verified and the private application's HTTP readiness check passed.", pod
		}
	}
	return "running", "Waiting for the private Pod to pass the reviewed HTTP readiness probe.", nil
}

func protectionVolumeMatches(want, got core.Volume) bool {
	x, y := want.DeepCopy(), got.DeepCopy()
	for _, v := range []*core.Volume{x, y} {
		if v.Secret != nil && v.Secret.DefaultMode == nil {
			v.Secret.DefaultMode = ptr.To(int32(0644))
		}
		if v.ConfigMap != nil && v.ConfigMap.DefaultMode == nil {
			v.ConfigMap.DefaultMode = ptr.To(int32(0644))
		}
		if v.Projected != nil && v.Projected.DefaultMode == nil {
			v.Projected.DefaultMode = ptr.To(int32(0644))
		}
	}
	return setupDigest(x) == setupDigest(y)
}

func (rec protectionRecord) validateRestoredClaim(ctx context.Context, k *kube.Clients, verified protectionRecord) error {
	if verified.Manifest.Claim == nil {
		return nil
	}
	c, err := k.CoreV1()
	if err != nil {
		return err
	}
	claim, err := c.PersistentVolumeClaims(rec.Request.DestinationNamespace).Get(ctx, verified.claimName(), meta.GetOptions{})
	if err != nil {
		return protectionAPIError(err, "Verified restore claim")
	}
	if !verified.owns(claim, verified.Request.DestinationNamespace, verified.claimName()) || string(claim.UID) != verified.ClaimUID || claim.Status.Phase != core.ClaimBound || claim.Spec.VolumeName == "" {
		return kube.E(409, "The verified restore claim changed or is no longer bound.")
	}
	return nil
}

func (rec protectionRecord) restoreSummary() string {
	return fmt.Sprintf("%s/%s", rec.Request.DestinationNamespace, rec.Request.DestinationName)
}

// Re-read the live namespace on every verification and isolation check.
func (rec protectionRecord) verifyRehearsalScope(ctx context.Context, c coreclient.CoreV1Interface, ns, message string) error {
	n, err := c.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if err != nil {
		return protectionAPIError(err, "Rehearsal namespace")
	}
	if n.Name != ns || string(n.UID) != rec.DestinationUID || n.DeletionTimestamp != nil || n.Labels[protectionRehearsal] != "true" {
		return kube.E(409, message)
	}
	return nil
}
