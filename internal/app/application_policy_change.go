package app

import (
	"context"
	"crypto/hmac"
	"maps"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
)

const accessSource = "clusterdesk.local/access-source"

// A single peer combines both selectors (AND). Never accept raw selectors,
// namespace names or pod ports from a browser.
func accessPeer(source string) (netv1.NetworkPolicyPeer, string, error) {
	var peer netv1.NetworkPolicyPeer
	if source == "traefik" {
		peer.NamespaceSelector = &meta.LabelSelector{MatchLabels: map[string]string{"kubernetes.io/metadata.name": "kube-system"}}
		peer.PodSelector = &meta.LabelSelector{MatchLabels: map[string]string{"app.kubernetes.io/name": "traefik", "app.kubernetes.io/instance": "traefik-kube-system"}}
		return peer, source, nil
	}
	ip, err := netip.ParseAddr(source)
	if err != nil {
		prefix, e := netip.ParsePrefix(source)
		if e == nil && prefix.IsSingleIP() {
			ip = prefix.Addr()
		}
	}
	if !ip.IsGlobalUnicast() || ip.Is4In6() || ip.Zone() != "" {
		return peer, "", kube.E(422, "Enter one client or forwarding IP address.")
	}
	cidr := netip.PrefixFrom(ip, ip.BitLen()).String()
	peer.IPBlock = &netv1.IPBlock{CIDR: cidr}
	return peer, cidr, nil
}

// Verify the K3s preset against live participants. Deletion remains possible
// after the controller is uninstalled.
func controllerMembers(ctx context.Context, k *kube.Clients, peer netv1.NetworkPolicyPeer) ([]string, error) {
	if peer.PodSelector == nil {
		return nil, nil
	}
	unavailable := kube.E(409, "Couldn’t verify the K3s Traefik controller. Check its class, pods and read permissions.")
	n, err := k.NetworkingV1()
	if err != nil {
		return nil, unavailable
	}
	class, err := n.IngressClasses().Get(ctx, "traefik", meta.GetOptions{})
	if err != nil || class.Spec.Controller != "traefik.io/ingress-controller" || class.UID == "" || class.DeletionTimestamp != nil {
		return nil, unavailable
	}
	c, err := k.CoreV1()
	if err != nil {
		return nil, unavailable
	}
	pods, err := c.Pods("kube-system").List(ctx, meta.ListOptions{LabelSelector: labels.Set(peer.PodSelector.MatchLabels).String(), Limit: 64})
	if err != nil || pods.Continue != "" || len(pods.Items) == 0 {
		return nil, unavailable
	}
	members := []string{string(class.UID)}
	for i := range pods.Items {
		p := &pods.Items[i]
		if p.Namespace != "kube-system" || p.Spec.HostNetwork || p.UID == "" || p.DeletionTimestamp != nil || !slices.ContainsFunc(p.Status.Conditions, func(c core.PodCondition) bool { return c.Type == core.PodReady && c.Status == core.ConditionTrue }) {
			return nil, unavailable
		}
		members = append(members, string(p.UID))
	}
	slices.Sort(members)
	return members, nil
}

func accessPolicy(op client.ApplicationOperation, web *client.ApplicationWebBackend, selector map[string]string, source string, peer netv1.NetworkPolicyPeer) netv1.NetworkPolicy {
	port, protocol := intstr.FromInt(*web.TargetPort), core.ProtocolTCP
	return netv1.NetworkPolicy{
		TypeMeta: meta.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "NetworkPolicy"},
		ObjectMeta: meta.ObjectMeta{
			Namespace: op.Namespace, Name: "cd-access-" + sgDigest([]string{op.Id, source})[:20],
			Labels:          map[string]string{serviceManager: "clusterdesk", operationMarker: op.Id},
			Annotations:     map[string]string{accessSource: source, accessRelease: op.Name},
			OwnerReferences: []meta.OwnerReference{{APIVersion: "apps/v1", Kind: web.Kind, Name: web.Name, UID: types.UID(web.UID)}},
		},
		Spec: netv1.NetworkPolicySpec{
			PodSelector: meta.LabelSelector{MatchLabels: selector}, PolicyTypes: []netv1.PolicyType{netv1.PolicyTypeIngress},
			Ingress: []netv1.NetworkPolicyIngressRule{{From: []netv1.NetworkPolicyPeer{peer}, Ports: []netv1.NetworkPolicyPort{{Protocol: &protocol, Port: &port}}}},
		},
	}
}

func sameAccessPolicy(got, want *netv1.NetworkPolicy) bool {
	return got != nil && got.Namespace == want.Namespace && got.Name == want.Name && !externallyManaged(got.ObjectMeta) &&
		len(got.Finalizers) == 0 && maps.Equal(got.Labels, want.Labels) && maps.Equal(got.Annotations, want.Annotations) &&
		reflect.DeepEqual(got.OwnerReferences, want.OwnerReferences) && reflect.DeepEqual(got.Spec, want.Spec)
}

func ownedSource(p *netv1.NetworkPolicy, op client.ApplicationOperation, web *client.ApplicationWebBackend) string {
	if p.Labels[operationMarker] != op.Id || p.UID == "" || p.ResourceVersion == "" || len(p.Spec.PodSelector.MatchLabels) == 0 {
		return ""
	}
	peer, source, err := accessPeer(p.Annotations[accessSource])
	if err != nil {
		return ""
	}
	want := accessPolicy(op, web, p.Spec.PodSelector.MatchLabels, source, peer)
	if !sameAccessPolicy(p, &want) {
		return ""
	}
	return source
}

type appAccessPlan struct {
	policy netv1.NetworkPolicy
	review client.ApplicationPolicyReview
	pre    *meta.Preconditions
}

func (e *installationEngine) appAccessPlan(r *http.Request, h *http.Client, k *kube.Clients, in client.ApplicationPolicyChange, expires int) (appAccessPlan, error) {
	var plan appAccessPlan
	scope, err := e.scope(r, k)
	if err != nil {
		return plan, err
	}
	peer, source, err := accessPeer(in.Source)
	if err != nil {
		return plan, err
	}
	rec, pinned, err := e.server.liveAccessRecord(r, k, scope, r.PathValue("id"))
	if err != nil {
		return plan, err
	}
	web := rec.observedBackend
	if rec.Operation.State != "endpointsReady" || web == nil || web.TargetPort == nil || !lbWorkloadKind(web.Kind) ||
		in.ServiceUID == "" || web.ServiceUID != in.ServiceUID || web.UID != in.UID || web.Version != in.Version || in.Version == "" ||
		pinned["Service/"+rec.observedService] != in.ServiceUID || pinned[web.Kind+"/"+web.Name] != in.UID {
		return plan, accessChanged
	}
	ctx := r.Context()
	inv, err := e.server.lbInventoryFor(ctx, h, scope.Namespace, web.Kind)
	if err != nil {
		return plan, err
	}
	b := inv.accessBinding(web.Kind, web.Name, rec.Operation.Name)
	if b.target.Reason != "" || b.target.UID != in.UID || b.target.Version != in.Version || len(b.members) == 0 || len(b.members) != len(rec.observedPods) {
		return plan, accessChanged
	}
	policies, ok := webPolicies(ctx, k, scope.Namespace)
	if !ok {
		return plan, kube.E(409, "Couldn’t verify all NetworkPolicies. Check list permissions and retry.")
	}
	plan.policy = accessPolicy(rec.Operation, web, b.selector, source, peer)
	revisions := map[string]string{}
	for i := range policies {
		p := &policies[i]
		if p.UID == "" || p.ResourceVersion == "" || revisions[p.Name] != "" {
			return plan, accessChanged
		}
		revisions[p.Name] = string(p.UID) + "/" + p.ResourceVersion
		if p.Name == plan.policy.Name {
			if in.Action != "delete" || !sameAccessPolicy(p, &plan.policy) {
				return plan, kube.E(409, "A rule already exists or its ownership changed. Reopen access setup.")
			}
			// Copy before removing the item from the slice for the isolation check.
			uid, version := p.UID, p.ResourceVersion
			plan.pre = &meta.Preconditions{UID: &uid, ResourceVersion: &version}
		}
	}
	var controllers []string
	if in.Action == "delete" {
		if plan.pre == nil {
			return plan, accessChanged
		}
		policies = slices.DeleteFunc(policies, func(p netv1.NetworkPolicy) bool { return p.Name == plan.policy.Name })
	} else {
		controllers, err = controllerMembers(ctx, k, peer)
		if err != nil {
			return plan, err
		}
	}
	// The first ingress policy isolates a pod. Removing the last one opens
	// it. Never make either change as a side effect of an access exception.
	for _, pod := range rec.observedPods {
		if !slices.ContainsFunc(b.members, func(member string) bool { return strings.HasPrefix(member, pod.Name+" / "+string(pod.UID)+" / ") }) || pod.DeletionTimestamp != nil {
			return plan, accessChanged
		}
		status, _ := webPolicyStatus(scope.Namespace, []*core.Pod{pod}, *web.TargetPort, policies)
		if status != "restrictedSources" && status != "noMatchingRule" {
			return plan, kube.E(409, "Every backend pod must already have a separate ingress restriction. Review its policies first.")
		}
	}
	plan.review = client.ApplicationPolicyReview{Name: plan.policy.Name, Source: source, Expires: expires, Yaml: sgYAML(plan.policy)}
	plan.review.Token = lbToken([]any{"application-policy", scope, rec.Operation.UID, in.Action, in.ServiceUID, b.target, b.members, controllers, revisions, plan.review})
	return plan, nil
}

func (p appAccessPlan) apply(ctx context.Context, k *kube.Clients, dry []string) error {
	n, err := k.NetworkingV1()
	if err != nil {
		return err
	}
	api := n.NetworkPolicies(p.policy.Namespace)
	if p.pre != nil {
		err = api.Delete(ctx, p.policy.Name, meta.DeleteOptions{Preconditions: p.pre, DryRun: dry})
	} else {
		var got *netv1.NetworkPolicy
		got, err = api.Create(ctx, &p.policy, meta.CreateOptions{DryRun: dry})
		if err == nil && !sameAccessPolicy(got, &p.policy) {
			return kube.E(409, "Admission changed the requested rule. Check live policies before retrying.")
		}
	}
	if err != nil {
		if status, ok := kube.SDKError(err).(*kube.Error); ok && (status.Code == 403 || status.Code == 422) {
			return kube.E(403, "Kubernetes denied the rule. Ask an administrator to check NetworkPolicy permissions and admission rules.")
		}
		return kube.E(409, "Couldn’t verify the change. Reopen access setup to check the current rules.")
	}
	return nil
}

func (e *installationEngine) policyChange(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "private, no-store")
	var in client.ApplicationPolicyChange
	if err := decodeLimit(w, r, &in, 4096); err != nil {
		return err
	}
	if in.Action != "create" && in.Action != "delete" {
		return kube.E(422, "Choose whether to add or remove a rule.")
	}
	now := int(time.Now().Unix())
	expires := now + 300
	confirm := in.Token != ""
	stale := kube.E(409, "The review expired or access changed. Review the rule again.")
	if confirm {
		if in.Expires == nil || *in.Expires <= now || *in.Expires > expires {
			return stale
		}
		expires = *in.Expires
	}
	k := kube.NewClients(e.server.Cluster.Base, h)
	plan, err := e.appAccessPlan(r, h, k, in, expires)
	if err != nil {
		return err
	}
	if recorder, ok := w.(*activityWriter); ok {
		recorder.resource = plan.policy.Name
		recorder.action = "review"
		if confirm {
			recorder.action = in.Action
		}
	}
	if confirm && (in.ConfirmName != plan.policy.Name || !hmac.Equal([]byte(in.Token), []byte(plan.review.Token))) {
		return stale
	}
	if err = plan.apply(r.Context(), k, []string{meta.DryRunAll}); err != nil {
		return err
	}
	if confirm {
		fresh, err := e.appAccessPlan(r, h, k, in, expires)
		if err != nil {
			return err
		}
		if time.Now().Unix() >= int64(expires) || !hmac.Equal([]byte(in.Token), []byte(fresh.review.Token)) {
			return stale
		}
		if err = fresh.apply(r.Context(), k, nil); err != nil {
			return err
		}
		plan.review.Applied = true
	}
	output(w, 200, plan.review)
	return nil
}
