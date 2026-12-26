package app

import (
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Derive bindings from the verified Pod template, including on a resumed step.
// Only persist the UID digest. Revision changes between review and apply also
// invalidate the review without retaining configuration or Secret values.
func (q *imageRequest) references() error {
	var ids []types.UID
	p := q.dep.Spec.Template.Spec
	if len(p.Containers) != 1 {
		return imageConflict()
	}
	record := func(m meta.Object, name string) error {
		if !storageIdentity(m, q.ns, name) || m.GetDeletionTimestamp() != nil {
			return imageConflict()
		}
		// An owner may itself belong to this Deployment (for example a
		// ReplicaSet or Pod). Do not claim safe retention without a proven
		// independent lifetime. Never follow arbitrary controller references.
		if len(m.GetOwnerReferences()) > 0 && (q.in.Action == "delete" || q.in.Action == "withdraw") {
			return kube.E(409, "A referenced claim, Secret or ConfigMap has a Kubernetes owner. Verify its lifecycle before removing this resource.")
		}
		for _, owner := range m.GetOwnerReferences() {
			if owner.UID == q.dep.UID && q.dep.UID != "" || q.service != nil && owner.UID == q.service.UID {
				return kube.E(409, "Referenced storage or configuration is owned by this workload or Service. Review its owner before continuing.")
			}
		}
		ids = append(ids, m.GetUID())
		q.observe(m)
		return nil
	}
	invalid := kube.E(409, "Check the namespace, type and keys of the selected configuration and pull references.")
	secret := func(name, key string) error {
		if err := q.authorize("", "secrets", "get", name); err != nil {
			return err
		}
		v, err := q.api.Secrets(q.ns).Get(q.ctx, name, meta.GetOptions{})
		if err != nil {
			return diagnosticReadError(err, "Cannot verify the selected Secret.")
		}
		if key == "" {
			switch v.Type {
			case core.SecretTypeDockerConfigJson:
				key = core.DockerConfigJsonKey
			case core.SecretTypeDockercfg:
				key = core.DockerConfigKey
			default:
				return invalid
			}
		} else if v.Type == core.SecretTypeServiceAccountToken {
			return invalid
		}
		if _, ok := v.Data[key]; !ok {
			return invalid
		}
		return record(v, name)
	}
	for _, ref := range p.ImagePullSecrets {
		if err := secret(ref.Name, ""); err != nil {
			return err
		}
	}
	for _, env := range p.Containers[0].Env {
		if env.ValueFrom == nil {
			return invalid
		}
		if ref := env.ValueFrom.SecretKeyRef; ref != nil {
			if err := secret(ref.Name, ref.Key); err != nil {
				return err
			}
			continue
		}
		ref := env.ValueFrom.ConfigMapKeyRef
		if ref == nil {
			return invalid
		}
		v, err := q.api.ConfigMaps(q.ns).Get(q.ctx, ref.Name, meta.GetOptions{})
		if err != nil {
			return diagnosticReadError(err, "Cannot verify the selected ConfigMap.")
		}
		if _, ok := v.Data[ref.Key]; !ok {
			return invalid
		}
		if err = record(v, ref.Name); err != nil {
			return err
		}
	}
	for _, volume := range p.Volumes {
		binding := volume.PersistentVolumeClaim
		if binding == nil {
			return imageConflict()
		}
		v, err := q.api.PersistentVolumeClaims(q.ns).Get(q.ctx, binding.ClaimName, meta.GetOptions{})
		if err != nil {
			return diagnosticReadError(err, "Cannot verify the selected claim.")
		}
		if err = record(v, binding.ClaimName); err != nil {
			return err
		}
		if q.in.Action == "delete" || q.in.Action == "withdraw" {
			// A running Deployment can be removed even if its storage
			// is no longer schedulable. Identity and ownership still apply.
			continue
		}
		modes := v.Spec.AccessModes
		shared := slices.Contains(modes, core.ReadWriteMany) || binding.ReadOnly && slices.Contains(modes, core.ReadOnlyMany)
		single := slices.Contains(modes, core.ReadWriteOnce) || slices.Contains(modes, core.ReadWriteOncePod)
		if v.Status.Phase != core.ClaimBound || v.Spec.VolumeName == "" || v.Spec.VolumeMode != nil && *v.Spec.VolumeMode != core.PersistentVolumeFilesystem ||
			!shared && (!single || desiredPrivateReplicas(q.dep) > 1) {
			return kube.E(409, "Select a bound filesystem claim with compatible access. Multiple replicas need shared access.")
		}
		if q.dep.UID != "" {
			// Only the initial placement can conflict with a pre-existing consumer.
			continue
		}
		if slices.Contains(modes, core.ReadWriteOncePod) {
			if q.exclusive == nil {
				q.exclusive = map[string]bool{}
			}
			q.exclusive[v.Name] = true
		}
		if q.clusterScope {
			if err := q.volumeTopology(v); err != nil {
				return err
			}
		}
	}
	digest := sgDigest(ids)
	if q.record.References != "" && q.record.References != digest {
		return imageConflict()
	}
	q.record.References = digest
	return nil
}

func (q *imageRequest) volumeTopology(claim *core.PersistentVolumeClaim) error {
	name := claim.Spec.VolumeName
	if !storageValidName(name) {
		return imageConflict()
	}
	pv, err := q.api.PersistentVolumes().Get(q.ctx, name, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "Cannot verify the claim's bound volume.")
	}
	ref := pv.Spec.ClaimRef
	if !diagnosticIdentity(pv, "", name) || pv.DeletionTimestamp != nil || pv.Status.Phase != core.VolumeBound ||
		ref == nil || ref.Namespace != q.ns || ref.Name != claim.Name || ref.UID != claim.UID {
		return imageConflict()
	}
	q.observe(pv)
	if a := pv.Spec.NodeAffinity; a != nil && a.Required != nil {
		q.volumes = append(q.volumes, a.Required)
	}
	return nil
}

// Use the same static predicates as capacity preview. Dynamic utilization,
// resource competition and actual placement remain the scheduler's decision.
func (q *imageRequest) placement() error {
	if !q.clusterScope {
		q.out.Warnings = append(q.out.Warnings, "Namespace access cannot verify node placement or volume topology. Check scheduling after deployment.")
		return nil
	}
	pod := core.Pod{Spec: q.dep.Spec.Template.Spec}
	plan := placementPlan{pod: pod, requests: pod.Spec.Containers[0].Resources.Requests, volumes: q.volumes}
	compatible := false
	err := scopedPages(q.ctx, "", func(opts meta.ListOptions) ([]core.Node, string, error) {
		page, err := q.api.Nodes().List(q.ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(node *core.Node) {
		if compatible || node.DeletionTimestamp != nil || !diagnosticIdentity(node, "", node.Name) {
			return
		}
		var row client.CapacityNode
		plan.place(node, nil, false, &row, &client.CapacityReport{})
		compatible = len(row.Findings) == 0
	})
	if err != nil {
		return diagnosticReadError(err, "Cannot verify node placement and storage topology.")
	}
	if !compatible {
		return kube.E(409, "No ready node matches the requested architecture, worker placement, taints, resources and volume topology.")
	}
	return nil
}

func (q *imageRequest) quota() error {
	pod := core.Pod{Spec: q.dep.Spec.Template.Spec}
	replicas := int64(desiredPrivateReplicas(q.dep))
	requests := pod.Spec.Containers[0].Resources.Requests
	limits := pod.Spec.Containers[0].Resources.Limits
	demand := core.ResourceList{
		core.ResourceCPU: requests[core.ResourceCPU], core.ResourceRequestsCPU: requests[core.ResourceCPU],
		core.ResourceMemory: requests[core.ResourceMemory], core.ResourceRequestsMemory: requests[core.ResourceMemory],
		core.ResourceLimitsCPU: limits[core.ResourceCPU], core.ResourceLimitsMemory: limits[core.ResourceMemory],
		core.ResourcePods: resource.MustParse("1"), "count/pods": resource.MustParse("1"),
	}
	for k, v := range demand {
		v = v.DeepCopy()
		v.Mul(replicas)
		demand[k] = v
	}
	demand["count/deployments.apps"] = resource.MustParse("1")
	demand["count/replicasets.apps"] = resource.MustParse("1")
	if q.record.ServicePort != 0 {
		demand[core.ResourceServices] = resource.MustParse("1")
		demand["count/services"] = resource.MustParse("1")
	}
	partial, blocked := false, false
	err := scopedPages(q.ctx, q.ns, func(opts meta.ListOptions) ([]core.ResourceQuota, string, error) {
		return policyListQuotas(q.ctx, q.api, q.ns, opts)
	}, func(v *core.ResourceQuota) {
		q.observe(v)
		if len(v.Spec.Scopes) > 0 || v.Spec.ScopeSelector != nil {
			partial = true
			return
		}
		for key, hard := range v.Spec.Hard {
			amount, relevant := demand[key]
			if !relevant {
				continue
			}
			used, ok := v.Status.Used[key]
			observed, known := v.Status.Hard[key]
			if !ok || !known || observed.Cmp(hard) != 0 || amount.IsZero() {
				blocked = true
				continue
			}
			used.Add(amount)
			if used.Cmp(hard) > 0 {
				blocked = true
			}
		}
	})
	if err != nil {
		return diagnosticReadError(err, "Cannot verify namespace quota.")
	}
	if blocked {
		return kube.E(409, "Namespace quota is exceeded or incomplete. Check usage, requests, limits and replica count.")
	}
	err = scopedPages(q.ctx, q.ns, func(opts meta.ListOptions) ([]core.LimitRange, string, error) {
		return policyListRanges(q.ctx, q.api, q.ns, opts)
	}, func(v *core.LimitRange) {
		q.observe(v)
		for _, item := range v.Spec.Limits {
			if item.Type != core.LimitTypeContainer && item.Type != core.LimitTypePod {
				continue
			}
			for key, min := range item.Min {
				if value := requests[key]; value.Cmp(min) < 0 {
					blocked = true
				}
			}
			for key, max := range item.Max {
				if value := limits[key]; value.Cmp(max) > 0 {
					blocked = true
				}
			}
			partial = true
		}
	})
	if err != nil {
		return diagnosticReadError(err, "Cannot verify namespace limits.")
	}
	if blocked {
		return kube.E(409, "Requests or limits are outside the namespace LimitRange.")
	}
	if partial {
		q.out.Warnings = append(q.out.Warnings, "Scoped quota or LimitRange policies may affect Pod admission. Verify the rollout.")
	}
	return nil
}

type imagePodEvidence struct {
	revision string
	ready    bool
	ips      []string
}

// Supply the shared Service inventory with Pod owners and keep just enough
// status from the same list to validate every published endpoint address.
func (q *imageRequest) listPods() ([]meta.ObjectMeta, error) {
	q.pods = map[types.UID]imagePodEvidence{}
	var pods []meta.ObjectMeta
	err := scopedPages(q.ctx, q.ns, func(opts meta.ListOptions) ([]core.Pod, string, error) {
		page, err := q.api.Pods(q.ns).List(q.ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(p *core.Pod) {
		if p.Status.Phase == core.PodFailed || p.Status.Phase == core.PodSucceeded {
			return
		}
		if len(q.exclusive) > 0 {
			for _, volume := range p.Spec.Volumes {
				if ref := volume.PersistentVolumeClaim; ref != nil && q.exclusive[ref.ClaimName] {
					q.claimBusy = true
				}
			}
		}
		pods = append(pods, meta.ObjectMeta{Name: p.Name, Namespace: p.Namespace, UID: p.UID, Labels: p.Labels, OwnerReferences: p.OwnerReferences, DeletionTimestamp: p.DeletionTimestamp})
		if p.Labels[imageSelector] != q.dep.Spec.Template.Labels[imageSelector] {
			return
		}
		info := imagePodEvidence{revision: p.ResourceVersion}
		if p.Status.PodIP != "" {
			info.ips = append(info.ips, p.Status.PodIP)
		}
		for _, ip := range p.Status.PodIPs {
			if ip.IP != "" {
				info.ips = append(info.ips, ip.IP)
			}
		}
		info.ready = len(info.ips) > 0 && storageIdentity(p, q.ns, "") && p.DeletionTimestamp == nil && p.Status.Phase == core.PodRunning && slices.ContainsFunc(p.Status.Conditions, func(c core.PodCondition) bool { return c.Type == core.PodReady && c.Status == core.ConditionTrue })
		q.pods[p.UID] = info
	})
	return pods, err
}

func (q *imageRequest) endpoints(members []lbMember) (int, error) {
	by, err := lbSlices(q.ctx, q.clients, q.ns, []string{q.name})
	if err != nil {
		return 0, diagnosticReadError(err, "Cannot verify private endpoints.")
	}
	wanted := map[types.UID]string{}
	for _, member := range members {
		wanted[member.PodUID] = member.Pod
	}
	seen := map[types.UID]bool{}
	for _, slice := range by[q.ns+"/"+q.name] {
		owner := meta.GetControllerOf(&slice)
		if q.service == nil || owner == nil || owner.Kind != "Service" || owner.APIVersion != "v1" || owner.Name != q.name || owner.UID != q.service.UID || !storageIdentity(&slice, q.ns, "") || slice.DeletionTimestamp != nil {
			return 0, imageConflict()
		}
		if len(slice.Endpoints) > 0 && (len(slice.Ports) != 1 || slice.Ports[0].Port == nil || int(*slice.Ports[0].Port) != q.record.TargetPort || slice.Ports[0].Protocol == nil || *slice.Ports[0].Protocol != core.ProtocolTCP) {
			return 0, imageConflict()
		}
		for _, ep := range slice.Endpoints {
			ref := ep.TargetRef
			if ref == nil || ref.Kind != "Pod" || ref.Namespace != q.ns || ref.Name == "" || ref.UID == "" || wanted[ref.UID] != ref.Name {
				return 0, imageConflict()
			}
			pod := q.pods[ref.UID]
			for _, ip := range ep.Addresses {
				if !slices.Contains(pod.ips, ip) {
					return 0, imageConflict()
				}
			}
			if pod.ready && ep.Conditions.Ready != nil && *ep.Conditions.Ready && (ep.Conditions.Terminating == nil || !*ep.Conditions.Terminating) && len(ep.Addresses) > 0 {
				seen[ref.UID] = true
			}
		}
	}
	return len(seen), nil
}
