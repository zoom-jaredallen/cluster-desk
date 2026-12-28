package app

import (
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func (q *stackRequest) binding(key string, obj meta.Object, name string) error {
	if !diagnosticIdentity(obj, q.ns, name) || obj.GetDeletionTimestamp() != nil || len(obj.GetOwnerReferences()) != 0 {
		return kube.E(409, "A destination reference could not be verified as an independent, active object.")
	}
	if old := q.run.Bindings[key]; old != "" && old != string(obj.GetUID()) {
		return kube.E(409, "A destination reference was replaced. Review the original storage or configuration before continuing.")
	}
	q.run.Bindings[key] = string(obj.GetUID())
	q.observeObject(obj)
	return nil
}

func (q *stackRequest) references() error {
	// Keep the apiserver response local and project only identity and key
	// presence. Secret bodies are never returned or written to the journal.
	secrets := map[string]*core.Secret{}
	configs := map[string]*core.ConfigMap{}
	secret := func(name, key string) error {
		v, ok := secrets[name]
		if !ok {
			if err := q.permit("", "secrets", "get", name); err != nil {
				return err
			}
			var err error
			v, err = q.core.Secrets(q.ns).Get(q.ctx, name, meta.GetOptions{})
			if err != nil {
				return stackUpstream(err, "Cannot verify the selected Secret reference.")
			}
			if err := q.binding("secret/"+name, v, name); err != nil {
				return err
			}
			secrets[name] = v
		}
		if key == "" {
			switch v.Type {
			case core.SecretTypeDockerConfigJson:
				key = core.DockerConfigJsonKey
			case core.SecretTypeDockercfg:
				key = core.DockerConfigKey
			default:
				return kube.E(422, "Select a valid existing pull Secret.")
			}
		}
		if _, ok := v.Data[key]; !ok || v.Type == core.SecretTypeServiceAccountToken {
			return kube.E(422, "Select an existing eligible Secret key.")
		}
		return nil
	}
	for _, c := range q.run.Draft.Components {
		d := c.Deployment
		if d.PullSecret != "" {
			if err := secret(d.PullSecret, ""); err != nil {
				return err
			}
		}
		for _, r := range d.Environment {
			if r.Kind == "Secret" {
				if err := secret(r.Source, r.Key); err != nil {
					return err
				}
				continue
			}
			v, ok := configs[r.Source]
			if !ok {
				if err := q.permit("", "configmaps", "get", r.Source); err != nil {
					return err
				}
				var err error
				v, err = q.core.ConfigMaps(q.ns).Get(q.ctx, r.Source, meta.GetOptions{})
				if err != nil {
					return stackUpstream(err, "Cannot verify the selected ConfigMap reference.")
				}
				if err := q.binding("config/"+r.Source, v, r.Source); err != nil {
					return err
				}
				configs[r.Source] = v
			}
			if _, ok := v.Data[r.Key]; !ok {
				return kube.E(422, "Select a key in an existing ConfigMap.")
			}
		}
	}
	classes := map[string]bool{}
	exclusive := map[string]bool{}
	for i := range q.run.Steps {
		step := &q.run.Steps[i]
		if step.Kind != "PersistentVolumeClaim" {
			continue
		}
		if desired := q.objects.claims[step.ComponentId]; desired != nil {
			if step.Submitted {
				live, err := q.readStep(step, true)
				if err != nil {
					return err
				}
				if live != nil {
					if err := q.binding("claim/"+step.Name, live, step.Name); err != nil {
						return err
					}
					exclusive[step.Name] = true
				}
			}
			name := q.run.Bindings["default-class/"+step.Name]
			if desired.Spec.StorageClassName != nil {
				name = *desired.Spec.StorageClassName
			}
			if name != "" && !classes[name] {
				if err := q.storageClass(name); err != nil {
					return err
				}
				classes[name] = true
			}
			continue
		}
		if err := q.permit("", "persistentvolumeclaims", "get", step.Name); err != nil {
			return err
		}
		v, err := q.core.PersistentVolumeClaims(q.ns).Get(q.ctx, step.Name, meta.GetOptions{})
		if err != nil {
			return stackUpstream(err, "Cannot verify the selected existing claim.")
		}
		if err := q.binding("claim/"+step.Name, v, step.Name); err != nil {
			return err
		}
		rwx := slices.Contains(v.Spec.AccessModes, core.ReadWriteMany)
		rox := slices.Contains(v.Spec.AccessModes, core.ReadOnlyMany)
		rwo := slices.Contains(v.Spec.AccessModes, core.ReadWriteOnce) || slices.Contains(v.Spec.AccessModes, core.ReadWriteOncePod)
		if v.Status.Phase != core.ClaimBound || v.Spec.VolumeName == "" || v.Spec.VolumeMode != nil && *v.Spec.VolumeMode != core.PersistentVolumeFilesystem ||
			externallyManaged(v.ObjectMeta) || k3sManaged(v.ObjectMeta) {
			return kube.E(409, "Choose a bound, independently managed filesystem claim.")
		}
		use := 0
		allReadOnly := true
		for _, c := range q.run.Draft.Components {
			for _, m := range c.Deployment.Mounts {
				if m.Claim != step.ComponentId {
					continue
				}
				use += c.Deployment.Replicas
				allReadOnly = allReadOnly && m.ReadOnly
				if !rwx && (!rox || !m.ReadOnly) && !rwo {
					return kube.E(409, "The selected claim has incompatible access modes.")
				}
			}
		}
		if !rwx && !(rox && allReadOnly) {
			if use > 1 {
				return kube.E(409, "Multiple replicas or components require shared claim access.")
			}
			exclusive[step.Name] = true
		}
	}
	if len(exclusive) > 0 {
		return q.exclusiveConsumers(exclusive)
	}
	return nil
}

func (q *stackRequest) storageClass(name string) error {
	allowed, err := q.clients.Review(q.ctx, auth.ResourceAttributes{Group: "storage.k8s.io", Version: "v1", Resource: "storageclasses", Verb: "get", Name: name})
	if err != nil {
		return stackUpstream(err, "Cannot check StorageClass visibility.")
	}
	if !allowed {
		return kube.E(403, "Kubernetes denied access to the selected StorageClass.")
	}
	classes, err := kube.Storage(q.stackEngine.s.Cluster.Base, q.h)
	if err != nil {
		return err
	}
	sc, err := classes.StorageClasses().Get(q.ctx, name, meta.GetOptions{})
	if err != nil {
		return stackUpstream(err, "Cannot read the selected StorageClass.")
	}
	if !diagnosticIdentity(sc, "", name) || sc.DeletionTimestamp != nil {
		return stackConflict()
	}
	key := "class/" + name
	if prior := q.run.Bindings[key]; prior != "" && prior != string(sc.UID) {
		return stackConflict()
	}
	q.run.Bindings[key] = string(sc.UID)
	q.observeObject(sc)
	return nil
}

func (q *stackRequest) stackQuota() error {
	if err := q.permit("", "resourcequotas", "list", ""); err != nil {
		return err
	}
	quotas, err := q.core.ResourceQuotas(q.ns).List(q.ctx, meta.ListOptions{Limit: 100})
	if err != nil {
		return stackUpstream(err, "Cannot verify aggregate namespace quota.")
	}
	if quotas.Continue != "" {
		return kube.E(409, "Namespace quota evidence is incomplete.")
	}
	demand := core.ResourceList{}
	add := func(key core.ResourceName, amount resource.Quantity) {
		prev := demand[key]
		prev.Add(amount)
		demand[key] = prev
	}
	count := func(key core.ResourceName, n int64) { add(key, *resource.NewQuantity(n, resource.DecimalSI)) }
	for _, step := range q.run.Steps {
		if q.run.Action == "update" {
			if step.Kind != "Deployment" || step.ComponentId != q.run.UpdatedComponent || q.objects.deployments[step.ComponentId].Spec.Strategy.Type == "Recreate" {
				continue
			}
		} else if step.UID != "" {
			continue
		}
		switch step.Kind {
		case "Deployment":
			dep := q.objects.deployments[step.ComponentId]
			replicas := int64(desiredPrivateReplicas(dep))
			if q.run.Action == "update" {
				// Default RollingUpdate may schedule 25% additional Pods,
				// rounded up. The previous replicas are already in quota used.
				replicas = (replicas + 3) / 4
			} else {
				count("count/deployments.apps", 1)
			}
			count("count/replicasets.apps", 1)
			count(core.ResourcePods, replicas)
			count("count/pods", replicas)
			res := dep.Spec.Template.Spec.Containers[0].Resources
			for _, row := range []struct {
				key, field core.ResourceName
				from       core.ResourceList
			}{
				{core.ResourceCPU, core.ResourceCPU, res.Requests}, {core.ResourceMemory, core.ResourceMemory, res.Requests},
				{core.ResourceRequestsCPU, core.ResourceCPU, res.Requests}, {core.ResourceRequestsMemory, core.ResourceMemory, res.Requests},
				{core.ResourceLimitsCPU, core.ResourceCPU, res.Limits}, {core.ResourceLimitsMemory, core.ResourceMemory, res.Limits},
			} {
				value := row.from[row.field].DeepCopy()
				value.Mul(replicas)
				add(row.key, value)
			}
		case "Service":
			count(core.ResourceServices, 1)
			count("count/services", 1)
		case "PersistentVolumeClaim":
			if claim := q.objects.claims[step.ComponentId]; claim != nil {
				count(core.ResourcePersistentVolumeClaims, 1)
				count("count/persistentvolumeclaims", 1)
				add(core.ResourceRequestsStorage, *claim.Spec.Resources.Requests.Storage())
				class := q.run.Bindings["default-class/"+step.Name]
				if claim.Spec.StorageClassName != nil {
					class = *claim.Spec.StorageClassName
				}
				if class != "" {
					count(core.ResourceName(class+".storageclass.storage.k8s.io/persistentvolumeclaims"), 1)
					add(core.ResourceName(class+".storageclass.storage.k8s.io/requests.storage"), *claim.Spec.Resources.Requests.Storage())
				}
			}
		}
	}
	for i := range quotas.Items {
		quota := &quotas.Items[i]
		if !diagnosticIdentity(quota, q.ns, "") {
			return stackConflict()
		}
		q.observeObject(quota)
		if len(quota.Spec.Scopes) > 0 || quota.Spec.ScopeSelector != nil {
			q.warnings = append(q.warnings, "Scoped quota may affect subsequent Pod admission. Check the rollout.")
			continue
		}
		for name, hard := range quota.Spec.Hard {
			amount, relevant := demand[name]
			if !relevant {
				continue
			}
			used, known := quota.Status.Used[name]
			limit, reported := quota.Status.Hard[name]
			used = used.DeepCopy()
			used.Add(amount)
			if !known || !reported || limit.Cmp(hard) != 0 || used.Cmp(hard) > 0 || amount.IsZero() && strings.HasPrefix(string(name), "limits.") {
				return kube.E(409, "Aggregate stack demand exceeds quota or usage is incomplete. Check storage, requests, limits and temporary replicas.")
			}
		}
	}
	// Preview and enforcement use the same aggregate, including the
	// extra replicas needed before a rolling replacement can finish.
	if pods := demand.Pods().Value(); pods > 0 {
		amounts := capacityAmounts(demand, true)
		noun := " Pods"
		if pods == 1 {
			noun = " Pod"
		}
		prefix := " Pending requests cover "
		if q.run.Action == "update" {
			prefix = " Temporary rollout requests cover "
		}
		q.demand = prefix + amounts["pods"] + noun + ", " + amounts["cpu"] + " CPU and " + amounts["memory"] + " memory."
		if len(quotas.Items) == 0 {
			q.demand += " No namespace quota was found."
		} else {
			q.demand += " Unscoped namespace quotas were checked."
		}
		q.demand += " Scheduling still depends on worker capacity."
	}
	return nil
}

// The optional Flux API may own resources without a tracking label.
func (q *stackRequest) stackOwnership() error {
	if q.run.Action != "update" && q.run.Action != "retire" {
		return nil
	}
	var targets []string
	for _, step := range q.run.Steps {
		if !step.Submitted || step.Kind == "PersistentVolumeClaim" || q.run.Action == "update" && step.ComponentId != q.run.UpdatedComponent {
			continue
		}
		group, _ := stackStepGVR(step.Kind)
		targets = append(targets, q.ns+"_"+step.Name+"_"+group+"_"+step.Kind)
	}
	if len(targets) == 0 {
		return nil
	}
	return verifyNoFluxInventory(q.ctx, q.clients, q.core, targets...)
}

func (q *stackRequest) verifyDiscovery() error {
	for _, component := range q.run.Draft.Components {
		svc := q.objects.services[component.Id]
		if svc == nil {
			continue
		}
		if err := q.permit("discovery.k8s.io", "endpointslices", "list", ""); err != nil {
			return err
		}
		_, err := q.endpoints(svc)
		return err
	}
	return nil
}

// Explicit PVC and configuration references must have an independent
// lifetime before deleting their consumers with foreground propagation.
func (q *stackRequest) verifyRetention() error {
	for _, step := range q.run.Steps {
		if step.Kind != "PersistentVolumeClaim" {
			continue
		}
		if step.Submitted && q.objects.claims[step.ComponentId] != nil {
			obj, err := q.readStep(&step, true)
			if err != nil {
				return err
			}
			if obj != nil {
				if err := q.binding("claim/"+step.Name, obj, step.Name); err != nil {
					return err
				}
			}
			continue
		}
		if q.run.Bindings["claim/"+step.Name] == "" {
			continue
		}
		if err := q.permit("", "persistentvolumeclaims", "get", step.Name); err != nil {
			return err
		}
		claim, err := q.core.PersistentVolumeClaims(q.ns).Get(q.ctx, step.Name, meta.GetOptions{})
		if err != nil {
			return stackUpstream(err, "Cannot verify retention of the selected claim.")
		}
		if err := q.binding("claim/"+step.Name, claim, step.Name); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	retain := func(kind, name string) error {
		key := kind + "/" + name
		if seen[key] || q.run.Bindings[key] == "" {
			return nil
		}
		seen[key] = true
		var obj meta.Object
		var err error
		if kind == "secret" {
			if err := q.permit("", "secrets", "get", name); err != nil {
				return err
			}
			obj, err = q.core.Secrets(q.ns).Get(q.ctx, name, meta.GetOptions{})
		} else {
			if err := q.permit("", "configmaps", "get", name); err != nil {
				return err
			}
			obj, err = q.core.ConfigMaps(q.ns).Get(q.ctx, name, meta.GetOptions{})
		}
		if err != nil {
			return stackUpstream(err, "Cannot verify retention of the selected key reference.")
		}
		return q.binding(key, obj, name)
	}
	for _, c := range q.run.Draft.Components {
		if err := retain("secret", c.Deployment.PullSecret); err != nil {
			return err
		}
		for _, ref := range c.Deployment.Environment {
			kind := "config"
			if ref.Kind == "Secret" {
				kind = "secret"
			}
			if err := retain(kind, ref.Source); err != nil {
				return err
			}
		}
	}
	return nil
}

func (q *stackRequest) exclusiveConsumers(claims map[string]bool) error {
	if err := q.permit("", "pods", "list", ""); err != nil {
		return err
	}
	var conflict error
	replicasets := map[string]*apps.ReplicaSet{}
	deployments := map[string]*apps.Deployment{}
	err := scopedPages(q.ctx, q.ns, func(options meta.ListOptions) ([]core.Pod, string, error) {
		page, err := q.core.Pods(q.ns).List(q.ctx, options)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(p *core.Pod) {
		if conflict != nil || p.Status.Phase == core.PodFailed || p.Status.Phase == core.PodSucceeded {
			return
		}
		for _, v := range p.Spec.Volumes {
			if ref := v.PersistentVolumeClaim; ref != nil && claims[ref.ClaimName] {
				if err := q.stackPodConsumer(p, ref.ClaimName, replicasets, deployments); err != nil {
					conflict = err
					return
				}
			}
		}
	})
	if err != nil {
		return stackUpstream(err, "Cannot verify exclusive claim consumers.")
	}
	return conflict
}

func (q *stackRequest) stackPodConsumer(pod *core.Pod, claim string, replicasets map[string]*apps.ReplicaSet, deployments map[string]*apps.Deployment) error {
	busy := kube.E(409, "An existing Pod already uses the exclusive claim. Choose independent storage or verify the current consumer.")
	ref := meta.GetControllerOf(pod)
	if !diagnosticIdentity(pod, q.ns, "") || ref == nil || ref.APIVersion != "apps/v1" || ref.Kind != "ReplicaSet" || ref.UID == "" || !kube.Name(ref.Name) {
		return busy
	}
	rs := replicasets[ref.Name]
	if rs == nil {
		if err := q.permit("apps", "replicasets", "get", ref.Name); err != nil {
			return err
		}
		var err error
		rs, err = q.replicaSets.Get(q.ctx, ref.Name, meta.GetOptions{})
		if err != nil {
			return stackUpstream(err, "Cannot verify the existing storage consumer's ReplicaSet.")
		}
		if !diagnosticIdentity(rs, q.ns, ref.Name) {
			return busy
		}
		replicasets[ref.Name] = rs
	}
	if !lbAppsOwner(pod, "ReplicaSet", rs) {
		return busy
	}
	owner := meta.GetControllerOf(rs)
	if owner == nil || owner.APIVersion != "apps/v1" || owner.Kind != "Deployment" || owner.UID == "" || !kube.Name(owner.Name) {
		return busy
	}
	dep := deployments[owner.Name]
	if dep == nil {
		for i := range q.run.Steps {
			step := &q.run.Steps[i]
			if step.Kind != "Deployment" || !step.Submitted || step.Name != owner.Name ||
				!slices.ContainsFunc(q.objects.deployments[step.ComponentId].Spec.Template.Spec.Volumes, func(v core.Volume) bool {
					return v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == claim
				}) {
				continue
			}
			actual, err := q.readStep(step, true)
			if err != nil {
				return err
			}
			dep, _ = actual.(*apps.Deployment)
			if dep == nil {
				return busy
			}
			deployments[owner.Name] = dep
			break
		}
	}
	if dep == nil || !lbAppsOwner(rs, "Deployment", dep) ||
		!slices.ContainsFunc(dep.Spec.Template.Spec.Volumes, func(v core.Volume) bool {
			return v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == claim
		}) {
		return busy
	}
	return nil
}
