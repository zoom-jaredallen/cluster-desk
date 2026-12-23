package app

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"io"
	"maps"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	kyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

// Persist only hashes of the reviewed private workload properties. This is
// a drift signal, never evidence that an application is reachable or usable.
func workloadFingerprint(template core.PodTemplateSpec, selector *meta.LabelSelector, count *int32) string {
	pod := template.Spec.DeepCopy()
	// API defaults the deprecated alias and the following Pod and probe fields.
	pod.DeprecatedServiceAccount = ""
	if pod.RestartPolicy == "" {
		pod.RestartPolicy = core.RestartPolicyAlways
	}
	if pod.DNSPolicy == "" {
		pod.DNSPolicy = core.DNSClusterFirst
	}
	if pod.SchedulerName == "" {
		pod.SchedulerName = core.DefaultSchedulerName
	}
	if pod.TerminationGracePeriodSeconds == nil {
		v := int64(30)
		pod.TerminationGracePeriodSeconds = &v
	}
	if pod.SecurityContext == nil {
		pod.SecurityContext = &core.PodSecurityContext{}
	}
	for i := range pod.Volumes {
		v := &pod.Volumes[i]
		mode := int32(0644)
		if v.Secret != nil && v.Secret.DefaultMode == nil {
			v.Secret.DefaultMode = &mode
		}
		if v.ConfigMap != nil && v.ConfigMap.DefaultMode == nil {
			v.ConfigMap.DefaultMode = &mode
		}
	}
	for _, group := range [][]core.Container{pod.Containers, pod.InitContainers} {
		for i := range group {
			c := &group[i]
			if c.ImagePullPolicy == "" {
				c.ImagePullPolicy = core.PullIfNotPresent
			}
			if c.TerminationMessagePath == "" {
				c.TerminationMessagePath = core.TerminationMessagePathDefault
			}
			if c.TerminationMessagePolicy == "" {
				c.TerminationMessagePolicy = core.TerminationMessageReadFile
			}
			// Admission fills the version on downward API references.
			for j := range c.Env {
				if src := c.Env[j].ValueFrom; src != nil && src.FieldRef != nil && src.FieldRef.APIVersion == "" {
					src.FieldRef.APIVersion = "v1"
				}
			}
			for j := range c.Ports {
				if c.Ports[j].Protocol == "" {
					c.Ports[j].Protocol = core.ProtocolTCP
				}
			}
			for _, probe := range []*core.Probe{c.LivenessProbe, c.ReadinessProbe, c.StartupProbe} {
				if probe == nil {
					continue
				}
				if probe.TimeoutSeconds == 0 {
					probe.TimeoutSeconds = 1
				}
				if probe.PeriodSeconds == 0 {
					probe.PeriodSeconds = 10
				}
				if probe.SuccessThreshold == 0 {
					probe.SuccessThreshold = 1
				}
				if probe.FailureThreshold == 0 {
					probe.FailureThreshold = 3
				}
				if probe.HTTPGet != nil && probe.HTTPGet.Scheme == "" {
					probe.HTTPGet.Scheme = core.URISchemeHTTP
				}
			}
		}
	}
	replicas := int32(1)
	if count != nil {
		replicas = *count
	}
	// ObjectMeta omits an empty annotations map during API serialization.
	// Keep each non-empty annotation in the reviewed workload identity.
	if len(template.Annotations) == 0 {
		template.Annotations = nil
	}
	return a.Digest([]any{selector, template.Labels, template.Annotations, replicas, pod})
}

func statefulFingerprint(d *apps.StatefulSet) string {
	start := int32(0)
	if d.Spec.Ordinals != nil {
		start = d.Spec.Ordinals.Start
	}
	if len(d.Spec.VolumeClaimTemplates) > 0 {
		if _, _, valid := a.StatefulClaims(d); !valid {
			return ""
		}
		d = d.DeepCopy()
		for i := range d.Spec.VolumeClaimTemplates {
			t := &d.Spec.VolumeClaimTemplates[i]
			if t.Spec.VolumeMode == nil {
				mode := core.PersistentVolumeFilesystem
				t.Spec.VolumeMode = &mode
			}
			t.Status = core.PersistentVolumeClaimStatus{}
			t.TypeMeta = meta.TypeMeta{}
		}
	}
	return a.Digest([]any{start, d.Spec.ServiceName, d.Spec.VolumeClaimTemplates, workloadFingerprint(d.Spec.Template, d.Spec.Selector, d.Spec.Replicas)})
}

func serviceFingerprint(s *core.Service) string {
	v := s.DeepCopy().Spec
	for i := range v.Ports {
		if v.Ports[i].Protocol == "" {
			v.Ports[i].Protocol = core.ProtocolTCP
		}
	}
	return a.Digest([]any{v.Type, v.Ports, v.Selector, v.ExternalIPs, v.ExternalName, v.LoadBalancerIP, v.PublishNotReadyAddresses, v.ClusterIP == "None"})
}
func accountFingerprint(sa *core.ServiceAccount) string {
	return a.Digest([]any{sa.AutomountServiceAccountToken, sa.ImagePullSecrets, sa.Secrets})
}

func configFingerprint(cm *core.ConfigMap) string {
	return a.Digest([]any{cm.Data, cm.BinaryData, cm.Immutable})
}

func runtimeFingerprints(raw []byte) (map[string]string, error) {
	out := map[string]string{}
	r := kyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(raw)))
	invalid := kube.E(409, "Cannot verify the reviewed resource inventory")
	for {
		doc, err := r.Read()
		if err == io.EOF {
			return out, nil
		}
		var h meta.TypeMeta
		if err != nil || yaml.Unmarshal(doc, &h) != nil {
			return nil, invalid
		}
		switch h.Kind {
		case "CronJob":
			var job batch.CronJob
			if yaml.Unmarshal(doc, &job) != nil {
				return nil, invalid
			}
			out[h.Kind+"/"+job.Name] = scheduleFingerprint(&job)
		case "ConfigMap":
			var cm core.ConfigMap
			if yaml.Unmarshal(doc, &cm) != nil {
				return nil, invalid
			}
			out[h.Kind+"/"+cm.Name] = configFingerprint(&cm)
		case "Service":
			var s core.Service
			if yaml.Unmarshal(doc, &s) != nil {
				return nil, invalid
			}
			out[h.Kind+"/"+s.Name] = serviceFingerprint(&s)
		case "StatefulSet":
			var d apps.StatefulSet
			if yaml.Unmarshal(doc, &d) != nil {
				return nil, invalid
			}
			out[h.Kind+"/"+d.Name] = statefulFingerprint(&d)
		case "Deployment":
			var d apps.Deployment
			if yaml.Unmarshal(doc, &d) != nil {
				return nil, invalid
			}
			out[h.Kind+"/"+d.Name] = workloadFingerprint(d.Spec.Template, d.Spec.Selector, d.Spec.Replicas)
		case "ServiceAccount":
			var sa core.ServiceAccount
			if yaml.Unmarshal(doc, &sa) != nil {
				return nil, invalid
			}
			out[h.Kind+"/"+sa.Name] = accountFingerprint(&sa)
		default:
			return nil, invalid
		}
	}
}

// K3s stages the inline chart in an owned ConfigMap. Never read Helm's
// storage Secret. No chart, claim contents or installer values enter Activity.
func matchesControllerArchive(cm *core.ConfigMap, rec applicationRecord) bool {
	name := rec.Operation.Name
	if cm.Namespace != rec.Scope.Namespace || cm.Name != "chart-content-"+name || cm.UID == "" || cm.DeletionTimestamp != nil || len(cm.OwnerReferences) != 1 || len(cm.Data) != 1 || len(cm.BinaryData) != 0 {
		return false
	}
	owner := cm.OwnerReferences[0]
	if owner.Kind != "HelmChart" || owner.APIVersion != "helm.cattle.io/v1" || owner.Name != name || owner.UID == "" || string(owner.UID) != rec.Operation.UID {
		return false
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(cm.Data[name+".tgz.base64"])
	return err == nil && len(raw) > 0 && "sha256:"+deskDigest(raw) == rec.ArchiveDigest
}

func matchesPodAddresses(addresses []string, pod *core.Pod) bool {
	if pod == nil || len(addresses) == 0 {
		return false
	}
	for _, ip := range addresses {
		if ip == "" || !slices.ContainsFunc(pod.Status.PodIPs, func(p core.PodIP) bool { return p.IP == ip }) {
			return false
		}
	}
	return true
}

func matchesStatefulPod(ref *core.ObjectReference, expected *core.Pod) bool {
	return ref != nil && ref.Kind == "Pod" && ref.Name == expected.Name && ref.Namespace == expected.Namespace && ref.UID == expected.UID
}

// A local port-forward hint is available only for the single private HTTP
// endpoint agreed at review. Never derive a browser URL from publisher data.
func reviewedHTTPPort(p a.Profile, selected []client.ApplicationMethod) int {
	if len(selected) != 1 || len(p.Networking.Endpoints) != 1 {
		return 0
	}
	e, m := p.Networking.Endpoints[0], selected[0]
	if e.ID != m.Endpoint || e.ApplicationProtocol != "http" || m.Audience != "cluster" || m.Route != "none" || m.ServiceType != "ClusterIP" || len(e.Ports) != 1 || e.Ports[0].Transport != "TCP" {
		return 0
	}
	for _, tls := range p.TLS {
		if tls.ID == m.Tls && tls.Termination == "none" {
			return e.Ports[0].ServicePort
		}
	}
	return 0
}

// Use only the Service and workload already checked against the reviewed
// inventory and ready endpoints. Never infer a workload from the release name.
func observedWebBackend(s *core.Service, deployment *apps.Deployment, stateful *apps.StatefulSet) *client.ApplicationWebBackend {
	b := &client.ApplicationWebBackend{ServiceUID: string(s.UID)}
	var kind string
	var obj *meta.ObjectMeta
	var selector *meta.LabelSelector
	var pod *core.PodTemplateSpec
	switch {
	case deployment != nil && stateful == nil:
		kind, obj, pod, selector = "Deployment", &deployment.ObjectMeta, &deployment.Spec.Template, deployment.Spec.Selector
	case stateful != nil && deployment == nil:
		kind, obj, pod, selector = "StatefulSet", &stateful.ObjectMeta, &stateful.Spec.Template, stateful.Spec.Selector
	default:
		return b
	}
	if obj.GetUID() == "" || obj.GetNamespace() != s.Namespace || len(s.Spec.Selector) == 0 || len(s.Spec.Ports) != 1 {
		return b
	}
	for k, v := range s.Spec.Selector {
		if value, ok := pod.Labels[k]; !ok || value != v {
			return b
		}
	}
	port := s.Spec.Ports[0].TargetPort
	n := int(port.IntVal)
	if port.StrVal != "" {
		for _, container := range pod.Spec.Containers {
			for _, p := range container.Ports {
				if p.Name == port.StrVal && (p.Protocol == "" || p.Protocol == core.ProtocolTCP) {
					if n != 0 {
						return b
					}
					n = int(p.ContainerPort)
				}
			}
		}
	}
	if n < 1 || n > 65535 {
		return b
	}
	b.Kind, b.Name, b.UID, b.TargetPort = kind, obj.GetName(), string(obj.GetUID()), &n
	release := s.Annotations["meta.helm.sh/release-name"]
	if applicationHelmOwner(s.ObjectMeta, release) && applicationHelmOwner(*obj, release) && selector != nil && len(selector.MatchExpressions) == 0 && maps.Equal(selector.MatchLabels, s.Spec.Selector) {
		b.Version = obj.ResourceVersion
	}
	return b
}

func privateServiceName(rec applicationRecord, s *core.Service) string {
	if rec.Operation.State != "endpointsReady" || rec.Operation.UID == "" || rec.HTTPPort < 1 || rec.HTTPPort > 65535 || s == nil || !kube.Label(s.Name) || s.Namespace != rec.Scope.Namespace || s.UID == "" || rec.UIDs["Service/"+s.Name] != string(s.UID) || s.Spec.Type != core.ServiceTypeClusterIP || len(s.Spec.ExternalIPs) > 0 || len(s.Spec.Ports) != 1 {
		return ""
	}
	port := s.Spec.Ports[0]
	if port.Protocol != core.ProtocolTCP || int(port.Port) != rec.HTTPPort {
		return ""
	}
	return s.Name
}

// A matching controller template does not prove that Pod admission left the
// executable, credentials and mounts intact. Check both regular and init
// containers. Ignore controller-assigned hostnames and node names.
func matchesPrivateExecution(want, got core.PodSpec) bool {
	if !matchesApplicationPlacement(want, got) || want.ServiceAccountName == "" || len(want.Containers) == 0 || len(got.EphemeralContainers) != 0 || got.HostNetwork || got.HostIPC || got.HostPID {
		return false
	}
	expected := want.DeepCopy()
	// Pod admission copies a missing resource request from the corresponding limit.
	for _, containers := range [][]core.Container{expected.InitContainers, expected.Containers} {
		for i := range containers {
			r := &containers[i].Resources
			for key, limit := range r.Limits {
				if r.Requests == nil {
					r.Requests = core.ResourceList{}
				}
				if _, ok := r.Requests[key]; !ok {
					r.Requests[key] = limit
				}
			}
		}
	}
	execution := func(p *core.PodSpec) string {
		// StatefulSet controllers can reorder synthesized claims.
		volumes := slices.Clone(p.Volumes)
		slices.SortFunc(volumes, func(a, b core.Volume) int { return strings.Compare(a.Name, b.Name) })
		return a.Digest([]any{p.ServiceAccountName, p.AutomountServiceAccountToken, p.ImagePullSecrets, p.SecurityContext, p.ShareProcessNamespace, p.RuntimeClassName, volumes, p.ResourceClaims, p.Resources, p.InitContainers, p.Containers})
	}
	digest := execution(expected)
	return digest != "" && digest == execution(&got)
}

// Include the entire job policy and template. Normalize the same Pod
// defaults as a Deployment without dropping any Job execution settings.
func scheduleFingerprint(job *batch.CronJob) string {
	spec := job.DeepCopy().Spec
	if spec.SuccessfulJobsHistoryLimit == nil {
		v := int32(3)
		spec.SuccessfulJobsHistoryLimit = &v
	}
	if spec.FailedJobsHistoryLimit == nil {
		v := int32(1)
		spec.FailedJobsHistoryLimit = &v
	}
	template := &spec.JobTemplate.Spec.Template
	workload := workloadFingerprint(*template, nil, nil)
	template.Spec = core.PodSpec{}
	return a.Digest([]any{spec, workload})
}
