package app

import (
	"context"
	"net/netip"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func marketOwned(o meta.Object) bool {
	a := o.GetAnnotations()
	return o.GetDeletionTimestamp() == nil && a["meta.helm.sh/release-name"] == o.GetName() && a["meta.helm.sh/release-namespace"] == o.GetNamespace()
}

// Only NGINX supports an external service. Never infer a browser route from a cluster IP.
func marketAddress(s *core.Service) string {
	if !marketOwned(s) || s.Spec.Type != core.ServiceTypeLoadBalancer || s.Spec.Selector["desk-app"] != s.Name || len(s.Spec.Selector) != 1 || len(s.Spec.Ports) != 1 {
		return ""
	}
	p := s.Spec.Ports[0]
	if p.Name != "http" || p.Port != 80 || p.Protocol != core.ProtocolTCP {
		return ""
	}
	for _, i := range s.Status.LoadBalancer.Ingress {
		host := i.IP
		if host == "" {
			host = i.Hostname
		}
		if ip, e := netip.ParseAddr(host); e == nil {
			if ip.Zone() != "" || !ip.IsGlobalUnicast() {
				continue
			}
			if ip.Is6() {
				host = "[" + host + "]"
			}
		} else if !kube.Name(host) || host == "localhost" {
			continue
		}
		return "http://" + host + "/"
	}
	return ""
}

func marketRuntime(ctx context.Context, c *kube.Clients, ns string, in client.ManagedChange) *client.MarketRuntime {
	out := &client.MarketRuntime{Health: "Unknown", Reason: "Workload details unavailable", MetricsState: "unavailable"}
	a, e := c.AppsV1()
	if e != nil {
		return out
	}
	k, e := c.CoreV1()
	if e != nil {
		return out
	}
	if in.Chart == "nginx" && in.Data["service"] == "LoadBalancer" {
		if svc, e := k.Services(ns).Get(ctx, in.Name, meta.GetOptions{}); e == nil {
			out.Address = marketAddress(svc)
		}
	}
	dep, e := a.Deployments(ns).Get(ctx, in.Name, meta.GetOptions{})
	if e != nil || !marketOwned(dep) {
		return out
	}
	rev := marketRevision(in)
	out.Health = "Starting"
	out.Reason = "Waiting for the requested revision"
	if dep.Spec.Template.Labels["desk-revision"] != rev || dep.Status.ObservedGeneration != dep.Generation {
		return out
	}
	pods, e := k.Pods(ns).List(ctx, meta.ListOptions{LabelSelector: "desk-app=" + in.Name + ",desk-revision=" + rev, Limit: 5})
	if e != nil {
		out.Health = "Unknown"
		out.Reason = "Pod inventory unavailable"
		return out
	}
	if pods.Continue != "" {
		out.Reason = "Waiting for rollout to settle"
		return out
	}
	var pod *core.Pod
	for i := range pods.Items {
		p := &pods.Items[i]
		if p.DeletionTimestamp != nil {
			continue
		}
		if pod != nil {
			out.Reason = "Multiple active pods during rollout"
			return out
		}
		pod = p
	}
	if pod == nil {
		for _, cond := range dep.Status.Conditions {
			if cond.Reason == "ProgressDeadlineExceeded" || cond.Type == "ReplicaFailure" && cond.Status == "True" {
				out.Health = "Degraded"
				out.Reason = cond.Reason
			}
		}
		return out
	}
	ref := meta.GetControllerOf(pod)
	if ref == nil || ref.Kind != "ReplicaSet" || !kube.Name(ref.Name) {
		return out
	}
	rs, e := a.ReplicaSets(ns).Get(ctx, ref.Name, meta.GetOptions{})
	if e != nil || rs.UID != ref.UID || !meta.IsControlledBy(rs, dep) {
		out.Health = "Unknown"
		out.Reason = "Cannot verify pod ownership"
		return out
	}
	out.Pod = pod.Name
	out.PodUID = string(pod.UID)
	out.Node = pod.Spec.NodeName
	out.Reason = string(pod.Status.Phase)
	for _, cond := range pod.Status.Conditions {
		if cond.Type == core.PodScheduled && cond.Status == core.ConditionFalse {
			out.Reason = cond.Reason
			out.Health = "Degraded"
		}
		if cond.Type == core.PodReady && cond.Status == core.ConditionTrue && dep.Status.AvailableReplicas == 1 {
			out.Health = "Healthy"
			out.Reason = ""
		}
	}
	for _, status := range pod.Status.ContainerStatuses {
		if status.Name != in.Chart {
			continue
		}
		n := int(status.RestartCount)
		out.Restarts = &n
		out.Image = status.Image
		if wait := status.State.Waiting; wait != nil {
			out.Reason = wait.Reason
			if wait.Reason != "ContainerCreating" && wait.Reason != "PodInitializing" {
				out.Health = "Degraded"
			}
		}
		if term := status.State.Terminated; term != nil {
			out.Health = "Degraded"
			out.Reason = term.Reason
		}
	}
	sel := historySelection{scope: "pod", namespace: ns, name: pod.Name, uid: string(pod.UID)}
	out.Usage, out.MetricsState = sel.current(ctx, k.RESTClient(), historyTarget{identity: pod}, time.Now())
	return out
}
