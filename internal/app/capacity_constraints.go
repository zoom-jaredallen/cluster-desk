package app

import (
	"context"
	"maps"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

type placementPlan struct {
	pod           core.Pod
	requests      core.ResourceList
	claims        []string
	volumes       []*core.NodeSelector
	unknownVolume bool
	surge         *intstr.IntOrString
}

func preparePlacement(ctx context.Context, clients *kube.Clients, ns string, d client.CapacityDraft, out *client.CapacityReport) (*placementPlan, error) {
	if !kube.Label(ns) || d.Replicas == nil && d.Target == nil || d.Replicas != nil && (*d.Replicas < 0 || *d.Replicas > 1000) || d.Surge != nil && (*d.Surge < 0 || *d.Surge > 1000) {
		return nil, kube.E(400, "Choose a namespace and 0 to 1000 replicas and surge pods.")
	}
	if len(d.Selectors) > 32 || len(d.Tolerations) > 32 || len(d.Claims) > 8 || len(validation.IsValidLabelValue(d.Architecture)) > 0 {
		return nil, kube.E(400, "Check the architecture and number of placement constraints.")
	}
	for key, value := range d.Selectors {
		if len(validation.IsQualifiedName(key)) > 0 || len(validation.IsValidLabelValue(value)) > 0 || key == core.LabelArchStable && d.Architecture != "" && d.Architecture != value {
			return nil, kube.E(400, "Check required selectors against the selected architecture.")
		}
	}
	for _, name := range d.Claims {
		if !storageValidName(name) {
			return nil, kube.E(400, "Choose a valid claim name.")
		}
	}
	for _, t := range d.Tolerations {
		if len(validation.IsQualifiedName(t.Key)) > 0 || len(validation.IsValidLabelValue(t.Value)) > 0 || t.Operator != "Equal" && t.Operator != "Exists" || t.Operator == "Exists" && t.Value != "" || !slices.Contains([]string{"", "NoSchedule", "NoExecute", "PreferNoSchedule"}, t.Effect) {
			return nil, kube.E(400, "Check the toleration key, operator, value and effect.")
		}
	}
	overrides := core.ResourceList{}
	for name, value := range d.Requests {
		key := core.ResourceName(name)
		if key != core.ResourceCPU && key != core.ResourceMemory && key != core.ResourceEphemeralStorage || len(value) > 32 || strings.ContainsAny(value, "eE") {
			return nil, kube.E(400, "Enter CPU, memory or ephemeral storage in plain Kubernetes units.")
		}
		q, err := resource.ParseQuantity(value)
		if err != nil || q.Sign() < 0 || q.AsApproximateFloat64() > 1e18 || key == core.ResourceCPU && q.AsApproximateFloat64() > 1e9 {
			return nil, kube.E(400, "Check the requested CPU, memory and storage amounts.")
		}
		overrides[key] = diagnosticSchedulerQuantity(key, q)
	}
	p := &placementPlan{claims: d.Claims}
	if d.Target != nil {
		if err := p.controller(ctx, clients, ns, *d.Target, out); err != nil {
			return nil, err
		}
	}
	desired := out.Current
	if d.Replicas != nil {
		desired = *d.Replicas
	}
	if d.Rollout != nil && *d.Rollout {
		if d.Target == nil || d.Target.Kind != "Deployment" || d.Surge != nil || desired > 1000 {
			return nil, kube.E(400, "Use the live rollout strategy for a Deployment with at most 1000 replicas and no explicit surge.")
		}
		if p.surge != nil {
			surge, err := intstr.GetScaledValueFromIntOrPercent(p.surge, desired, true)
			if err != nil || surge < 0 || surge > 1000 {
				return nil, kube.E(400, "Choose an explicit surge between 0 and 1000.")
			}
			desired += surge
		}
	} else if d.Surge != nil {
		desired += *d.Surge
	}
	out.Additional = max(0, desired-out.Current)
	spec := &p.pod.Spec
	if spec.NodeSelector == nil {
		spec.NodeSelector = map[string]string{}
	}
	maps.Copy(spec.NodeSelector, d.Selectors)
	if d.Architecture != "" {
		spec.NodeSelector[core.LabelArchStable] = d.Architecture
	}
	for _, t := range d.Tolerations {
		spec.Tolerations = append(spec.Tolerations, core.Toleration{Key: t.Key, Value: t.Value, Operator: core.TolerationOperator(t.Operator), Effect: core.TaintEffect(t.Effect)})
	}
	for _, v := range spec.Volumes {
		if v.PersistentVolumeClaim != nil {
			p.claims = append(p.claims, v.PersistentVolumeClaim.ClaimName)
		}
		if v.Ephemeral != nil || v.CSI != nil {
			p.unknownVolume = true
		}
	}
	slices.Sort(p.claims)
	p.claims = slices.Compact(p.claims)
	if len(p.claims) > 8 {
		p.unknownVolume = true
		p.claims = p.claims[:8]
	}
	p.requests = diagnosticRequests(&p.pod)
	maps.Copy(p.requests, overrides)
	out.Requests = capacityAmounts(p.requests, true)
	for _, f := range diagnosticPodFindings(&p.pod) {
		if f.Code != "storage" {
			out.Findings = append(out.Findings, f)
		}
	}
	if spec.NodeName != "" {
		out.Findings = append(out.Findings, diagnosticFinding("fixed-node", "unknown", "The template assigns a node directly.", "Check the template's nodeName before relying on scheduler estimates."))
	}
	return p, nil
}

func (p *placementPlan) controller(ctx context.Context, clients *kube.Clients, ns string, target client.CapacityTarget, out *client.CapacityReport) error {
	if !storageValidName(target.Name) || !historyUID.MatchString(target.UID) || len(target.ResourceVersion) > 128 {
		return kube.E(400, "Choose a workload from the current directory.")
	}
	api, err := clients.AppsV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the workload inventory.")
	}
	var obj meta.Object
	var replicas *int32
	var observed int32
	switch target.Kind {
	case "Deployment":
		v, e := api.Deployments(ns).Get(ctx, target.Name, meta.GetOptions{})
		if e != nil {
			return diagnosticReadError(e, "Could not read the deployment.")
		}
		obj, replicas, observed, p.pod.Spec = v, v.Spec.Replicas, v.Status.Replicas, v.Spec.Template.Spec
		if update := v.Spec.Strategy.RollingUpdate; update != nil {
			p.surge = update.MaxSurge
		}
	case "StatefulSet":
		v, e := api.StatefulSets(ns).Get(ctx, target.Name, meta.GetOptions{})
		if e != nil {
			return diagnosticReadError(e, "Could not read the StatefulSet.")
		}
		obj, replicas, observed, p.pod.Spec = v, v.Spec.Replicas, v.Status.Replicas, v.Spec.Template.Spec
		p.unknownVolume = len(v.Spec.VolumeClaimTemplates) > 0
	case "ReplicaSet":
		v, e := api.ReplicaSets(ns).Get(ctx, target.Name, meta.GetOptions{})
		if e != nil {
			return diagnosticReadError(e, "Could not read the ReplicaSet.")
		}
		obj, replicas, observed, p.pod.Spec = v, v.Spec.Replicas, v.Status.Replicas, v.Spec.Template.Spec
	default:
		return kube.E(400, "Choose a Deployment, ReplicaSet or StatefulSet.")
	}
	if !diagnosticIdentity(obj, ns, target.Name) || string(obj.GetUID()) != target.UID || target.ResourceVersion != "" && obj.GetResourceVersion() != target.ResourceVersion || obj.GetDeletionTimestamp() != nil {
		return kube.E(409, "The workload changed. Reopen it from the directory.")
	}
	if replicas == nil || *replicas < 0 || len(p.pod.Spec.Containers) == 0 {
		return kube.E(502, "The workload template or replica count was unavailable.")
	}
	out.Current = int(*replicas)
	if observed != *replicas {
		out.Findings = append(out.Findings, diagnosticFinding("replicas-changing", "unknown", "Observed replicas differ from the current target.", "Wait for the controller to settle and refresh the estimate."))
	}
	return nil
}

func (p *placementPlan) checkVolumes(ctx context.Context, api coreclient.CoreV1Interface, ns string, cluster bool, out *client.CapacityReport) {
	out.VolumeState = "available"
	if p.unknownVolume {
		out.VolumeState = "unknown"
	}
	for _, name := range p.claims {
		if !storageValidName(name) {
			out.VolumeState = "unknown"
			continue
		}
		claim, err := api.PersistentVolumeClaims(ns).Get(ctx, name, meta.GetOptions{})
		if err != nil {
			out.VolumeState = storageReadState(err, false)
			continue
		}
		if !diagnosticIdentity(claim, ns, name) || claim.Status.Phase != core.ClaimBound || !storageValidName(claim.Spec.VolumeName) || claim.DeletionTimestamp != nil {
			out.VolumeState = "unknown"
			continue
		}
		if !cluster {
			out.VolumeState = "denied"
			continue
		}
		volume, err := api.PersistentVolumes().Get(ctx, claim.Spec.VolumeName, meta.GetOptions{})
		if err != nil {
			out.VolumeState = storageReadState(err, false)
			continue
		}
		ref := volume.Spec.ClaimRef
		if !diagnosticIdentity(volume, "", claim.Spec.VolumeName) || ref == nil || ref.UID != claim.UID || ref.Namespace != ns || ref.Name != name || volume.DeletionTimestamp != nil || volume.Status.Phase != core.VolumeBound {
			out.VolumeState = "unknown"
			continue
		}
		if a := volume.Spec.NodeAffinity; a != nil && a.Required != nil {
			p.volumes = append(p.volumes, a.Required)
		}
		if slices.Contains(claim.Spec.AccessModes, core.ReadWriteOnce) || slices.Contains(claim.Spec.AccessModes, core.ReadWriteOncePod) {
			out.VolumeState = "partial"
		}
	}
}

func (p *placementPlan) checkPolicy(ctx context.Context, api coreclient.CoreV1Interface, ns string, out *client.CapacityReport) {
	quotas := diagnosticRead(ctx, []string{ns}, meta.ListOptions{}, func(scope string, opts meta.ListOptions) ([]core.ResourceQuota, string, error) {
		return policyListQuotas(ctx, api, scope, opts)
	})
	out.QuotaState = quotas.state
	for i := range quotas.items {
		q := &quotas.items[i]
		if q.Spec.ScopeSelector != nil || len(q.Spec.Scopes) > 0 || len(q.Status.Hard) == 0 {
			out.QuotaState = "partial"
			continue
		}
		for key := range q.Spec.Hard {
			if _, exists := q.Status.Hard[key]; !exists {
				out.QuotaState = "partial"
			}
		}
		for _, key := range slices.Sorted(maps.Keys(q.Status.Hard)) {
			var name core.ResourceName
			switch key {
			case core.ResourcePods, "count/pods":
				name = core.ResourcePods
			case core.ResourceCPU, core.ResourceRequestsCPU:
				name = core.ResourceCPU
			case core.ResourceMemory, core.ResourceRequestsMemory:
				name = core.ResourceMemory
			case core.ResourceEphemeralStorage, core.ResourceRequestsEphemeralStorage:
				name = core.ResourceEphemeralStorage
			default:
				if strings.HasPrefix(string(key), "limits.") || strings.HasPrefix(string(key), "requests.") {
					out.QuotaState = "partial"
				}
				continue
			}
			hard, used := q.Status.Hard[key], q.Status.Used[key]
			spec, present := q.Spec.Hard[key]
			amount, known := p.requests[name]
			if _, ok := q.Status.Used[key]; !ok || !known || !present || spec.Cmp(hard) != 0 {
				out.QuotaState = "partial"
				continue
			}
			if out.Additional == 0 {
				continue
			}
			need := amount.DeepCopy()
			need.Mul(int64(out.Additional))
			need.Add(used)
			if need.Cmp(hard) > 0 {
				out.Findings = append(out.Findings, diagnosticFinding("quota", "blocker", "Namespace quota for "+string(key)+" would be exceeded.", "Reduce requests or replicas, or review namespace limits."))
				break
			}
		}
		if hasPlacementBlocker(out.Findings) {
			break
		}
	}
	ranges := diagnosticRead(ctx, []string{ns}, meta.ListOptions{}, func(scope string, opts meta.ListOptions) ([]core.LimitRange, string, error) {
		return policyListRanges(ctx, api, scope, opts)
	})
	out.DefaultsState = ranges.state
	if len(ranges.items) > 0 {
		out.DefaultsState = "partial"
		out.Findings = append(out.Findings, diagnosticFinding("limit-range", "unknown", "LimitRange defaults and per-container limits were not applied.", "Check namespace limits and enter effective per-pod requests."))
	}
}
