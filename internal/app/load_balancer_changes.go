package app

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation"
	virt "kubevirt.io/api/core/v1"
)

var lbKey = func() []byte {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return b
}()

func lbToken(v any) string {
	h := hmac.New(sha256.New, lbKey)
	h.Write([]byte(sgDigest(v)))
	return hex.EncodeToString(h.Sum(nil))
}
func lbPorts(rows []client.LBPort, allowed []virt.Port) ([]v1.ServicePort, error) {
	if len(rows) == 0 || len(rows) > 64 {
		return nil, kube.E(400, "Supply 1–64 named Service ports.")
	}
	names, ports := map[string]bool{}, map[string]bool{}
	var out []v1.ServicePort
	for _, p := range rows {
		n, e := strconv.Atoi(p.Target)
		key := p.Protocol + "/" + strconv.Itoa(p.Port)
		if e != nil || n < 1 || n > 65535 || p.Port < 1 || p.Port > 65535 || len(validation.IsDNS1123Label(p.Name)) > 0 || names[p.Name] || ports[key] || !slices.Contains([]string{"TCP", "UDP"}, p.Protocol) {
			return nil, kube.E(400, "Use unique port names and TCP or UDP listeners with numeric ports from 1 to 65535.")
		}
		if len(allowed) > 0 && !slices.ContainsFunc(allowed, func(a virt.Port) bool {
			return int(a.Port) == n && (strings.EqualFold(a.Protocol, p.Protocol) || a.Protocol == "" && p.Protocol == "TCP")
		}) {
			return nil, kube.E(422, "Target port is outside a guest interface's declared ports.")
		}
		names[p.Name] = true
		ports[key] = true
		out = append(out, v1.ServicePort{Name: p.Name, Port: int32(p.Port), TargetPort: intstr.FromInt(n), Protocol: v1.Protocol(p.Protocol)})
	}
	return out, nil
}
func lbPortable(v *v1.Service) string {
	labels := map[string]string{}
	for k, x := range v.Labels {
		if strings.HasPrefix(k, "user.clusterdesk.local/") {
			labels[k] = x
		}
	}
	annotations := map[string]string{}
	if x := v.Annotations[lbNote]; x != "" {
		annotations[lbNote] = x
	}
	ports := slices.Clone(v.Spec.Ports)
	for i := range ports {
		ports[i].NodePort = 0
	}
	return sgYAML(map[string]any{"apiVersion": "v1", "kind": "Service", "metadata": map[string]any{"name": v.Name, "namespace": v.Namespace, "labels": labels, "annotations": annotations}, "spec": v1.ServiceSpec{Type: v.Spec.Type, Selector: v.Spec.Selector, Ports: ports, SessionAffinity: v.Spec.SessionAffinity, ExternalTrafficPolicy: v.Spec.ExternalTrafficPolicy}})
}
func lbAdmitted(want, got *v1.Service) bool {
	if got.Name != want.Name || got.Namespace != want.Namespace || !lbSupported(got) || lbExternal(got) || !reflect.DeepEqual(want.OwnerReferences, got.OwnerReferences) || lbPortable(want) != lbPortable(got) || want.Spec.LoadBalancerIP != got.Spec.LoadBalancerIP || want.Spec.ClusterIP != "" && want.Spec.ClusterIP != got.Spec.ClusterIP {
		return false
	}
	for k, v := range want.Labels {
		if x, ok := got.Labels[k]; !ok || x != v {
			return false
		}
	}
	for i, p := range want.Spec.Ports {
		if p.NodePort != 0 && p.NodePort != got.Spec.Ports[i].NodePort {
			return false
		}
	}
	return true
}

const vipTransition = "This Service has a kube-vip allocation. Publish and verify a differently named replacement, then withdraw this Service to release its address."

func lbVIP(v *v1.Service) bool {
	return v.Spec.Type == "LoadBalancer" && v.Annotations["kube-vip.io/loadbalancerIPs"] != ""
}

const retainedAddress = "Previous address settings remain. To expose this route again, publish a replacement LoadBalancer Service, verify it and withdraw this one."

func lbRetained(v *v1.Service) bool {
	return v.Spec.Type != "LoadBalancer" && (v.Spec.LoadBalancerIP != "" || v.Annotations["kube-vip.io/loadbalancerIPs"] != "")
}
func lbSupported(v *v1.Service) bool {
	if v.Spec.ClusterIP == "None" || v.Spec.Type == v1.ServiceTypeExternalName || len(v.Spec.ExternalIPs) > 0 || v.Spec.LoadBalancerClass != nil || len(v.Spec.LoadBalancerSourceRanges) > 0 || v.Spec.PublishNotReadyAddresses || v.Spec.AllocateLoadBalancerNodePorts != nil && !*v.Spec.AllocateLoadBalancerNodePorts {
		return false
	}
	for _, p := range v.Spec.Ports {
		if p.TargetPort.Type != intstr.Int || p.AppProtocol != nil || p.Protocol != "TCP" && p.Protocol != "UDP" {
			return false
		}
	}
	return true
}
func lbConfigure(v *v1.Service, in client.LBChange, b lbBinding) error {
	if !slices.Contains([]string{"ClusterIP", "NodePort", "LoadBalancer"}, in.Type) || !slices.Contains([]string{"", "None", "ClientIP"}, in.Affinity) || !slices.Contains([]string{"", "Cluster", "Local"}, in.Traffic) || len(in.Note) > 240 {
		return kube.E(400, "Check Service type, affinity, traffic policy and note length.")
	}
	if in.Type != "LoadBalancer" && lbVIP(v) {
		return kube.E(409, vipTransition)
	}
	if in.Type == "LoadBalancer" && lbRetained(v) {
		return kube.E(409, retainedAddress)
	}
	ports, e := lbPorts(in.Ports, nil)
	if e != nil {
		return e
	}
	for _, allowed := range b.ports {
		if _, e = lbPorts(in.Ports, allowed); e != nil {
			return e
		}
	}
	for i := range ports {
		if in.Type != "ClusterIP" {
			for _, old := range v.Spec.Ports {
				if old.Name == ports[i].Name && old.Protocol == ports[i].Protocol {
					ports[i].NodePort = old.NodePort
				}
			}
		}
	}
	v.Spec.Type = v1.ServiceType(in.Type)
	v.Spec.Ports = ports
	v.Spec.SessionAffinity = v1.ServiceAffinity(in.Affinity)
	if v.Spec.SessionAffinity == "" {
		v.Spec.SessionAffinity = "None"
	}
	if v.Spec.SessionAffinity == "None" {
		v.Spec.SessionAffinityConfig = nil
	}
	v.Spec.ExternalTrafficPolicy = ""
	if in.Type != "ClusterIP" {
		v.Spec.ExternalTrafficPolicy = "Cluster"
		if in.Traffic == "Local" {
			v.Spec.ExternalTrafficPolicy = "Local"
		}
	}
	if in.Type != "LoadBalancer" {
		v.Spec.AllocateLoadBalancerNodePorts = nil
	}
	if in.Type != "LoadBalancer" || v.Spec.ExternalTrafficPolicy != "Local" {
		v.Spec.HealthCheckNodePort = 0
	}
	if v.Annotations == nil {
		v.Annotations = map[string]string{}
	}
	delete(v.Annotations, lbNote)
	if in.Note != "" {
		v.Annotations[lbNote] = in.Note
	}
	for k := range v.Labels {
		if strings.HasPrefix(k, "user.clusterdesk.local/") {
			delete(v.Labels, k)
		}
	}
	for k, x := range in.Labels {
		if !strings.HasPrefix(k, "user.clusterdesk.local/") || len(validation.IsQualifiedName(k)) > 0 || len(validation.IsValidLabelValue(x)) > 0 {
			return kube.E(400, "Use valid labels under user.clusterdesk.local/.")
		}
		v.Labels[k] = x
	}
	return nil
}
func lbPatch(old, v *v1.Service) []byte {
	labels := map[string]any{}
	for k := range old.Labels {
		if strings.HasPrefix(k, "user.clusterdesk.local/") {
			labels[k] = nil
		}
	}
	for k, x := range v.Labels {
		if strings.HasPrefix(k, "user.clusterdesk.local/") {
			labels[k] = x
		}
	}
	var note any
	if v.Annotations[lbNote] != "" {
		note = v.Annotations[lbNote]
	}
	spec := map[string]any{"type": v.Spec.Type, "ports": v.Spec.Ports, "sessionAffinity": v.Spec.SessionAffinity, "externalTrafficPolicy": v.Spec.ExternalTrafficPolicy}
	if v.Spec.SessionAffinity == "None" {
		spec["sessionAffinityConfig"] = nil
	}
	if v.Spec.Type != "LoadBalancer" {
		spec["allocateLoadBalancerNodePorts"] = nil
	}
	if v.Spec.HealthCheckNodePort == 0 {
		spec["healthCheckNodePort"] = nil
	}
	raw, _ := json.Marshal(map[string]any{"metadata": map[string]any{"uid": old.UID, "resourceVersion": old.ResourceVersion, "labels": labels, "annotations": map[string]any{lbNote: note}}, "spec": spec})
	return raw
}
func (s *Server) lbChange(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ctx := r.Context()
	ns := r.PathValue("ns")
	create := r.Method == "POST"
	remove := r.Method == "DELETE"
	var in client.LBChange
	if e := decodeLimit(w, r, &in, 128<<10); e != nil {
		return e
	}
	guided := in.ApplicationId != "" || in.ServiceUID != ""
	if guided && !create {
		return lbOwnershipConflict
	}
	if !validServiceName(in.Name) || !create && in.Name != r.PathValue("name") {
		return kube.E(400, "Choose a valid Service name.")
	}
	api, e := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if e != nil {
		return e
	}
	svc := api.Services(ns)
	var old, v *v1.Service
	var b lbBinding
	out := client.LBReview{Warnings: []string{}}
	if create {
		t := in.Target
		if t == nil {
			return kube.E(400, "Select a target.")
		}
		if t.Kind == "VirtualMachineInstance" {
			return kube.E(400, "Select a VM, pool, Deployment or StatefulSet.")
		}
		a, e := s.lbInventoryFor(ctx, h, ns, t.Kind)
		if e != nil {
			return e
		}
		if guided {
			b, e = s.applicationAccess(r, h, in, a)
			if e != nil {
				return e
			}
			out.Warnings = append(out.Warnings, "Creates a separate Service. The Helm workload and private Service stay unchanged.")
		} else {
			b = a.binding(t.Kind, t.Name, false)
		}
		if t.UID == "" || t.UID != b.target.UID || t.Version != b.target.Version || t.Instance != b.target.Instance {
			return kube.E(409, "The target changed. Select it again.")
		}
		if t.Kind == "VirtualMachinePool" && len(b.members) == 0 && b.target.Reason == "" {
			return kube.E(409, "Start a pool replica to confirm launcher membership.")
		}
		v = &v1.Service{ObjectMeta: m.ObjectMeta{Name: in.Name, Namespace: ns, Labels: maps.Clone(b.labels), OwnerReferences: []m.OwnerReference{b.owner}}, Spec: v1.ServiceSpec{Selector: b.selector}}
	} else {
		old, e = svc.Get(ctx, in.Name, m.GetOptions{})
		if e != nil {
			return kube.SDKError(e)
		}
		if old.Namespace != ns || old.Name != in.Name || in.UID != string(old.UID) || in.Version != old.ResourceVersion {
			return kube.E(409, "The Service changed. Refresh and review again.")
		}
		if err := lbManageable(old); err != nil {
			return err
		}
		a, e := s.lbInventoryFor(ctx, h, ns, old.OwnerReferences[0].Kind)
		if e != nil {
			return e
		}
		b, e = a.owned(old)
		if e != nil {
			return e
		}
		v = old.DeepCopy()
		out.Previous = lbPortable(old)
		if !remove && !lbSupported(old) {
			return kube.E(409, "This configuration requires management at its source.")
		}
		for _, ip := range old.Spec.ClusterIPs {
			out.Warnings = append(out.Warnings, "Current cluster address · "+ip)
		}
		for _, addr := range old.Status.LoadBalancer.Ingress {
			out.Warnings = append(out.Warnings, "Current external address · "+strings.TrimSpace(addr.IP+" "+addr.Hostname))
		}
		for _, p := range old.Spec.Ports {
			if p.NodePort != 0 {
				out.Warnings = append(out.Warnings, fmt.Sprintf("Current node port · %s %d/%s", p.Name, p.NodePort, p.Protocol))
			}
		}
		if old.Spec.Type == "LoadBalancer" && !remove && in.Type != "LoadBalancer" {
			out.Warnings = append(out.Warnings, "The provider may retain address settings. Returning to LoadBalancer may require a replacement Service.")
		}
		if old.Spec.Type != "ClusterIP" {
			out.Warnings = append(out.Warnings, "Changing or withdrawing this Service may release external addresses or node ports and interrupt clients.")
		}
	}
	if !remove {
		if b.target.Reason != "" {
			return kube.E(409, b.target.Reason)
		}
		if !create && b.template != nil {
			return kube.E(409, "The VM template identity changed. Review its source.")
		}
		if e = lbConfigure(v, in, b); e != nil {
			return e
		}
		out.Manifest = lbPortable(v)
		out.Warnings = append(out.Warnings, b.target.Name+" · "+b.target.Summary, "Verify the backend listener, source addresses, target ports and firewall rules.")
		if v.Spec.Type != "ClusterIP" {
			out.Warnings = append(out.Warnings, "This can expose the application outside the cluster. Address assignment and reachable nodes depend on the cluster network.")
		}
		if v.Spec.ExternalTrafficPolicy == "Local" {
			out.Warnings = append(out.Warnings, "Local traffic requires a ready backend on the receiving node.")
		}
	} else {
		out.Warnings = append(out.Warnings, "Withdraw this Service and its addresses. Backend workloads remain running.")
	}
	if b.template != nil && create {
		out.Warnings = append(out.Warnings, "Persistent access adds the VM identity label to its template. The label remains if Service creation fails or the Service is withdrawn.")
	}
	now := int(time.Now().Unix())
	expires := now + 300
	confirm := in.Token != ""
	if confirm {
		if in.Expires == nil || *in.Expires < now || *in.Expires > expires || in.ConfirmName != in.Name {
			return kube.E(409, "Review again and confirm the exact Service name.")
		}
		expires = *in.Expires
	}
	if recorder, ok := w.(*activityWriter); ok {
		recorder.scope = ns
		recorder.resource = in.Name
		recorder.action = "review Service"
		if confirm {
			recorder.action = r.Method + " Service"
		}
	}
	// Rebuild the exact request on confirmation. API-assigned ports and IPs are
	// intentionally absent from the review identity because dry runs do not reserve them.
	out.Warnings = append(out.Warnings, "Ingress routes use the Service name and port. Check existing routes before withdrawing or reusing this name. Even a ClusterIP Service can receive external traffic.")
	out.Expires = expires
	intent := in
	intent.Token = ""
	intent.ConfirmName = ""
	intent.Expires = nil
	out.Token = lbToken([]any{s.principal(r).actor, r.Method, ns, intent, b.target, b.owner, b.members, out})
	if confirm && !hmac.Equal([]byte(in.Token), []byte(out.Token)) {
		return kube.E(409, "The Service or target changed. Review again.")
	}
	apply := func(dry []string) error {
		if remove {
			return kube.SDKError(svc.Delete(ctx, in.Name, m.DeleteOptions{DryRun: dry, Preconditions: &m.Preconditions{UID: &old.UID, ResourceVersion: &old.ResourceVersion}}))
		}
		if create && b.template != nil {
			kv, e := kube.Core(s.Cluster.Base, h)
			if e != nil {
				return e
			}
			patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{"uid": b.template.UID, "resourceVersion": b.template.ResourceVersion}, "spec": map[string]any{"template": map[string]any{"metadata": map[string]any{"labels": b.labelsForTemplate()}}}})
			got, e := kv.VirtualMachines(ns).Patch(ctx, b.template.Name, types.MergePatchType, patch, m.PatchOptions{DryRun: dry})
			if e != nil {
				return kube.SDKError(e)
			}
			if got.Spec.Template == nil || got.Spec.Template.ObjectMeta.Labels[serviceVMLabel] != string(b.template.UID) {
				return kube.E(409, "Admission changed the VM identity. Refresh before retrying.")
			}
		}
		var got *v1.Service
		var err error
		if create {
			got, err = svc.Create(ctx, v, m.CreateOptions{DryRun: dry})
		} else {
			got, err = svc.Patch(ctx, v.Name, types.MergePatchType, lbPatch(old, v), m.PatchOptions{DryRun: dry})
		}
		if err != nil {
			if create && b.template != nil && len(dry) == 0 {
				return kube.E(409, "VM label saved. Service creation was not confirmed. Refresh before retrying.")
			}
			return kube.SDKError(err)
		}
		if !lbAdmitted(v, got) {
			return kube.E(409, "Admission changed the requested route. Inspect its live state before retrying.")
		}
		return nil
	}
	if e = apply([]string{m.DryRunAll}); e != nil {
		return e
	}
	if confirm {
		// Repeat membership checks after admission. An unrelated pod can start
		// matching the selector without changing the workload resourceVersion.
		inventory, err := s.lbInventoryFor(ctx, h, ns, b.target.Kind)
		if err != nil {
			return err
		}
		var fresh lbBinding
		if guided {
			fresh, err = s.applicationAccess(r, h, in, inventory)
			if err != nil {
				return err
			}
		} else if create {
			fresh = inventory.binding(b.target.Kind, b.target.Name, false)
		} else {
			fresh, err = inventory.owned(old)
			if err != nil {
				return err
			}
		}
		if !maps.Equal(fresh.labels, b.labels) || !reflect.DeepEqual(fresh.target, b.target) || !reflect.DeepEqual(fresh.owner, b.owner) || !maps.Equal(fresh.selector, b.selector) || !slices.Equal(fresh.members, b.members) || time.Now().Unix() >= int64(expires) {
			return kube.E(409, "The review expired or the target changed. Review again.")
		}
		if e = apply(nil); e != nil {
			return e
		}
	}
	output(w, 200, out)
	return nil
}
func (b lbBinding) labelsForTemplate() map[string]string {
	return map[string]string{serviceVMLabel: string(b.template.UID)}
}
