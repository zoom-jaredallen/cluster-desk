package app

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
)

var externalGVR = schema.GroupVersionResource{Group: "externaldns.k8s.io", Version: "v1alpha1", Resource: "dnsendpoints"}

type externalSource struct {
	record  client.DNSRecord
	object  meta.Object
	simple  bool
	managed bool
}
type externalInventory struct {
	controller externalController
	zone       string
	rows       []externalSource
	problems   []string
}

func externalPages(read func(meta.ListOptions) (meta.ListMeta, int, bool), selector string) bool {
	opts := meta.ListOptions{Limit: 100, LabelSelector: selector}
	seen := map[string]bool{}
	total := 0
	for range 32 {
		page, n, ok := read(opts)
		total += n
		if !ok || total > 2000 {
			return false
		}
		if page.Continue == "" {
			return page.RemainingItemCount == nil || *page.RemainingItemCount == 0
		}
		if seen[page.Continue] {
			return false
		}
		seen[page.Continue] = true
		opts.Continue = page.Continue
	}
	return false
}
func externalDiscovery(ctx context.Context, c *kube.Clients) bool {
	list, err := c.Discover(ctx, externalGVR.GroupVersion())
	if err != nil {
		return false
	}
	resource, status := false, false
	for _, r := range list.APIResources {
		if r.Kind != "DNSEndpoint" || !r.Namespaced {
			continue
		}
		switch r.Name {
		case "dnsendpoints":
			resource = slices.Contains(r.Verbs, "list") && slices.Contains(r.Verbs, "watch") && slices.Contains(r.Verbs, "get")
		case "dnsendpoints/status":
			status = slices.Contains(r.Verbs, "update")
		}
	}
	return resource && status
}

func (v *externalInventory) scan(ctx context.Context, c *kube.Clients) {
	x := v.controller
	if x.selector == nil {
		return
	}
	for _, kind := range x.sources {
		if kind == "crd" && !externalDiscovery(ctx, c) {
			v.problems = append(v.problems, "Verify discovery for namespaced externaldns.k8s.io/v1alpha1 DNSEndpoints and status updates.")
			continue
		}
		ok := externalPages(func(opts meta.ListOptions) (meta.ListMeta, int, bool) {
			switch kind {
			case "service":
				api, err := c.CoreV1()
				if err != nil {
					break
				}
				p, err := api.Services(x.namespace).List(ctx, opts)
				if err != nil || p.Items == nil {
					break
				}
				for i := range p.Items {
					if x.watches(p.Items[i].Namespace, p.Items[i].Labels) {
						v.service(&p.Items[i])
					}
				}
				return p.ListMeta, len(p.Items), true
			case "ingress":
				api, err := c.NetworkingV1()
				if err != nil {
					break
				}
				p, err := api.Ingresses(x.namespace).List(ctx, opts)
				if err != nil || p.Items == nil {
					break
				}
				for i := range p.Items {
					if x.watches(p.Items[i].Namespace, p.Items[i].Labels) {
						v.ingress(&p.Items[i])
					}
				}
				return p.ListMeta, len(p.Items), true
			case "crd":
				api, err := c.Dynamic()
				if err != nil {
					break
				}
				p, err := api.Resource(externalGVR).Namespace(x.namespace).List(ctx, opts)
				if err != nil || p.GetKind() != "DNSEndpointList" || p.GetAPIVersion() != externalGVR.GroupVersion().String() || p.Items == nil {
					break
				}
				for i := range p.Items {
					if x.watches(p.Items[i].GetNamespace(), p.Items[i].GetLabels()) {
						v.endpoint(&p.Items[i])
					}
				}
				return meta.ListMeta{Continue: p.GetContinue(), RemainingItemCount: p.GetRemainingItemCount()}, len(p.Items), true
			}
			return meta.ListMeta{}, 0, false
		}, x.selector.String())
		if !ok {
			v.problems = append(v.problems, "Incomplete "+kind+" inventory. Check list permissions across the watched scope and inventory size.")
		}
	}
}
func (v *externalInventory) incomplete() {
	const reason = "Some source names, ownership or targets cannot be verified. Review the original sources."
	if !slices.Contains(v.problems, reason) {
		v.problems = append(v.problems, reason)
	}
}
func (v *externalInventory) add(o meta.Object, kind, name, typ string, targets []string, ttl int, simple bool) {
	name = externalName(name)
	if !externalWithin(strings.TrimPrefix(name, "*."), v.zone) || !v.controller.accepts(name) {
		return
	}
	if len(v.rows) >= 4000 || o.GetNamespace() == "" || o.GetName() == "" || o.GetUID() == "" || o.GetResourceVersion() == "" || len(validation.IsDNS1123Subdomain(strings.TrimPrefix(name, "*."))) != 0 {
		v.incomplete()
		return
	}
	r := client.DNSRecord{Name: name, Type: typ, Values: []string{}, Ttl: ttl, Namespace: o.GetNamespace(), SourceKind: kind, SourceName: o.GetName(), UID: string(o.GetUID()), Revision: o.GetResourceVersion(), Owner: pkiOwner(o), Message: "Requested source only. Change it through its owner."}
	if len(targets) > 64 {
		v.incomplete()
		targets = targets[:64]
		simple = false
	}
	if typ == "A" || typ == "AAAA" || typ == "CNAME" {
		for _, target := range targets {
			if externalTargetType(target) != typ {
				simple = false
				continue
			}
			r.Values = append(r.Values, target)
		}
		if len(r.Values) == 0 {
			simple = false
		}
	} else if typ != "Unknown" {
		r.Type = "Other"
	}
	// Keep collisions even for hidden TXT records. Do not retain raw page
	// objects, provider data, arbitrary annotations or managed field sets.
	source := externalSource{record: r}
	if simple && len(o.GetOwnerReferences()) == 0 && o.GetDeletionTimestamp() == nil && len(o.GetFinalizers()) == 0 {
		source.simple = true
		source.managed = externalManaged(o)
		source.object = &meta.ObjectMeta{Namespace: r.Namespace, Name: r.SourceName, Labels: o.GetLabels(), Annotations: map[string]string{externalDestination: o.GetAnnotations()[externalDestination]}}
	}
	v.rows = append(v.rows, source)
}
func externalTargetType(value string) string {
	if ip, err := netip.ParseAddr(value); err == nil && ip.Zone() == "" {
		if ip.Is4() {
			return "A"
		}
		return "AAAA"
	}
	if value == strings.TrimSpace(value) && len(validation.IsDNS1123Subdomain(externalName(value))) == 0 {
		return "CNAME"
	}
	return ""
}
func externalCSV(raw string) []string {
	var values []string
	for _, s := range strings.Split(raw, ",") {
		if s = strings.TrimSpace(s); s != "" {
			values = append(values, s)
		}
	}
	return values
}
func (v *externalInventory) requested(o meta.Object, kind string, names, targets []string) {
	a, p := o.GetAnnotations(), v.controller.prefix
	if owner := a[p+"controller"]; owner != "" && owner != "dns-controller" {
		return
	}
	if override := externalCSV(a[p+"target"]); len(override) > 0 {
		targets = override
	}
	ttl, _ := strconv.Atoi(a[p+"ttl"])
	if duration, err := time.ParseDuration(a[p+"ttl"]); err == nil {
		ttl = int(duration / time.Second)
	}
	if ttl < 0 {
		ttl = 0
	}
	byType := map[string][]string{}
	for _, t := range targets {
		if typ := externalTargetType(t); typ != "" {
			byType[typ] = append(byType[typ], t)
		}
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		if len(byType) == 0 {
			v.add(o, kind, name, "Unknown", nil, ttl, false)
		}
		for _, typ := range []string{"A", "AAAA", "CNAME"} {
			if values := byType[typ]; len(values) > 0 {
				v.add(o, kind, name, typ, values, ttl, false)
			}
		}
	}
}
func (v *externalInventory) service(s *core.Service) {
	p := v.controller.prefix
	names, internal := externalCSV(s.Annotations[p+"hostname"]), externalCSV(s.Annotations[p+"internal-hostname"])
	var targets []string
	switch s.Spec.Type {
	case core.ServiceTypeLoadBalancer:
		for _, lb := range s.Status.LoadBalancer.Ingress {
			targets = append(targets, lb.IP, lb.Hostname)
		}
	case core.ServiceTypeExternalName:
		targets = append(targets, s.Spec.ExternalName)
	case core.ServiceTypeClusterIP:
		if v.controller.internal && s.Spec.ClusterIP != core.ClusterIPNone {
			targets = append(targets, s.Spec.ClusterIP)
		}
		// ExternalDNS only derives per-pod names from EndpointSlices when no explicit target exists.
		if s.Spec.ClusterIP == core.ClusterIPNone && len(names)+len(internal) > 0 && len(externalCSV(s.Annotations[p+"target"])) == 0 {
			v.incomplete()
		}
	}
	v.requested(&s.ObjectMeta, "Service", names, targets)
	if s.Spec.ClusterIP != core.ClusterIPNone {
		v.requested(&s.ObjectMeta, "Service", internal, []string{s.Spec.ClusterIP})
	} else {
		v.requested(&s.ObjectMeta, "Service", internal, nil)
	}
}
func (v *externalInventory) ingress(i *netv1.Ingress) {
	p := v.controller.prefix
	mode := strings.ToLower(i.Annotations[p+"ingress-hostname-source"])
	var names, targets []string
	if mode != "defined-hosts-only" {
		names = externalCSV(i.Annotations[p+"hostname"])
	}
	if mode != "annotation-only" {
		if !v.controller.ignoreRules {
			for _, rule := range i.Spec.Rules {
				names = append(names, rule.Host)
			}
		}
		if !v.controller.ignoreTLS {
			for _, tls := range i.Spec.TLS {
				names = append(names, tls.Hosts...)
			}
		}
	}
	for _, lb := range i.Status.LoadBalancer.Ingress {
		targets = append(targets, lb.IP, lb.Hostname)
	}
	v.requested(&i.ObjectMeta, "Ingress", names, targets)
}
func (v *externalInventory) endpoint(o *u.Unstructured) {
	rows, ok, err := u.NestedSlice(o.Object, "spec", "endpoints")
	if !ok || err != nil || o.GetKind() != "DNSEndpoint" || o.GetAPIVersion() != externalGVR.GroupVersion().String() {
		v.incomplete()
		return
	}
	for _, row := range rows {
		ep, _ := row.(map[string]any)
		name, _, _ := u.NestedString(ep, "dnsName")
		typ, _, _ := u.NestedString(ep, "recordType")
		if name == "" || typ == "" {
			v.incomplete()
			continue
		}
		ttl, _, _ := u.NestedInt64(ep, "recordTTL")
		values, _, _ := u.NestedStringSlice(ep, "targets")
		simple := len(rows) == 1 && name == externalName(name) && ttl >= 30 && ttl <= 86400 && ep["providerSpecific"] == nil && ep["setIdentifier"] == nil && ep["labels"] == nil
		v.add(o, "DNSEndpoint", name, typ, values, int(ttl), simple)
	}
}

// A label alone must never opt an unrelated object into direct edits. Require
// the create manager to still own the atomic endpoints field. Protect that
// manager and the enrolled namespace with admission against other writers.
func externalManaged(o meta.Object) bool {
	for _, f := range o.GetManagedFields() {
		if f.Manager != "clusterdesk-dns" || f.Subresource != "" || f.FieldsV1 == nil {
			continue
		}
		data, err := json.Marshal(f.FieldsV1)
		if err != nil {
			continue
		}
		var fields map[string]map[string]json.RawMessage
		if json.Unmarshal(data, &fields) == nil && fields["f:spec"]["f:endpoints"] != nil {
			return true
		}
	}
	return false
}
