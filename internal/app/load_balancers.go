package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"fmt"
	v1 "k8s.io/api/core/v1"
	d "k8s.io/api/discovery/v1"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	virt "kubevirt.io/api/core/v1"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const lbNote = "clusterdesk.local/service-note"

func lbCondition(b *bool) string {
	if b == nil {
		return "Unknown"
	}
	if *b {
		return "Yes"
	}
	return "No"
}
func lbSummary(s *v1.Service, ss []d.EndpointSlice, known, detail bool) client.LBService {
	r := client.LBService{Namespace: s.Namespace, Name: s.Name, UID: string(s.UID), Version: s.ResourceVersion, Type: string(s.Spec.Type), ClusterIP: s.Spec.ClusterIP, Owner: "External", Known: known, Affinity: string(s.Spec.SessionAffinity), Traffic: string(s.Spec.ExternalTrafficPolicy), Selector: map[string]string{}, Labels: map[string]string{}, Note: s.Annotations[lbNote], Addresses: []string{}, Ports: []client.LBPort{}, Backends: []client.LBBackend{}, Warnings: []string{}, Events: []string{}}
	for k, v := range s.Spec.Selector {
		r.Selector[k] = v
	}
	for k, v := range s.Labels {
		if strings.HasPrefix(k, "user.clusterdesk.local/") {
			r.Labels[k] = v
		}
	}
	if len(s.OwnerReferences) == 1 {
		o := s.OwnerReferences[0]
		r.Kind = o.Kind
		r.Target = o.Name
	}
	if s.Labels[serviceManager] == "cluster-desk" {
		r.Owner = "Cluster Desk"
	}
	for _, a := range s.Status.LoadBalancer.Ingress {
		for _, v := range []string{a.IP, a.Hostname} {
			if v != "" && !slices.Contains(r.Addresses, v) {
				r.Addresses = append(r.Addresses, v)
			}
		}
		for _, p := range a.Ports {
			if p.Error != nil {
				r.Warnings = append(r.Warnings, fmt.Sprintf("Port %d: %s", p.Port, *p.Error))
			}
		}
	}
	for _, p := range s.Spec.Ports {
		port := client.LBPort{Name: p.Name, Protocol: string(p.Protocol), Port: int(p.Port), Target: p.TargetPort.String()}
		if p.NodePort > 0 {
			n := int(p.NodePort)
			port.NodePort = &n
		}
		r.Ports = append(r.Ports, port)
	}
	// Count a dual-stack pod once. Preserve individual slice observations by port.
	ready := map[string]bool{}
	seen := map[string]bool{}
	unverified := false
	for _, sl := range ss {
		o := m.GetControllerOf(&sl)
		if sl.Namespace != s.Namespace || sl.Labels[d.LabelServiceName] != s.Name || sl.DeletionTimestamp != nil {
			continue
		}
		if o == nil || o.APIVersion != "v1" || o.Kind != "Service" || o.UID != s.UID || o.Name != s.Name {
			unverified = true
			continue
		}
		ports := []string{}
		for _, p := range sl.Ports {
			if p.Port != nil {
				n, proto := "", "TCP"
				if p.Name != nil {
					n = *p.Name
				}
				if p.Protocol != nil {
					proto = string(*p.Protocol)
				}
				ports = append(ports, fmt.Sprintf("%s %s/%d", n, proto, *p.Port))
			}
		}
		for _, e := range sl.Endpoints {
			b := client.LBBackend{Addresses: e.Addresses, Ports: ports, Ready: lbCondition(e.Conditions.Ready), Serving: lbCondition(e.Conditions.Serving), Terminating: lbCondition(e.Conditions.Terminating), Probe: "Unknown"}
			if e.NodeName != nil {
				b.Node = *e.NodeName
			}
			if ref := e.TargetRef; ref != nil && ref.Kind == "Pod" && (ref.Namespace == "" || ref.Namespace == s.Namespace) {
				b.Pod = ref.Name
				b.UID = string(ref.UID)
			}
			id := b.UID
			if id == "" {
				id = "address/" + strings.Join(e.Addresses, ",")
			}
			if b.Ready == "Unknown" {
				r.Known = false
			}
			ready[id] = ready[id] || b.Ready == "Yes" && b.Terminating != "Yes"
			if detail {
				key := sgDigest(b)
				if !seen[key] {
					r.Backends = append(r.Backends, b)
					seen[key] = true
				}
			}
		}
	}
	if unverified {
		r.Known = false
		r.Warnings = append(r.Warnings, "Some EndpointSlices lack a matching Service owner. Traffic may reach additional backends.")
	}
	r.Total = len(ready)
	for _, v := range ready {
		if v {
			r.Ready++
		}
	}
	switch {
	case s.DeletionTimestamp != nil:
		r.Status = "Withdrawing"
	case s.Spec.Type == v1.ServiceTypeExternalName:
		r.Status = "DNS alias"
	case r.Type == "LoadBalancer" && len(r.Addresses) == 0:
		r.Status = "Address pending"
	case !r.Known:
		r.Status = "Readiness unknown"
	case r.Total == 0:
		r.Status = "No endpoints"
	case r.Ready == 0:
		r.Status = "None ready"
	case r.Ready < r.Total:
		r.Status = "Partially ready"
	default:
		r.Status = "Endpoints ready"
	}
	if detail && lbVIP(s) {
		r.Warnings = append(r.Warnings, "To change exposure type with kube-vip, verify a differently named replacement and withdraw this Service.")
	}
	if detail && r.Status == "Address pending" && (s.Spec.LoadBalancerIP != "" || lbVIP(s)) {
		r.Warnings = append(r.Warnings, "An address was requested but the provider has not confirmed it. Check provider events and leases, especially after reusing a Service name.")
	}
	if lbRetained(s) {
		r.Warnings = append(r.Warnings, retainedAddress)
	}
	if s.Spec.PublishNotReadyAddresses {
		r.Warnings = append(r.Warnings, "This Service publishes unready addresses. Endpoint readiness may overstate availability.")
	}
	return r
}
func lbSlices(ctx context.Context, c *kube.Clients, ns string, names []string) (map[string][]d.EndpointSlice, error) {
	by := map[string][]d.EndpointSlice{}
	if len(names) == 0 {
		return by, nil
	}
	api, err := c.DiscoveryV1()
	if err != nil {
		return nil, err
	}
	err = networkPages(ctx, ns, func(o m.ListOptions) ([]d.EndpointSlice, string, error) {
		o.LabelSelector = d.LabelServiceName + " in (" + strings.Join(names, ",") + ")"
		l, e := api.EndpointSlices(ns).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(v *d.EndpointSlice) {
		k := v.Namespace + "/" + v.Labels[d.LabelServiceName]
		by[k] = append(by[k], *v)
	})
	if err != nil {
		// A detail view renders the backend rows even when readiness is unknown.
		return nil, err
	}
	return by, nil
}
func (s *Server) loadBalancers(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if s.Mode == "proxy-viewer" {
		return kube.E(403, "Service inventory requires cluster access.")
	}
	ctx := r.Context()
	c := kube.NewClients(s.Cluster.Base, h)
	core, err := c.CoreV1()
	if err != nil {
		return err
	}
	ns, name := r.PathValue("ns"), r.PathValue("name")
	if name == "" {
		q := r.URL.Query()
		ns = q.Get("namespace")
		if ns != "" && !kube.Label(ns) {
			return kube.E(400, "Invalid namespace")
		}
		limit := 80
		if q.Get("limit") != "" {
			limit, err = strconv.Atoi(q.Get("limit"))
			if err != nil || limit < 1 || limit > 100 {
				return kube.E(400, "Choose 1–100 Services per request.")
			}
		}
		list, err := core.Services(ns).List(ctx, m.ListOptions{Limit: int64(limit), Continue: q.Get("cursor")})
		if err != nil {
			return kube.SDKError(err)
		}
		result := client.LBList{Items: []client.LBService{}, Warnings: []string{}, Cursor: list.Continue}
		var names []string
		for _, v := range list.Items {
			names = append(names, v.Name)
		}
		by, e := lbSlices(ctx, c, ns, names)
		if e != nil {
			result.Warnings = append(result.Warnings, "Endpoint inventory unavailable. Check EndpointSlice list access.")
		}
		for i := range list.Items {
			v := &list.Items[i]
			result.Items = append(result.Items, lbSummary(v, by[v.Namespace+"/"+v.Name], e == nil, false))
		}
		output(w, 200, result)
		return nil
	}
	svc, err := core.Services(ns).Get(ctx, name, m.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	by, e := lbSlices(ctx, c, ns, []string{name})
	row := lbSummary(svc, by[ns+"/"+name], e == nil, true)
	if e != nil {
		row.Warnings = append(row.Warnings, "Endpoint inventory unavailable. Check EndpointSlice list access.")
	}
	var inventory *lbInventory
	events, e := core.Events(ns).List(ctx, m.ListOptions{FieldSelector: "involvedObject.uid=" + string(svc.UID), Limit: 60})
	if e != nil {
		row.Warnings = append(row.Warnings, "Service events unavailable.")
	} else {
		for _, v := range events.Items {
			row.Events = append(row.Events, v.CreationTimestamp.UTC().Format("2006-01-02 15:04 UTC")+" · "+v.Reason+" · "+v.Message)
		}
	}
	row.Reason = "Read-only. Manage this Service at its source."
	if lbManageable(svc) == nil {
		kind := svc.OwnerReferences[0].Kind
		switch {
		case lbWorkloadKind(kind) && !s.Modules.Enabled("workloads"), lbGuestKind(kind) && !s.Modules.Enabled("vms"):
			row.Reason = "The target feature is disabled."
		case lbWorkloadKind(kind) || lbGuestKind(kind):
			a, err := s.lbInventoryFor(ctx, h, ns, kind)
			if err != nil {
				target := "VM"
				if lbWorkloadKind(kind) {
					target = "Workload"
				}
				row.Warnings = append(row.Warnings, lbInventoryWarning(target, err))
			} else {
				inventory = a
				if b, err := a.owned(svc); err == nil {
					row.Managed = true
					row.Editable = b.target.Reason == "" && b.template == nil
					row.Reason = b.target.Summary
					row.Manifest = lbPortable(svc)
					if b.target.Reason != "" {
						row.Warnings = append(row.Warnings, b.target.Reason)
						row.Reason = b.target.Reason
					}
					if !row.Editable {
						row.Reason += " Review the target before editing."
					}
					if b.scaledToZero && row.Total == 0 && row.Known {
						row.Status = "Scaled to zero"
					}
				}
			}
		}
	}
	if len(row.Backends) > 0 && s.Modules.Enabled("vms") && !lbWorkloadKind(row.Kind) {
		if inventory == nil {
			s.lbGuests(ctx, h, c, &row)
		} else {
			pods := map[types.UID]*m.OwnerReference{}
			instances := map[types.UID]*virt.VirtualMachineInstance{}
			for j := range inventory.pods {
				p := &inventory.pods[j]
				if p.Labels["kubevirt.io"] == "virt-launcher" {
					pods[p.UID] = m.GetControllerOf(p)
				}
			}
			for _, v := range inventory.instances {
				instances[v.UID] = v
			}
			lbJoinGuests(&row, pods, instances)
		}
	}
	output(w, 200, row)
	return nil
}
func lbGuestService(row client.LBService) bool {
	if lbGuestKind(row.Kind) {
		return true
	}
	for key := range row.Selector {
		if strings.HasPrefix(key, "kubevirt.io/") || key == poolLabel || key == serviceVMLabel {
			return true
		}
	}
	return false
}

func (s *Server) lbGuests(ctx context.Context, h *http.Client, c *kube.Clients, row *client.LBService) {
	core, _ := c.CoreV1()
	backends := map[types.UID]bool{}
	for _, b := range row.Backends {
		if b.UID != "" {
			backends[types.UID(b.UID)] = true
		}
	}
	if len(backends) == 0 {
		return
	}
	pods := map[types.UID]*m.OwnerReference{}
	err := networkPages(ctx, row.Namespace, func(o m.ListOptions) ([]v1.Pod, string, error) {
		o.LabelSelector = "kubevirt.io=virt-launcher"
		l, e := core.Pods(row.Namespace).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(p *v1.Pod) {
		if backends[p.UID] && p.Namespace == row.Namespace {
			if ref := m.GetControllerOf(p); ref != nil && ref.Kind == "VirtualMachineInstance" {
				pods[p.UID] = ref
			}
		}
	})
	if err != nil {
		if lbGuestService(*row) {
			row.Warnings = append(row.Warnings, "Guest launcher identities unavailable.")
		}
		return
	}
	if len(pods) == 0 {
		return
	}
	kv, err := kube.Core(s.Cluster.Base, h)
	if err != nil {
		row.Warnings = append(row.Warnings, "Guest inventory unavailable.")
		return
	}
	instances := map[types.UID]*virt.VirtualMachineInstance{}
	err = networkPages(ctx, row.Namespace, func(o m.ListOptions) ([]virt.VirtualMachineInstance, string, error) {
		l, e := kv.VirtualMachineInstances(row.Namespace).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(v *virt.VirtualMachineInstance) { instances[v.UID] = v })
	if err != nil {
		row.Warnings = append(row.Warnings, "Guest identities unavailable. Check instance access.")
		return
	}
	lbJoinGuests(row, pods, instances)
}
func lbJoinGuests(row *client.LBService, pods map[types.UID]*m.OwnerReference, instances map[types.UID]*virt.VirtualMachineInstance) {
	for i := range row.Backends {
		b := &row.Backends[i]
		o := pods[types.UID(b.UID)]
		if o == nil || o.Kind != "VirtualMachineInstance" {
			continue
		}
		v := instances[o.UID]
		if v == nil || o.Name != v.Name {
			continue
		}
		b.Vm = v.Name
		b.Arch = v.Spec.Architecture
		b.Probe = probeDescription(v.Spec.ReadinessProbe)
	}
}
