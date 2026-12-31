package app

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	kyaml "k8s.io/apimachinery/pkg/util/yaml"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
	requests "k8s.io/component-helpers/resource"
	"sigs.k8s.io/yaml"
)

func applicationDiscoveryFailure(err error) a.Evidence {
	status, _ := kube.SDKError(err).(*kube.Error)
	if kube.IsNotFound(err) {
		return a.Evidence{State: a.Missing}
	}
	if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) || status != nil && (status.Code == 403 || status.Code == 401) {
		return a.Evidence{State: a.Denied}
	}
	return a.Evidence{State: a.Unknown}
}

func assessmentStop(state, check, remedy string) *client.ApplicationAssessment {
	result := emptyAssessment(state, check, remedy)
	return &result
}

func checkApplicationInputs(in client.ApplicationIntent, p a.Profile, intent a.Intent) *client.ApplicationAssessment {
	for _, f := range p.Configuration.Inputs {
		switch f.Type {
		case "existingFilesystemClaim", "configMapRef":
			// Claims are resolved by UID below.
		case "boolean", "integer", "enum", "quantity":
			// Only typed, declared scalars with a separately approved exact
			// intent and render. Never reinterpret a binding as an override.
			if len(f.EditablePath()) == 0 || in.Answers[f.ID].Name != "" || in.Answers[f.ID].UID != "" {
				return assessmentStop("blocked", "values", "Use the declared scalar setting.")
			}
		default:
			return assessmentStop("unverified", "adapter", "This setting needs an approved binding adapter.")
		}
	}
	for _, e := range p.Networking.Endpoints {
		audience := intent.Audiences[e.ID]
		if audience == "" {
			audience = e.DefaultAudience
		}
		if audience != "cluster" {
			return assessmentStop("unverified", "network", "Verify the audience and certificate with an approved route provider.")
		}
	}
	return nil
}

func appendApplicationGuidance(out *client.ApplicationAssessment, grant applicationApproval, p a.Profile, paired, scheduled bool) {
	if paired {
		out.Warnings = append(out.Warnings, client.ApplicationReason{Check: "mqtt", State: "advisory", Remedy: fmt.Sprintf("Allow trusted clients on TCP %d only. Block other ports on both Services. MQTT has no TLS.", privateMQTTPort(p))})
	}
	if scheduled {
		out.Warnings = append(out.Warnings, client.ApplicationReason{Check: "schedule", State: "advisory", Remedy: "Schedule " + p.Health.Workloads[0].Schedule + " is suspended. Installation will not start a Job."})
	}
	for _, id := range slices.Sorted(maps.Keys(grant.Attachments)) {
		b := grant.Attachments[id]
		out.Warnings = append(out.Warnings, client.ApplicationReason{Check: "attachment/" + id, State: "advisory", Remedy: "Use existing " + b.Kind + " " + b.Name + " in " + grant.Namespace + ". Retained on removal."})
	}
	if r := grant.Placement; r != nil {
		out.Permissions = append(out.Permissions, "Reserved "+r.Architecture+" nodes. Tolerates "+r.TaintKey+"="+r.TaintValue+" (NoSchedule).")
	}
}

func applicationServiceEvidence(ctx context.Context, api typed.CoreV1Interface, namespace string, services []string, paired bool, p a.Profile, facts map[string]a.Evidence) {
	availability := a.Evidence{State: a.Satisfied}
	for _, service := range services {
		_, err := api.Services(namespace).Get(ctx, service, meta.GetOptions{})
		if err == nil {
			availability.State = a.Incompatible
			break
		}
		if failure := applicationDiscoveryFailure(err); failure.State != a.Missing {
			availability = failure
			break
		}
	}
	if paired {
		facts["combined-exposure"] = availability
	}
	for _, e := range p.Networking.Endpoints {
		for _, o := range e.Options {
			if o.Audience != "cluster" || o.Route != "none" || o.ServiceType != "ClusterIP" {
				continue
			}
			prefix := "network/" + e.ID + "/" + o.ID + "/"
			facts[prefix+"authorization"] = facts["authorization"]
			facts[prefix+"ports-free"] = availability
			for _, k := range []string{"scope", "binding"} {
				facts[prefix+k] = a.Evidence{State: a.Satisfied}
			}
			for _, port := range e.Ports {
				facts[prefix+fmt.Sprintf("%s/%d", port.Transport, port.ServicePort)] = a.Evidence{State: a.Satisfied}
			}
		}
	}
}

func applicationQuotaEvidence(ctx context.Context, api typed.CoreV1Interface, namespace string, pod core.Pod, replicas int) a.Evidence {
	hasLimits := false
	err := evidencePages(ctx, api.LimitRanges(namespace).List, func(l *core.LimitRangeList) []core.LimitRange { return l.Items }, func(rows []core.LimitRange) {
		hasLimits = hasLimits || len(rows) > 0
	})
	if err != nil {
		return applicationDiscoveryFailure(err)
	}
	if hasLimits {
		return a.Evidence{State: a.Unknown}
	}
	ids := []string{}
	state := a.Satisfied
	err = evidencePages(ctx, api.ResourceQuotas(namespace).List, func(l *core.ResourceQuotaList) []core.ResourceQuota { return l.Items }, func(rows []core.ResourceQuota) {
		for i := range rows {
			q := &rows[i]
			ids = append(ids, string(q.UID)+"/"+q.ResourceVersion)
		}
		if state != a.Satisfied {
			return
		}
		if fits, known := kube.ApplicationQuota(rows, pod, replicas); !known {
			state = a.Unknown
		} else if !fits {
			state = a.Incompatible
		}
	})
	if err != nil {
		return applicationDiscoveryFailure(err)
	}
	if state == a.Unknown {
		return a.Evidence{State: state}
	}
	slices.Sort(ids)
	return a.Evidence{State: state, Identity: a.Digest(ids)}
}

func applicationPlacementEvidence(ctx context.Context, api typed.CoreV1Interface, namespace string, claims map[string]bool, volumes []core.PersistentVolume, pod core.Pod, replicas int) a.Evidence {
	placement := kube.NewApplicationPlacement(pod, volumes)
	err := evidencePages(ctx, api.Nodes().List, func(l *core.NodeList) []core.Node { return l.Items }, placement.AddNodes)
	if err != nil {
		return applicationDiscoveryFailure(err)
	}
	conflict := false
	err = evidencePages(ctx, placementPods(api), func(l *placementPage) []*scheduledPod { return l.Items }, func(rows []*scheduledPod) {
		for _, row := range rows {
			p := row.pod()
			placement.AddPod(&p)
			if p.Namespace != namespace || p.Status.Phase == core.PodSucceeded || p.Status.Phase == core.PodFailed {
				continue
			}
			for _, v := range p.Spec.Volumes {
				if pvc := v.PersistentVolumeClaim; pvc != nil && claims[pvc.ClaimName] {
					conflict = true
				}
			}
		}
	})
	if err != nil {
		return applicationDiscoveryFailure(err)
	}
	if conflict || !placement.Fits(replicas) {
		return a.Evidence{State: a.Incompatible}
	}
	return a.Evidence{State: a.Satisfied}
}

// The signed template names the private listener and a separate discovery
// Service. The reviewed render and attachment identities bind the exact chart
// configuration. Protocol-level login and retention are qualification tests.
func privateMQTTPort(p a.Profile) int {
	endpoints := p.Networking.Endpoints
	if len(endpoints) != 2 || endpoints[0].ApplicationProtocol != "mqtt" || endpoints[1].ApplicationProtocol != "tcp" || endpoints[0].Service == endpoints[1].Service || len(p.Credentials) == 0 || p.Permissions.ExistingServiceAccount == "" {
		return 0
	}
	for _, e := range endpoints {
		if !kube.Label(e.Service) || len(e.Ports) == 0 || len(e.Options) != 1 || e.Options[0].Audience != "cluster" || e.Options[0].ServiceType != "ClusterIP" || e.Options[0].Route != "none" {
			return 0
		}
		for _, port := range e.Ports {
			if port.Transport != "TCP" {
				return 0
			}
		}
	}
	for _, port := range endpoints[0].Ports {
		if port.ServicePortName == "mqtt" {
			return port.ServicePort
		}
	}
	return 0
}

func controllerEvidence(ctx context.Context, k *kube.Clients, g applicationApproval, name string) (a.Evidence, a.Evidence) {
	gv := schema.GroupVersion{Group: "helm.cattle.io", Version: "v1"}
	kind := "helmcharts"
	if g.Reconciler == "flux" {
		gv = schema.GroupVersion{Group: "helm.toolkit.fluxcd.io", Version: "v2"}
		kind = "helmreleases"
	}
	result := a.Evidence{State: a.Unknown}
	resources, e := k.Discover(ctx, gv)
	if e != nil {
		return applicationDiscoveryFailure(e), result
	}
	if !slices.ContainsFunc(resources.APIResources, func(r meta.APIResource) bool {
		return r.Namespaced && r.Name == kind && slices.Contains(r.Verbs, "create")
	}) {
		return a.Evidence{State: a.Missing}, result
	}
	dyn, e := k.Dynamic()
	if e != nil {
		return result, result
	}
	_, e = dyn.Resource(gv.WithResource(kind)).Namespace(g.Namespace).Get(ctx, name, meta.GetOptions{})
	if e == nil {
		return a.Evidence{State: a.Incompatible}, result
	}
	if applicationDiscoveryFailure(e).State != a.Missing {
		return applicationDiscoveryFailure(e), result
	}
	verified := a.Evidence{State: a.Satisfied, Identity: gv.String()}
	if g.Reconciler == "flux" {
		if g.Flux == nil {
			return result, result
		}
		verified, _ = g.Flux.verify(ctx, k, g.Namespace)
		if verified.State != a.Satisfied {
			return verified, result
		}
	}
	allowed, e := k.Review(ctx, auth.ResourceAttributes{Namespace: g.Namespace, Verb: "create", Group: gv.Group, Version: gv.Version, Resource: kind})
	if e != nil {
		return verified, applicationDiscoveryFailure(e)
	}
	if !allowed {
		return verified, a.Evidence{State: a.Incompatible}
	}
	return verified, a.Evidence{State: a.Satisfied}
}
func privateWorkload(raw []byte) (core.Pod, int, []string, bool) {
	return workloadWithClaims(raw, nil)
}
func workloadWithClaims(raw []byte, templates map[string]a.TemplateClaim) (core.Pod, int, []string, bool) {
	var result core.Pod
	count := 0
	var services []core.Service
	governing := ""
	scheduled := false
	found := false
	reader := kyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(raw)))
	for {
		doc, e := reader.Read()
		if e == io.EOF {
			break
		}
		var head meta.TypeMeta
		if e != nil || yaml.Unmarshal(doc, &head) != nil {
			return core.Pod{}, 0, nil, false
		}
		switch head.Kind {
		case "CronJob":
			var d batch.CronJob
			if found || yaml.UnmarshalStrict(doc, &d) != nil || d.Spec.Suspend == nil || !*d.Spec.Suspend {
				return core.Pod{}, 0, nil, false
			}
			found, scheduled = true, true
			result.Spec = d.Spec.JobTemplate.Spec.Template.Spec
			count = 1
		case "StatefulSet":
			var d apps.StatefulSet
			if found || yaml.UnmarshalStrict(doc, &d) != nil || len(d.Spec.VolumeClaimTemplates) != 0 && templates == nil || d.Spec.ServiceName == "" || d.Spec.Ordinals != nil && d.Spec.Ordinals.Start != 0 {
				return core.Pod{}, 0, nil, false
			}
			expanded, claims, valid := a.StatefulClaims(&d)
			if !valid {
				return core.Pod{}, 0, nil, false
			}
			maps.Copy(templates, claims)
			governing = d.Spec.ServiceName
			found = true
			result.Spec = expanded
			count = 1
			if d.Spec.Replicas != nil {
				count = int(*d.Spec.Replicas)
			}
		case "Deployment":
			var d apps.Deployment
			if found || yaml.UnmarshalStrict(doc, &d) != nil {
				return core.Pod{}, 0, nil, false
			}
			found = true
			result.Spec = d.Spec.Template.Spec
			count = 1
			if d.Spec.Replicas != nil {
				count = int(*d.Spec.Replicas)
			}
		case "Service":
			var s core.Service
			if len(services) >= 2 || yaml.UnmarshalStrict(doc, &s) != nil || !kube.Name(s.Name) {
				return core.Pod{}, 0, nil, false
			}
			services = append(services, s)
		}
	}
	spec := result.Spec
	supported := spec.SchedulerName == "" || spec.SchedulerName == "default-scheduler"
	if spec.Affinity != nil && (spec.Affinity.PodAffinity != nil || spec.Affinity.PodAntiAffinity != nil) {
		supported = false
	}
	// The client Service must be independent of a headless discovery
	// Service, which may publish addresses before readiness.
	var names []string
	switch len(services) {
	case 1:
		names = []string{services[0].Name}
		supported = supported && (governing == "" || governing == names[0])
	case 2:
		client, peer := services[0], services[1]
		if client.Name == governing {
			client, peer = peer, client
		}
		supported = supported && peer.Name == governing && client.Name != governing && peer.Spec.ClusterIP == "None" && client.Spec.ClusterIP == "" && !client.Spec.PublishNotReadyAddresses && peer.Spec.Type == core.ServiceTypeClusterIP && client.Spec.Type == core.ServiceTypeClusterIP
		names = []string{client.Name, peer.Name}
	}
	return result, count, names, found && supported && scheduled == (len(names) == 0) && len(spec.TopologySpreadConstraints) == 0
}

// Sizing is per pod. Quota and placement check the complete replica count.
func fitsApplicationSize(pod core.Pod, storage resource.Quantity, size *a.Size) bool {
	r := requests.PodRequests(&pod, requests.PodResourcesOptions{})
	return r.Cpu().Cmp(resource.MustParse(size.CPU)) >= 0 && r.Memory().Cmp(resource.MustParse(size.Memory)) >= 0 && storage.Cmp(resource.MustParse(size.Storage)) >= 0
}

// applicationPreview projects an already inspected, approved render. Construct
// fresh objects rather than attempting to redact arbitrary Kubernetes fields.
func applicationPreview(raw []byte) string {
	reader := kyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(raw)))
	var result strings.Builder
	for {
		doc, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ""
		}
		if len(bytes.TrimSpace(doc)) == 0 {
			continue
		}
		var safe struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Metadata   struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace,omitempty"`
			} `json:"metadata"`
			Spec *struct {
				Replicas *int32 `json:"replicas,omitempty"`
				Type     string `json:"type,omitempty"`
				Ports    []struct {
					Port     int32  `json:"port"`
					Protocol string `json:"protocol,omitempty"`
				} `json:"ports,omitempty"`
			} `json:"spec,omitempty"`
		}
		if yaml.Unmarshal(doc, &safe) != nil || !kube.Name(safe.Metadata.Name) {
			return ""
		}
		switch safe.APIVersion + "/" + safe.Kind {
		case "batch/v1/CronJob", "apps/v1/Deployment", "apps/v1/StatefulSet", "v1/Service", "v1/ServiceAccount", "v1/ConfigMap":
		default:
			return ""
		}
		b, err := yaml.Marshal(safe)
		if err != nil || result.Len()+len(b)+4 > 64<<10 {
			return ""
		}
		if result.Len() > 0 {
			result.WriteString("---\n")
		}
		result.Write(b)
	}
	return result.String()
}
