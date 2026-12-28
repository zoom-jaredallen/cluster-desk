package app

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	podresource "k8s.io/component-helpers/resource"
)

func checkAdvicePolicy(ctx context.Context, k *kube.Clients, access diagnosticAccess, before, after *apps.Deployment) (*advicePlacement, []string) {
	blockers := []string{}
	api, err := k.CoreV1()
	if err != nil {
		return nil, []string{"The namespace policy and placement inventories could not be opened."}
	}
	var work sync.WaitGroup
	var controllerReasons, policyReasons, placementReasons []string
	var placement *advicePlacement
	work.Go(func() { controllerReasons = adviceControllers(ctx, k, api, before, after) })
	surge := adviceSurge(before)
	if surge < 0 {
		blockers = append(blockers, "The Deployment rollout strategy or surge is unsupported.")
	} else {
		work.Go(func() { policyReasons = adviceNamespacePolicy(ctx, api, before, after, surge) })
		work.Go(func() { placement, placementReasons = checkAdvicePlacement(ctx, k, api, access, before, after, surge) })
	}
	work.Wait()
	return placement, slices.Concat(blockers, controllerReasons, policyReasons, placementReasons)
}

func adviceControllers(ctx context.Context, k *kube.Clients, api coreclient.CoreV1Interface, before, after *apps.Deployment) []string {
	out := []string{}
	inventory := horizontalInventory(ctx, k, before.Namespace)
	hpa, err := horizontalOwner(before.Namespace, "Deployment", before.Name, inventory)
	switch {
	case err != nil:
		out = append(out, "HPA ownership could not be established ("+inventory.state+").")
	case hpa != nil:
		old := diagnosticRequests(&core.Pod{Spec: before.Spec.Template.Spec})[core.ResourceCPU]
		next := diagnosticRequests(&core.Pod{Spec: after.Spec.Template.Spec})[core.ResourceCPU]
		out = append(out, "HorizontalPodAutoscaler "+hpa.Name+" targets this Deployment. A CPU utilization metric uses requests as its denominator, which would move from "+old.String()+" to "+next.String()+" per Pod. Review the policy with its owner.")
	}
	if reason := adviceVPA(ctx, k, api, before); reason != "" {
		out = append(out, reason)
	}
	return out
}

func adviceVPA(ctx context.Context, k *kube.Clients, api coreclient.CoreV1Interface, d *apps.Deployment) string {
	gvr := schema.GroupVersionResource{Group: "autoscaling.k8s.io", Version: "v1", Resource: "verticalpodautoscalers"}
	bad := "VerticalPodAutoscaler ownership could not be established."
	raw, err := api.RESTClient().Get().AbsPath("/apis/" + gvr.Group).DoRaw(ctx)
	if storageReadState(err, false) == "missing" {
		return ""
	}
	var group meta.APIGroup
	if err != nil || json.Unmarshal(raw, &group) != nil || group.Kind != "APIGroup" || group.Name != gvr.Group ||
		!slices.ContainsFunc(group.Versions, func(v meta.GroupVersionForDiscovery) bool {
			return v.GroupVersion == gvr.GroupVersion().String() && v.Version == gvr.Version
		}) {
		return bad
	}
	raw, err = api.RESTClient().Get().AbsPath("/apis/" + gvr.GroupVersion().String()).DoRaw(ctx)
	var resources meta.APIResourceList
	if err != nil || json.Unmarshal(raw, &resources) != nil || resources.Kind != "APIResourceList" || resources.GroupVersion != gvr.GroupVersion().String() {
		return bad
	}
	if !slices.ContainsFunc(resources.APIResources, func(r meta.APIResource) bool {
		return r.Name == gvr.Resource && r.Namespaced && r.Kind == "VerticalPodAutoscaler" && slices.Contains(r.Verbs, "list")
	}) {
		return bad
	}
	var list u.UnstructuredList
	if err := k.ListPage(ctx, gvr, d.Namespace, "", 100, &list); err != nil ||
		list.GetAPIVersion() != gvr.GroupVersion().String() || list.GetKind() != "VerticalPodAutoscalerList" ||
		list.Items == nil || len(list.Items) > 100 || list.GetContinue() != "" {
		return bad
	}
	for i := range list.Items {
		item := &list.Items[i]
		if !diagnosticIdentity(item, d.Namespace, "") {
			return bad
		}
		kind, _, _ := u.NestedString(item.Object, "spec", "targetRef", "kind")
		name, _, _ := u.NestedString(item.Object, "spec", "targetRef", "name")
		if kind == "" || name == "" {
			return bad
		}
		if kind == "Deployment" && name == d.Name {
			return "VerticalPodAutoscaler " + item.GetName() + " targets this Deployment. Change its policy with its owner."
		}
	}
	return ""
}

func adviceSurge(d *apps.Deployment) int {
	if d.Spec.Strategy.Type == apps.RecreateDeploymentStrategyType {
		return 0
	}
	strategy := d.Spec.Strategy.RollingUpdate
	if d.Spec.Strategy.Type != apps.RollingUpdateDeploymentStrategyType || strategy == nil || strategy.MaxSurge == nil {
		return -1
	}
	surge, err := intstr.GetScaledValueFromIntOrPercent(strategy.MaxSurge, int(*d.Spec.Replicas), true)
	if err != nil || surge < 0 || surge > adviceMaxPods {
		return -1
	}
	return surge
}

func adviceNamespacePolicy(ctx context.Context, api coreclient.CoreV1Interface, before, after *apps.Deployment, surge int) []string {
	ns := before.Namespace
	quotas, ranges := diagnosticList[core.ResourceQuota]{}, diagnosticList[core.LimitRange]{}
	var work sync.WaitGroup
	work.Go(func() {
		quotas = diagnosticRead(ctx, []string{ns}, meta.ListOptions{}, func(ns string, opts meta.ListOptions) ([]core.ResourceQuota, string, error) {
			return policyListQuotas(ctx, api, ns, opts)
		})
	})
	work.Go(func() {
		ranges = diagnosticRead(ctx, []string{ns}, meta.ListOptions{}, func(ns string, opts meta.ListOptions) ([]core.LimitRange, string, error) {
			return policyListRanges(ctx, api, ns, opts)
		})
	})
	work.Wait()
	out := []string{}
	if quotas.state != "available" {
		out = append(out, "ResourceQuota coverage is "+quotas.state+".")
	}
	if ranges.state != "available" {
		out = append(out, "LimitRange coverage is "+ranges.state+".")
	}
	for _, q := range quotas.items {
		if reason := adviceQuota(q, before, after, surge); reason != "" {
			out = append(out, reason)
		}
	}
	for _, l := range ranges.items {
		if reason := adviceLimits(l, after); reason != "" {
			out = append(out, reason)
		}
	}
	return out
}

func adviceQuota(q core.ResourceQuota, before, after *apps.Deployment, surge int) string {
	unavailable := "ResourceQuota " + q.Name + " does not have comparable scope, usage and limits."
	if q.DeletionTimestamp != nil || len(q.Spec.Scopes) > 0 || q.Spec.ScopeSelector != nil || len(q.Spec.Hard) == 0 || !maps.EqualFunc(q.Spec.Hard, q.Status.Hard, func(a, b resource.Quantity) bool { return a.Cmp(b) == 0 }) {
		return unavailable
	}
	pod := func(d *apps.Deployment) *core.Pod { return &core.Pod{Spec: d.Spec.Template.Spec} }
	beforeReq, afterReq := diagnosticRequests(pod(before)), diagnosticRequests(pod(after))
	opts := podresource.PodResourcesOptions{}
	beforeLimit, afterLimit := podresource.PodLimits(pod(before), opts), podresource.PodLimits(pod(after), opts)
	for _, key := range slices.Sorted(maps.Keys(q.Spec.Hard)) {
		var previous, proposed resource.Quantity
		switch key {
		case "count/replicasets.apps":
			// A changed Pod template needs a new revision even at zero surge.
			used, ok := q.Status.Used[key]
			hard := q.Spec.Hard[key]
			if !ok || used.Sign() < 0 || hard.Sign() < 0 {
				return unavailable
			}
			if used.Cmp(hard) >= 0 {
				return "Namespace quota " + q.Name + " has no room for a new revision (" + string(key) + ")."
			}
			continue
		case "count/pods":
			previous, proposed = beforeReq[core.ResourcePods], afterReq[core.ResourcePods]
		case core.ResourceCPU, core.ResourceMemory, core.ResourceEphemeralStorage, core.ResourcePods:
			previous, proposed = beforeReq[key], afterReq[key]
		default:
			name, request := strings.CutPrefix(string(key), "requests.")
			if request {
				previous, proposed = beforeReq[core.ResourceName(name)], afterReq[core.ResourceName(name)]
			} else if name, limit := strings.CutPrefix(string(key), "limits."); limit {
				previous, proposed = beforeLimit[core.ResourceName(name)], afterLimit[core.ResourceName(name)]
			} else {
				continue
			}
		}
		used, ok := q.Status.Used[key]
		hard := q.Spec.Hard[key]
		if !ok || used.Sign() < 0 || hard.Sign() < 0 {
			return unavailable
		}
		delta := proposed.DeepCopy()
		delta.Sub(previous)
		need := proposed.DeepCopy()
		need.Mul(int64(surge))
		if delta.Sign() > 0 {
			delta.Mul(int64(*after.Spec.Replicas))
			need.Add(delta)
		}
		if need.Sign() > 0 {
			used = used.DeepCopy()
			used.Add(need)
			if used.Cmp(hard) > 0 {
				return "Namespace quota " + q.Name + " would exceed " + string(key) + " during the projected rollout."
			}
		}
	}
	return ""
}

func adviceLimits(l core.LimitRange, d *apps.Deployment) string {
	p := &core.Pod{Spec: d.Spec.Template.Spec}
	for _, rule := range l.Spec.Limits {
		reason := "LimitRange " + l.Name + " would change defaults or reject the projected Pod resources."
		switch rule.Type {
		case core.LimitTypePersistentVolumeClaim:
			continue
		case core.LimitTypePod:
			if !adviceLimitRule(rule, diagnosticRequests(p), podresource.PodLimits(p, podresource.PodResourcesOptions{})) {
				return reason
			}
		case core.LimitTypeContainer:
			for _, c := range slices.Concat(p.Spec.Containers, p.Spec.InitContainers) {
				if !adviceLimitRule(rule, c.Resources.Requests, c.Resources.Limits) {
					return reason
				}
			}
		default:
			return reason
		}
	}
	return ""
}

func adviceLimitRule(rule core.LimitRangeItem, requests, limits core.ResourceList) bool {
	for key := range rule.Default {
		if _, ok := limits[key]; !ok {
			return false
		}
	}
	for key := range rule.DefaultRequest {
		if _, ok := requests[key]; !ok {
			return false
		}
	}
	for key, minimum := range rule.Min {
		req, hasRequest := requests[key]
		lim, hasLimit := limits[key]
		if !hasRequest || req.Cmp(minimum) < 0 || hasLimit && lim.Cmp(minimum) < 0 {
			return false
		}
	}
	for key, maximum := range rule.Max {
		req, hasRequest := requests[key]
		lim, hasLimit := limits[key]
		if !hasLimit || lim.Cmp(maximum) > 0 || hasRequest && req.Cmp(maximum) > 0 {
			return false
		}
	}
	for key, maximum := range rule.MaxLimitRequestRatio {
		req := requests[key]
		lim := limits[key]
		if req.Sign() <= 0 || lim.Sign() <= 0 || lim.AsApproximateFloat64()/req.AsApproximateFloat64() > maximum.AsApproximateFloat64() {
			return false
		}
	}
	return true
}

func checkAdvicePlacement(ctx context.Context, k *kube.Clients, api coreclient.CoreV1Interface, access diagnosticAccess, before, after *apps.Deployment, surge int) (*advicePlacement, []string) {
	out := &advicePlacement{Replicas: int(*before.Spec.Replicas), Surge: surge, State: "unknown"}
	if access.coverage != "cluster" {
		return out, []string{"Cluster-wide placement coverage is required for direct changes."}
	}
	spec := &after.Spec.Template.Spec
	plan := placementPlan{pod: core.Pod{Spec: *spec}, unknownVolume: false}
	for _, v := range spec.Volumes {
		if v.PersistentVolumeClaim != nil {
			plan.claims = append(plan.claims, v.PersistentVolumeClaim.ClaimName)
		}
		if v.Ephemeral != nil || v.CSI != nil {
			plan.unknownVolume = true
		}
	}
	if spec.NodeName != "" || len(plan.claims) > adviceMaxClaims || slices.ContainsFunc(diagnosticPodFindings(&plan.pod), func(f client.OperationFinding) bool { return f.Code != "storage" }) {
		return out, []string{"The scheduling estimator cannot verify all constraints in this Pod template."}
	}
	volume := client.CapacityReport{}
	var work sync.WaitGroup
	var nodes diagnosticList[core.Node]
	var demands diagnosticList[capacityPodDemand]
	var pods []*core.Pod
	var podState string
	work.Go(func() { nodes = diagnosticNodeList(ctx, api) })
	work.Go(func() {
		demands = assignedPodPages(ctx, api, diagnosticAccess{coverage: "cluster", scopes: []string{""}}, capacityDemand)
	})
	work.Go(func() { plan.checkVolumes(ctx, api, before.Namespace, true, &volume) })
	work.Go(func() { pods, podState = advicePods(ctx, k, before) })
	work.Wait()
	if nodes.state != "available" || demands.state != "available" || podState != "available" || volume.VolumeState != "available" ||
		len(nodes.items) == 0 || len(nodes.items) > 100 {
		return out, []string{"Node, Pod or volume evidence is incomplete. Direct changes require a complete scheduling estimate."}
	}
	remove := map[string]bool{}
	for _, p := range pods {
		remove[string(p.UID)] = true
	}
	without := make([]capacityPodDemand, 0, len(demands.items))
	seen := map[string]bool{}
	for _, p := range demands.items {
		if seen[p.uid] {
			return out, []string{"The placement inventory contained duplicate Pod identities."}
		}
		seen[p.uid] = true
		if !remove[p.uid] {
			without = append(without, p)
		}
	}
	for podUID := range remove {
		if !seen[podUID] {
			return out, []string{"A current replica was missing from the assigned Pod inventory."}
		}
	}
	knownNodes := map[string]bool{}
	for _, n := range nodes.items {
		if knownNodes[n.Name] {
			return out, []string{"The placement inventory contained duplicate node identities."}
		}
		knownNodes[n.Name] = true
	}
	for _, demand := range demands.items {
		if !knownNodes[demand.node] {
			return out, []string{"An assigned Pod node was missing from the capacity inventory."}
		}
	}
	slices.SortFunc(nodes.items, func(a, b core.Node) int { return strings.Compare(a.Name, b.Name) })
	plan.requests = diagnosticRequests(&core.Pod{Spec: before.Spec.Template.Spec})
	out.CurrentFit = adviceFit(&plan, nodes.items, without, out.Replicas)
	plan.requests = diagnosticRequests(&plan.pod)
	out.ProposedFit = adviceFit(&plan, nodes.items, without, out.Replicas)
	out.SurgeFit = adviceFit(&plan, nodes.items, demands.items, surge)
	out.State = "estimated"
	if out.ProposedFit < out.Replicas || out.SurgeFit < out.Surge {
		out.State = "blocked"
		return out, []string{"The scheduling estimate could not place enough proposed replicas and surge Pods."}
	}
	return out, []string{}
}

func adviceFit(plan *placementPlan, nodes []core.Node, demands []capacityPodDemand, needed int) int {
	if needed == 0 {
		return 0
	}
	result := client.CapacityReport{Additional: needed}
	used, _ := capacityUsage(demands, &result)
	for i := range nodes {
		node := &nodes[i]
		if used[node.Name] == nil {
			used[node.Name] = core.ResourceList{}
		}
		plan.place(node, used[node.Name], true, &client.CapacityNode{}, &result)
		if result.Placed == needed {
			break
		}
	}
	return result.Placed
}
