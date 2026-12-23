package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func (o *privateObservation) checkEndpoints(ctx context.Context) (bool, error) {
	rec, ns, api := o.rec, o.rec.Scope.Namespace, o.api
	services, deployment, stateful := o.services, o.deployment, o.stateful
	var expected *core.Pod
	if stateful != nil {
		pod, err := api.Pods(ns).Get(ctx, stateful.Name+"-0", meta.GetOptions{})
		if err != nil {
			if applicationDiscoveryFailure(err).State == a.Missing {
				return false, nil
			}
			return false, kube.SDKError(err)
		}
		want, _, valid := a.StatefulClaims(stateful)
		if !valid || pod.UID == "" || pod.DeletionTimestamp != nil || !meta.IsControlledBy(pod, stateful) || !matchesPrivateExecution(want, pod.Spec) || pod.Labels["controller-revision-hash"] != stateful.Status.CurrentRevision {
			return o.drift("Pod/" + pod.Name)
		}
		expected = pod
	}
	endpoints, err := o.k.DiscoveryV1()
	if err != nil {
		return false, err
	}
	if len(services) == 2 {
		if stateful == nil || expected == nil {
			return o.drift("Service")
		}
		if services[0].Name == stateful.Spec.ServiceName {
			services[0], services[1] = services[1], services[0]
		}
		if services[1].Name != stateful.Spec.ServiceName || services[1].Spec.ClusterIP != "None" || services[0].Spec.ClusterIP == "None" || services[0].Spec.PublishNotReadyAddresses {
			return o.drift("Service")
		}
		if !slices.ContainsFunc(expected.Status.Conditions, func(c core.PodCondition) bool { return c.Type == core.PodReady && c.Status == core.ConditionTrue }) {
			return false, nil
		}
	}
	for index, service := range services {
		list, err := endpoints.EndpointSlices(ns).List(ctx, meta.ListOptions{LabelSelector: "kubernetes.io/service-name=" + service.Name, Limit: 50})
		if err != nil {
			return false, kube.SDKError(err)
		}
		if list.Continue != "" {
			return false, kube.E(503, "Endpoint inventory incomplete")
		}
		hasReady := false
		verifiedPods := map[string]*core.Pod{}
		for i := range list.Items {
			set := &list.Items[i]
			if len(services) == 2 && !meta.IsControlledBy(set, service) {
				return o.drift("Service/" + service.Name)
			}
			if !meta.IsControlledBy(set, service) || set.DeletionTimestamp != nil {
				continue
			}
			for _, ep := range set.Endpoints {
				if ep.Conditions.Ready == nil || !*ep.Conditions.Ready || len(ep.Addresses) == 0 {
					continue
				}
				if len(services) == 2 && (ep.Conditions.Terminating != nil && *ep.Conditions.Terminating || !matchesPodAddresses(ep.Addresses, expected)) {
					return o.drift("Service/" + service.Name)
				}
				if expected != nil && !matchesStatefulPod(ep.TargetRef, expected) {
					return o.drift("Service/" + service.Name)
				}

				if deployment != nil {
					if ok, err := o.checkDeploymentEndpoint(ctx, ep, verifiedPods, service.Name); !ok || err != nil {
						return false, err
					}
				}
				hasReady = true
			}
		}
		if !hasReady || deployment != nil && len(verifiedPods) != int(desiredPrivateReplicas(deployment)) {
			rec.updateProgress("readiness", time.Now())
			return false, nil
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
	return true, nil
}

func (o *privateObservation) checkDeploymentEndpoint(ctx context.Context, ep discovery.Endpoint, verifiedPods map[string]*core.Pod, name string) (bool, error) {
	ns, deployment := o.rec.Scope.Namespace, o.deployment
	ref := ep.TargetRef
	if ref == nil || ref.Kind != "Pod" || ref.Namespace != ns || ref.UID == "" || !kube.Name(ref.Name) {
		return o.drift("Service/" + name)
	}
	uid := string(ref.UID)
	if verifiedPods[uid] == nil {
		if len(verifiedPods) >= int(desiredPrivateReplicas(deployment)) {
			return o.drift("Service/" + name)
		}
		pod, e := o.api.Pods(ns).Get(ctx, ref.Name, meta.GetOptions{})
		if e != nil {
			return false, kube.SDKError(e)
		}
		rs := meta.GetControllerOf(pod)
		if !matchesPrivateExecution(deployment.Spec.Template.Spec, pod.Spec) || pod.UID != ref.UID || pod.DeletionTimestamp != nil || rs == nil || rs.Kind != "ReplicaSet" || rs.APIVersion != "apps/v1" || !kube.Name(rs.Name) {
			return o.drift("Service/" + name)
		}
		replica := o.owners[rs.Name]
		if o.owners == nil {
			live, e := o.workloads.ReplicaSets(ns).Get(ctx, rs.Name, meta.GetOptions{})
			if e != nil {
				return false, kube.SDKError(e)
			}
			replica = live.ObjectMeta
		}
		if rs.UID == "" || replica.UID != rs.UID || replica.Name != rs.Name || replica.Namespace != ns || replica.DeletionTimestamp != nil || !meta.IsControlledBy(&replica, deployment) {
			return o.drift("Service/" + name)
		}
		verifiedPods[uid] = pod
	}
	pod := verifiedPods[uid]
	if pod.Name != ref.Name || desiredPrivateReplicas(deployment) > 1 && (ep.Conditions.Terminating != nil && *ep.Conditions.Terminating || !matchesPodAddresses(ep.Addresses, pod)) {
		return o.drift("Service/" + name)
	}
	return true, nil
}

func (o *privateObservation) recordAccess() {
	rec, services := o.rec, o.services
	service := services[0]
	rec.Progress = installationProgress{}
	rec.Operation.State = "endpointsReady"
	rec.observedService = privateServiceName(*rec, service)
	if rec.observedService != "" {
		rec.observedBackend = observedWebBackend(service, o.deployment, o.stateful)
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
}
