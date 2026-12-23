package app

import (
	"context"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// A policy read is optional and never a publication permission or connectivity
// test. Keep errors and incomplete lists distinct from an empty policy set.
func checkWebPolicy(ctx context.Context, k *kube.Clients, ns string, pods []*core.Pod, web *client.ApplicationWebBackend, op client.ApplicationOperation) {
	web.NetworkPolicy, web.PolicyExample, web.PolicySources = "unknown", "", nil
	if len(pods) == 0 || web.TargetPort == nil {
		return
	}
	policies, ok := webPolicies(ctx, k, ns)
	if !ok {
		return
	}
	web.NetworkPolicy, web.PolicyExample = webPolicyStatus(ns, pods, *web.TargetPort, policies)
	if web.NetworkPolicy != "unknown" && web.UID != "" {
		for i := range policies {
			if source := ownedSource(&policies[i], op, web); source != "" {
				web.PolicySources = append(web.PolicySources, source)
			}
		}
		slices.Sort(web.PolicySources)
	}
}

func webPolicies(ctx context.Context, k *kube.Clients, ns string) ([]netv1.NetworkPolicy, bool) {
	network, err := k.NetworkingV1()
	if err != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var policies []netv1.NetworkPolicy
	opts := meta.ListOptions{Limit: 100}
	for page := 0; page < 4; page++ {
		list, err := network.NetworkPolicies(ns).List(ctx, opts)
		if err != nil || len(list.Items) > int(opts.Limit) {
			return nil, false
		}
		policies = append(policies, list.Items...)
		if list.Continue == "" {
			return policies, true
		}
		opts.Continue = list.Continue
	}
	return nil, false
}

func webPolicyStatus(ns string, pods []*core.Pod, target int, policies []netv1.NetworkPolicy) (string, string) {
	// A rule from any selecting policy can allow traffic. Evaluate each
	// endpoint independently so an open replica cannot mask an isolated one.
	type ingress struct {
		example               string
		anySource, someSource bool
	}
	states := make([]ingress, len(pods))
	for i := range policies {
		p := &policies[i]
		if p.Namespace != ns || p.DeletionTimestamp != nil {
			return "unknown", ""
		}
		if len(p.Spec.PolicyTypes) > 0 && !slices.Contains(p.Spec.PolicyTypes, netv1.PolicyTypeIngress) {
			continue
		}
		selector, err := meta.LabelSelectorAsSelector(&p.Spec.PodSelector)
		if err != nil || p.Name == "" {
			return "unknown", ""
		}
		for j, pod := range pods {
			if !selector.Matches(labels.Set(pod.Labels)) {
				continue
			}
			state := &states[j]
			if state.example == "" || p.Name < state.example {
				state.example = p.Name
			}
			for _, rule := range p.Spec.Ingress {
				if len(rule.Ports) > 0 && !slices.ContainsFunc(rule.Ports, func(port netv1.NetworkPolicyPort) bool { return matchesWebPort(pod, target, port) }) {
					continue
				}
				state.someSource = true
				if len(rule.From) == 0 {
					state.anySource = true
				}
			}
		}
	}
	status, example := "unrestricted", ""
	for j, state := range states {
		if pods[j].Namespace != ns || pods[j].Spec.HostNetwork {
			return "unknown", ""
		}
		if state.example == "" || state.anySource {
			continue
		}
		if !state.someSource {
			if status != "noMatchingRule" || state.example < example {
				status, example = "noMatchingRule", state.example
			}
		} else if status == "unrestricted" || status == "restrictedSources" && state.example < example {
			status, example = "restrictedSources", state.example
		}
	}
	return status, example
}

func matchesWebPort(pod *core.Pod, target int, p netv1.NetworkPolicyPort) bool {
	if p.Protocol != nil && *p.Protocol != core.ProtocolTCP {
		return false
	}
	if p.Port == nil {
		return true
	}
	if p.Port.Type == intstr.Int {
		start := int(p.Port.IntVal)
		return start == target || p.EndPort != nil && start <= target && target <= int(*p.EndPort)
	}
	for _, container := range pod.Spec.Containers {
		for _, port := range container.Ports {
			if port.Name == p.Port.StrVal && int(port.ContainerPort) == target && (port.Protocol == "" || port.Protocol == core.ProtocolTCP) {
				return true
			}
		}
	}
	return false
}
