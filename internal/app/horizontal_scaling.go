package app

import (
	"context"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auto "k8s.io/api/autoscaling/v2"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Assemble this from fresh, caller-authorized reads at both review and apply.
// The reviewed target includes the UID and revision that scaleTargetRef lacks.
// metricsState is the server's coverage assessment for the current Pods.
type horizontalScalingEvidence struct {
	namespace    string
	target       client.CapacityTarget
	deployment   *apps.Deployment
	policies     diagnosticList[auto.HorizontalPodAutoscaler]
	metricsState string
	// The metrics collector must include all eligible live Pods for this
	// target, including older ReplicaSets and admission-injected containers.
	pods diagnosticList[core.Pod]
}

func horizontalIdentity(obj meta.Object, namespace, kind string, reviewed client.CapacityTarget) bool {
	return reviewed.Kind == kind && reviewed.Name != "" && diagnosticIdentity(obj, namespace, reviewed.Name) &&
		string(obj.GetUID()) == reviewed.UID && obj.GetResourceVersion() == reviewed.ResourceVersion &&
		obj.GetDeletionTimestamp() == nil
}

// owner returns an observed policy even if its metrics or management model
// make it read-only. Only a complete namespace read can prove absence.
func (e horizontalScalingEvidence) owner() (*auto.HorizontalPodAutoscaler, error) {
	if !kube.Label(e.namespace) || e.deployment == nil || !horizontalIdentity(e.deployment, e.namespace, "Deployment", e.target) {
		return nil, kube.E(409, "The Deployment identity or revision changed. Refresh and review again.")
	}
	return horizontalOwner(e.namespace, e.target.Kind, e.target.Name, e.policies)
}

var horizontalMultiple = kube.E(409, "Multiple autoscalers target this workload. Resolve competing policies first.")

func horizontalOwner(namespace, kind, name string, policies diagnosticList[auto.HorizontalPodAutoscaler]) (*auto.HorizontalPodAutoscaler, error) {
	switch policies.state {
	case "available":
	case "denied":
		return nil, kube.E(403, "Autoscaler access denied. Scaling ownership is unknown.")
	case "partial":
		return nil, kube.E(409, "The autoscaler list is incomplete. Refresh before changing replicas.")
	case "missing":
		return nil, kube.E(409, "The autoscaling/v2 API is missing. Scaling ownership is unknown.")
	case "stale":
		return nil, kube.E(409, "Autoscaler observations are stale. Refresh and review again.")
	default:
		return nil, kube.E(503, "Autoscaler inventory is unavailable. Retry the read before changing replicas.")
	}
	if policies.items == nil || len(policies.items) > diagnosticPages*diagnosticPageSize {
		return nil, kube.E(409, "The autoscaler inventory could not be verified.")
	}
	var owner *auto.HorizontalPodAutoscaler
	var multiple bool
	for i := range policies.items {
		h := &policies.items[i]
		ref := h.Spec.ScaleTargetRef
		if !diagnosticIdentity(h, namespace, "") || ref.Kind == "" || ref.Name == "" {
			return nil, kube.E(409, "The autoscaler inventory contains an unverified target or identity.")
		}
		// client-go discovery registers both the canonical and lowercase Kind.
		if ref.Name != name || (ref.Kind != kind && ref.Kind != strings.ToLower(kind)) {
			continue
		}
		if ref.APIVersion != apps.SchemeGroupVersion.String() {
			// An unrelated custom resource can also be called Deployment.
			// Ambiguous or legacy built-in references must block a change.
			gv, err := schema.ParseGroupVersion(ref.APIVersion)
			if err != nil || gv.Version == "" || gv.Group == "" || gv.Group == apps.GroupName || gv.Group == "extensions" {
				return nil, kube.E(409, "Cannot resolve an autoscaler target version. Check the workload reference.")
			}
			continue
		}
		if owner != nil {
			multiple = true
		}
		owner = h
	}
	if multiple {
		return nil, horizontalMultiple
	}
	return owner, nil
}

// The manual Scale and Git proposal paths separately enforce their own
// source-of-truth checks. Both must defer to any existing autoscaler.
func (e horizontalScalingEvidence) checkReplicaChange() error {
	return requireManualReplicas(e.owner())
}

func requireManualReplicas(owner *auto.HorizontalPodAutoscaler, err error) error {
	if err != nil {
		return err
	}
	if owner != nil {
		return kube.E(409, "An autoscaler owns these replicas. Review the scaling policy first.")
	}
	return nil
}

// A nil reviewed policy means create. A nil proposal means remove the
// reviewed policy without changing replicas, even during a metrics outage.
func (e horizontalScalingEvidence) checkCPUPolicy(reviewed *client.CapacityTarget, proposed *auto.HorizontalPodAutoscalerSpec) error {
	current, err := e.owner()
	if err != nil {
		return err
	}
	if len(e.deployment.OwnerReferences) != 0 || externallyManaged(e.deployment.ObjectMeta) || k3sManaged(e.deployment.ObjectMeta) {
		return kube.E(409, "This Deployment has an external owner. Change its scaling policy at the source.")
	}
	if reviewed == nil {
		if proposed == nil {
			return kube.E(400, "Choose a CPU policy to create.")
		}
		for _, h := range e.policies.items {
			if h.Name == e.target.Name && current == nil {
				return kube.E(409, "An unrelated autoscaler already uses this Deployment name. Review it at the source.")
			}
		}
		if current != nil {
			return kube.E(409, "An autoscaler already targets this Deployment. Review the current policy.")
		}
	} else {
		if current == nil || !horizontalIdentity(current, e.namespace, "HorizontalPodAutoscaler", *reviewed) {
			return kube.E(409, "The autoscaler identity or revision changed. Review the current policy.")
		}
		if len(current.OwnerReferences) != 0 || externallyManaged(current.ObjectMeta) || k3sManaged(current.ObjectMeta) {
			return kube.E(409, "This autoscaler has an external owner. Change it at the source.")
		}
		if current.Spec.ScaleTargetRef.Kind != "Deployment" {
			return kube.E(409, "This autoscaler uses a noncanonical Deployment reference. Review it at the source.")
		}
		if len(current.Finalizers) > 0 {
			return kube.E(409, "This autoscaler has finalizers. Review its controller before making a change.")
		}
		if !simpleCPUScaling(&current.Spec) {
			return kube.E(409, "Only a single CPU utilization policy with default behavior can be changed here.")
		}
		if proposed == nil {
			return nil
		}
	}
	if proposed.ScaleTargetRef != (auto.CrossVersionObjectReference{APIVersion: apps.SchemeGroupVersion.String(), Kind: "Deployment", Name: e.target.Name}) {
		return kube.E(400, "The autoscaler must target the reviewed apps/v1 Deployment.")
	}
	if !simpleCPUScaling(proposed) {
		return kube.E(400, "Choose positive CPU utilization and 1–1000 replicas with the minimum no greater than the maximum.")
	}
	if err := checkHorizontalRequests(&e.deployment.Spec.Template.Spec); err != nil {
		return err
	}
	if e.pods.state == "denied" {
		return kube.E(403, "Pod access denied. Cannot verify CPU requests.")
	}
	if e.pods.state != "available" || len(e.pods.items) == 0 || len(e.pods.items) > diagnosticPages*diagnosticPageSize {
		return kube.E(409, "Check running Pod coverage before enabling autoscaling.")
	}
	for i := range e.pods.items {
		pod := &e.pods.items[i]
		if !diagnosticIdentity(pod, e.namespace, "") || pod.DeletionTimestamp != nil || pod.Status.Phase != core.PodRunning {
			return kube.E(409, "Pod identity or state changed. Refresh and review again.")
		}
		if err := checkHorizontalRequests(&pod.Spec); err != nil {
			return err
		}
	}
	switch e.metricsState {
	case "available":
		return nil
	case "denied":
		return kube.E(403, "Pod CPU metrics access denied. Check permissions before enabling autoscaling.")
	case "stale":
		return kube.E(409, "Pod CPU metrics are stale. Wait for a new sample and review again.")
	case "partial":
		return kube.E(409, "Pod CPU metrics are incomplete. Check coverage for every running container.")
	default:
		return kube.E(503, "Pod CPU metrics are unavailable. Check Metrics Server and retry.")
	}
}

func checkHorizontalRequests(pod *core.PodSpec) error {
	if len(pod.Containers) == 0 {
		return kube.E(409, "The Pod specification has no regular containers.")
	}
	for i := range pod.Containers {
		if pod.Containers[i].Resources.Requests.Cpu().Sign() <= 0 {
			return kube.E(409, "Set a positive CPU request on every regular container before enabling autoscaling.")
		}
	}
	for i := range pod.InitContainers {
		c := &pod.InitContainers[i]
		if c.RestartPolicy != nil && *c.RestartPolicy == core.ContainerRestartPolicyAlways && c.Resources.Requests.Cpu().Sign() <= 0 {
			return kube.E(409, "Set a positive CPU request on every restartable init container before enabling autoscaling.")
		}
	}
	return nil
}

func simpleCPUScaling(spec *auto.HorizontalPodAutoscalerSpec) bool {
	maximum := int(spec.MaxReplicas)
	if spec.MinReplicas == nil || *spec.MinReplicas < 1 || *spec.MinReplicas > spec.MaxReplicas || !validReplicas(&maximum) || spec.Behavior != nil || len(spec.Metrics) != 1 {
		return false
	}
	m := spec.Metrics[0]
	if m.Type != auto.ResourceMetricSourceType || m.Resource == nil || m.Resource.Name != core.ResourceCPU || m.ContainerResource != nil || m.External != nil || m.Object != nil || m.Pods != nil {
		return false
	}
	target := m.Resource.Target
	return target.Type == auto.UtilizationMetricType && target.AverageUtilization != nil && *target.AverageUtilization > 0 && target.AverageValue == nil && target.Value == nil
}

func checkHorizontalReplicaChange(ctx context.Context, clients *kube.Clients, deployment *apps.Deployment) error {
	if deployment == nil {
		return kube.E(409, "Verify the Deployment identity before changing replicas.")
	}
	evidence := horizontalScalingEvidence{
		namespace: deployment.Namespace, target: horizontalTarget("Deployment", deployment), deployment: deployment,
		policies: horizontalInventory(ctx, clients, deployment.Namespace),
	}
	return evidence.checkReplicaChange()
}

func horizontalTarget(kind string, obj meta.Object) client.CapacityTarget {
	return client.CapacityTarget{Kind: kind, Name: obj.GetName(), UID: string(obj.GetUID()), ResourceVersion: obj.GetResourceVersion()}
}

func horizontalInventory(ctx context.Context, clients *kube.Clients, ns string) diagnosticList[auto.HorizontalPodAutoscaler] {
	if err := clients.CheckList(ctx, kube.AutoscalerResource, "HorizontalPodAutoscaler"); err != nil {
		return diagnosticList[auto.HorizontalPodAutoscaler]{state: storageReadState(err, false)}
	}
	return diagnosticRead(ctx, []string{ns}, meta.ListOptions{}, func(ns string, options meta.ListOptions) ([]auto.HorizontalPodAutoscaler, string, error) {
		res := kube.PageResource{GroupVersionResource: kube.AutoscalerResource, Kind: "HorizontalPodAutoscaler"}
		type autoscalerRow struct {
			kube.ItemType                `json:",inline"`
			auto.HorizontalPodAutoscaler `json:",inline"`
		}
		page, err := kube.ReadResourcePage[autoscalerRow](ctx, clients, res, ns, kube.PageQuery{Continue: options.Continue, Limit: options.Limit})
		if err != nil {
			return nil, "", err
		}
		items := make([]auto.HorizontalPodAutoscaler, len(page.Items))
		for i := range page.Items {
			row := &page.Items[i]
			if !row.ItemType.Matches(res) {
				return nil, "", kube.E(502, "Unexpected autoscaler inventory.")
			}
			items[i] = row.HorizontalPodAutoscaler
			items[i].TypeMeta = row.ItemType.Meta()
		}
		return items, page.Continue, nil
	})
}

func (q workloadRequest) manualScaleAllowed(o meta.Object) error {
	m := meta.ObjectMeta{Labels: o.GetLabels(), Annotations: o.GetAnnotations(), ManagedFields: o.GetManagedFields(), DeletionTimestamp: o.GetDeletionTimestamp()}
	if externallyManaged(m) || k3sManaged(m) || len(o.GetOwnerReferences()) != 0 {
		return kube.E(409, "This workload has an external owner. Change its replicas at the source.")
	}
	return requireManualReplicas(horizontalOwner(q.ns, q.typ.kind, q.name, horizontalInventory(q.ctx, q.clients, q.ns)))
}
