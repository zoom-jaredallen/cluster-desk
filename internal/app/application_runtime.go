package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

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

func observePrivateInventory(ctx context.Context, k *kube.Clients, rec applicationRecord, owners map[string]meta.ObjectMeta) (applicationRecord, error) {
	ns := rec.Scope.Namespace
	api, err := k.CoreV1()
	if err != nil {
		return rec, err
	}
	workloads, err := k.AppsV1()
	if err != nil {
		return rec, err
	}
	rec.UIDs = maps.Clone(rec.UIDs)
	if rec.UIDs == nil {
		rec.UIDs = map[string]string{}
	}
	ready := true
	var scheduled *batch.CronJob
	var services []*core.Service
	var stateful *apps.StatefulSet
	var deployment *apps.Deployment
	drift := func(id string) (applicationRecord, error) {
		rec.Operation.State = "investigate"
		rec.Operation.NextCheck = "Verify ownership and reviewed settings for " + id + "."
		return rec, nil
	}
	if rec.ArchiveDigest != "" {
		for _, b := range rec.Attachments {
			if b.check(ctx, api, ns).State != a.Satisfied {
				return drift(b.Kind + "/" + b.Name)
			}
		}
		for name, uid := range rec.ClaimUIDs {
			claim, e := api.PersistentVolumeClaims(ns).Get(ctx, name, meta.GetOptions{})
			if e != nil && applicationDiscoveryFailure(e).State != a.Missing {
				return rec, kube.SDKError(e)
			}
			if e != nil || uid == "" || uid != string(claim.UID) || claim.DeletionTimestamp != nil {
				return drift("PersistentVolumeClaim/" + name)
			}
			id := "PersistentVolumeClaim/" + name
			if b, ok := rec.Delayed[name]; ok {
				if !kube.Name(b.Grant.Class) || claim.Spec.StorageClassName == nil || *claim.Spec.StorageClassName != b.Grant.Class {
					return drift(id)
				}
				sc, err := b.Grant.class(ctx, k)
				if err != nil || !b.Grant.matches(sc) {
					return drift(id)
				}
				if claim.Status.Phase == core.ClaimPending && rec.UIDs[id] == "" {
					rec.updateProgress("storage", time.Now())
					return rec, nil
				}
				if !acceptableClaim(claim, b.Mount) || !kube.Name(claim.Spec.VolumeName) {
					return drift(id)
				}
				volume, err := api.PersistentVolumes().Get(ctx, claim.Spec.VolumeName, meta.GetOptions{})
				if err != nil || !validVolume(volume, claim) || volume.Spec.StorageClassName != b.Grant.Class || rec.UIDs[id] != "" && rec.UIDs[id] != string(volume.UID) {
					return drift(id)
				}
				rec.UIDs[id] = string(volume.UID)
			} else if claim.Status.Phase != core.ClaimBound {
				return drift(id)
			}
		}
	}
	if rec.ArchiveDigest != "" && rec.Flux == nil {
		name := "chart-content-" + rec.Operation.Name
		id := "ConfigMap/" + name
		cm, e := api.ConfigMaps(ns).Get(ctx, name, meta.GetOptions{})
		if e != nil {
			if applicationDiscoveryFailure(e).State != a.Missing {
				return rec, kube.SDKError(e)
			}
			if rec.UIDs[id] != "" {
				return drift(id)
			}
			return rec, nil
		}
		if !matchesControllerArchive(cm, rec) || rec.UIDs[id] != "" && rec.UIDs[id] != string(cm.UID) {
			return drift(id)
		}
		rec.UIDs[id] = string(cm.UID)
	}
	for _, id := range rec.Objects {
		kind, name, _ := strings.Cut(id, "/")
		var obj meta.Object
		var fingerprint string
		switch kind {
		case "CronJob":
			jobs, e := k.BatchV1()
			if e != nil {
				return rec, e
			}
			scheduled, err = jobs.CronJobs(ns).Get(ctx, name, meta.GetOptions{})
			if err == nil {
				obj = scheduled
				fingerprint = scheduleFingerprint(scheduled)
				if scheduled.Spec.Suspend == nil || !*scheduled.Spec.Suspend || len(scheduled.Status.Active) > 0 || scheduled.Status.LastScheduleTime != nil || scheduled.Status.LastSuccessfulTime != nil {
					return drift(id)
				}
			}
		case "ConfigMap":
			cm, e := api.ConfigMaps(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if e == nil {
				obj = cm
				fingerprint = configFingerprint(cm)
			}
		case "StatefulSet":
			d, e := workloads.StatefulSets(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if e == nil {
				obj = d
				fingerprint = statefulFingerprint(d)
				stateful = d
				_, templates, valid := a.StatefulClaims(d)
				if !valid || len(templates) != len(rec.Templates) {
					return drift(id)
				}
				for claimName, decl := range templates {
					b, approved := rec.Templates[claimName]
					claimID := "PersistentVolumeClaim/" + claimName
					if !approved || b.Grant.Class != decl.Class || b.Mount.ClaimTemplate != decl.Template {
						return drift(claimID)
					}
					claim, e := api.PersistentVolumeClaims(ns).Get(ctx, claimName, meta.GetOptions{})
					if e != nil {
						if rec.UIDs[claimID] == "" && applicationDiscoveryFailure(e).State == a.Missing {
							rec.updateProgress("storage", time.Now())
							return rec, nil
						}
						return drift(claimID)
					}
					if claim.UID == "" || claim.DeletionTimestamp != nil || len(claim.OwnerReferences) != 0 || claim.Spec.StorageClassName == nil ||
						*claim.Spec.StorageClassName != decl.Class || claim.CreationTimestamp.Before(&d.CreationTimestamp) ||
						rec.UIDs[claimID] != "" && rec.UIDs[claimID] != string(claim.UID) || claim.Spec.DataSource != nil || claim.Spec.DataSourceRef != nil {
						return drift(claimID)
					}
					rec.UIDs[claimID] = string(claim.UID)
					volumeID := "VolumeFor/" + claimName
					if claim.Status.Phase == core.ClaimPending && rec.UIDs[volumeID] == "" {
						rec.updateProgress("storage", time.Now())
						return rec, nil
					}
					sc, e := b.Grant.class(ctx, k)
					if e != nil || !b.Grant.templateClass(sc) || !acceptableClaim(claim, b.Mount) || !kube.Name(claim.Spec.VolumeName) {
						return drift(claimID)
					}
					volume, e := api.PersistentVolumes().Get(ctx, claim.Spec.VolumeName, meta.GetOptions{})
					if e != nil || !validVolume(volume, claim) || volume.Spec.StorageClassName != decl.Class || rec.UIDs[volumeID] != "" && rec.UIDs[volumeID] != string(volume.UID) {
						return drift(claimID)
					}
					rec.UIDs[volumeID] = string(volume.UID)
				}
				ready = ready && d.Status.ObservedGeneration >= d.Generation && d.Status.ReadyReplicas == 1 && d.Status.UpdatedReplicas == 1 && d.Status.Replicas == 1 && d.Status.CurrentRevision != "" && d.Status.CurrentRevision == d.Status.UpdateRevision
			}
		case "Deployment":
			d, e := workloads.Deployments(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if e == nil {
				obj = d
				deployment = d
				fingerprint = workloadFingerprint(d.Spec.Template, d.Spec.Selector, d.Spec.Replicas)
				ready = ready && deploymentConverged(d)
			}
		case "Service":
			service, e := api.Services(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if err == nil {
				services = append(services, service)
				obj = service
				fingerprint = serviceFingerprint(service)
			}
		case "ServiceAccount":
			sa, e := api.ServiceAccounts(ns).Get(ctx, name, meta.GetOptions{})
			err = e
			if e == nil {
				obj = sa
				fingerprint = accountFingerprint(sa)
			}
		default:
			return drift(id)
		}
		if err != nil {
			if applicationDiscoveryFailure(err).State != a.Missing {
				return rec, kube.SDKError(err)
			}
			if rec.UIDs[id] != "" {
				return drift(id)
			}
			ready = false
			continue
		}
		labels := obj.GetAnnotations()
		uid := string(obj.GetUID())
		if uid == "" || obj.GetDeletionTimestamp() != nil || labels["meta.helm.sh/release-name"] != rec.Operation.Name || labels["meta.helm.sh/release-namespace"] != ns || rec.Fingerprints[id] != fingerprint || rec.UIDs[id] != "" && rec.UIDs[id] != uid {
			return drift(id)
		}
		rec.UIDs[id] = uid
	}
	if ready && scheduled != nil {
		rec.Operation.State = "suspended"
		rec.Operation.NextCheck = "Schedule " + scheduled.Spec.Schedule + " is suspended. No scheduled run observed. Check repository permissions before enabling it."
		return rec, nil
	}
	if !ready || len(services) == 0 {
		rec.updateProgress(waitingStage(ctx, k, ns, deployment, stateful), time.Now())
		return rec, nil
	}
	var expected *core.Pod
	if stateful != nil {
		pod, err := api.Pods(ns).Get(ctx, stateful.Name+"-0", meta.GetOptions{})
		if err != nil {
			if applicationDiscoveryFailure(err).State == a.Missing {
				return rec, nil
			}
			return rec, kube.SDKError(err)
		}
		want, _, valid := a.StatefulClaims(stateful)
		if !valid || pod.UID == "" || pod.DeletionTimestamp != nil || !meta.IsControlledBy(pod, stateful) || !matchesPrivateExecution(want, pod.Spec) || pod.Labels["controller-revision-hash"] != stateful.Status.CurrentRevision {
			return drift("Pod/" + pod.Name)
		}
		expected = pod
	}
	endpoints, err := k.DiscoveryV1()
	if err != nil {
		return rec, err
	}
	if len(services) == 2 {
		if stateful == nil || expected == nil {
			return drift("Service")
		}
		if services[0].Name == stateful.Spec.ServiceName {
			services[0], services[1] = services[1], services[0]
		}
		if services[1].Name != stateful.Spec.ServiceName || services[1].Spec.ClusterIP != "None" || services[0].Spec.ClusterIP == "None" || services[0].Spec.PublishNotReadyAddresses {
			return drift("Service")
		}
		if !slices.ContainsFunc(expected.Status.Conditions, func(c core.PodCondition) bool { return c.Type == core.PodReady && c.Status == core.ConditionTrue }) {
			return rec, nil
		}
	}
	for index, service := range services {
		list, err := endpoints.EndpointSlices(ns).List(ctx, meta.ListOptions{LabelSelector: "kubernetes.io/service-name=" + service.Name, Limit: 50})
		if err != nil {
			return rec, kube.SDKError(err)
		}
		if list.Continue != "" {
			return rec, kube.E(503, "Endpoint inventory incomplete")
		}
		hasReady := false
		verifiedPods := map[string]*core.Pod{}
		for i := range list.Items {
			set := &list.Items[i]
			if len(services) == 2 && !meta.IsControlledBy(set, service) {
				return drift("Service/" + service.Name)
			}
			if !meta.IsControlledBy(set, service) || set.DeletionTimestamp != nil {
				continue
			}
			for _, ep := range set.Endpoints {
				if ep.Conditions.Ready != nil && *ep.Conditions.Ready && len(ep.Addresses) > 0 {
					if len(services) == 2 && (ep.Conditions.Terminating != nil && *ep.Conditions.Terminating || !matchesPodAddresses(ep.Addresses, expected)) {
						return drift("Service/" + service.Name)
					}
					if expected != nil && !matchesStatefulPod(ep.TargetRef, expected) {
						return drift("Service/" + service.Name)
					}
					if deployment != nil {
						ref := ep.TargetRef
						if ref == nil || ref.Kind != "Pod" || ref.Namespace != ns || ref.UID == "" || !kube.Name(ref.Name) {
							return drift("Service/" + service.Name)
						}
						uid := string(ref.UID)
						if verifiedPods[uid] == nil {
							if len(verifiedPods) >= int(desiredPrivateReplicas(deployment)) {
								return drift("Service/" + service.Name)
							}
							pod, e := api.Pods(ns).Get(ctx, ref.Name, meta.GetOptions{})
							if e != nil {
								return rec, kube.SDKError(e)
							}
							rs := meta.GetControllerOf(pod)
							if !matchesPrivateExecution(deployment.Spec.Template.Spec, pod.Spec) || pod.UID != ref.UID || pod.DeletionTimestamp != nil || rs == nil || rs.Kind != "ReplicaSet" || rs.APIVersion != "apps/v1" || !kube.Name(rs.Name) {
								return drift("Service/" + service.Name)
							}
							replica := owners[rs.Name]
							if owners == nil {
								live, e := workloads.ReplicaSets(ns).Get(ctx, rs.Name, meta.GetOptions{})
								if e != nil {
									return rec, kube.SDKError(e)
								}
								replica = live.ObjectMeta
							}
							if rs.UID == "" || replica.UID != rs.UID || replica.Name != rs.Name || replica.Namespace != ns || replica.DeletionTimestamp != nil || !meta.IsControlledBy(&replica, deployment) {
								return drift("Service/" + service.Name)
							}
							verifiedPods[uid] = pod
						}
						pod := verifiedPods[uid]
						if pod.Name != ref.Name || desiredPrivateReplicas(deployment) > 1 && (ep.Conditions.Terminating != nil && *ep.Conditions.Terminating || !matchesPodAddresses(ep.Addresses, pod)) {
							return drift("Service/" + service.Name)
						}
					}
					hasReady = true
				}
			}
		}
		if !hasReady || deployment != nil && len(verifiedPods) != int(desiredPrivateReplicas(deployment)) {
			rec.updateProgress("readiness", time.Now())
			return rec, nil
		}
		// Only retain the actual ready backends of the primary Service.
		// Pod labels may differ from the template after admission.
		if index == 0 {
			rec.observedPods = nil
			if expected != nil {
				rec.observedPods = append(rec.observedPods, expected)
			}
			for _, pod := range verifiedPods {
				rec.observedPods = append(rec.observedPods, pod)
			}
		}
	}
	service := services[0]
	rec.Progress = installationProgress{}
	rec.Operation.State = "endpointsReady"
	rec.observedService = privateServiceName(rec, service)
	if rec.observedService != "" {
		rec.observedBackend = observedWebBackend(service, deployment, stateful)
		if rec.Flux != nil {
			rec.observedBackend.Version = ""
		}
	}
	rec.Operation.NextCheck = "Confirm private access from an intended client and complete application setup."
	if len(services) == 2 {
		for _, port := range service.Spec.Ports {
			if port.Name == "mqtt" && port.Protocol == core.ProtocolTCP {
				rec.Operation.NextCheck = fmt.Sprintf("Authenticate to %s on MQTT port %d from a trusted client. Verify retained messages and anonymous denial. This connection has no TLS.", service.Name, port.Port)
			}
		}
	}
	if rec.Operation.Package.Id == "rustfs" && rec.Attachments["keys"].Kind == "Secret" && rec.HTTPPort == 0 && len(service.Spec.Ports) == 2 && service.Spec.Ports[0].Port == 9000 && service.Spec.Ports[1].Port == 9001 {
		rec.Operation.NextCheck = "Connect a trusted S3 client to " + service.Name + " on port 9000 and verify a signed upload. Keep console port 9001 blocked. This connection has no TLS."
	}
	if len(service.Spec.Ports) == 1 && service.Spec.Ports[0].Port == 6379 && rec.Operation.Package.Id == "valkey" && rec.Attachments["acl"].Kind == "Secret" && rec.HTTPPort == 0 {
		rec.Operation.NextCheck = "From a trusted client in this namespace, connect to " + service.Name + " on TCP port 6379. Authenticate as default and test PING. This connection has no TLS."
	}
	return rec, nil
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
