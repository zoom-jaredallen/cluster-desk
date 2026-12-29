package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"cmp"
	"context"
	"errors"
	"fmt"
	v1 "k8s.io/api/core/v1"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	virt "kubevirt.io/api/core/v1"
	pool "kubevirt.io/api/pool/v1beta1"
	"maps"
	"net/http"
	"slices"
	"sync"
)

type lbInventory struct {
	namespace    string
	deployments  map[string]lbWorkload
	statefulSets map[string]lbWorkload
	replicaSets  map[string]m.ObjectMeta
	templates    []lbPodTemplate
	pools        map[string]*pool.VirtualMachinePool
	vms          map[string]*virt.VirtualMachine
	instances    map[string]*virt.VirtualMachineInstance
	pods         []m.ObjectMeta
	warnings     []string
}
type lbBinding struct {
	target           client.LBTarget
	owner            m.OwnerReference
	selector, labels map[string]string
	ports            [][]virt.Port
	template         *virt.VirtualMachine
	members          []lbMember
	scaledToZero     bool
}

// Exported fields are part of the review token. A recreated pod or owner
// invalidates confirmation even when the new object has the same name.
type lbMember struct {
	Pod, Owner       string
	PodUID, OwnerUID types.UID
}

func (b *lbBinding) sortMembers() {
	slices.SortFunc(b.members, func(a, b lbMember) int {
		return cmp.Or(cmp.Compare(a.Pod, b.Pod), cmp.Compare(a.PodUID, b.PodUID), cmp.Compare(a.Owner, b.Owner), cmp.Compare(a.OwnerUID, b.OwnerUID))
	})
}

func (s *Server) lbInventory(ctx context.Context, h *http.Client, ns string) (*lbInventory, error) {
	return s.guestInventory(ctx, h, ns, s.targetPods(ctx, h, ns))
}

// Target selection never needs a Pod spec, managed fields or annotations.
// Check scope on every row, including terminal Pods, before filtering.
type targetPod struct {
	m.TypeMeta
	Metadata struct {
		Namespace         string             `json:"namespace"`
		Name              string             `json:"name"`
		UID               types.UID          `json:"uid"`
		Labels            map[string]string  `json:"labels"`
		DeletionTimestamp *m.Time            `json:"deletionTimestamp"`
		OwnerReferences   []m.OwnerReference `json:"ownerReferences"`
	} `json:"metadata"`
	Status struct {
		Phase v1.PodPhase `json:"phase"`
	} `json:"status"`
}

func (p *targetPod) GetNamespace() string { return p.Metadata.Namespace }

// Reuse only within one target review. Writes create their own observation
// under the current caller's permissions, even after a successful preview.
type podObservation func() ([]m.ObjectMeta, error)

func (s *Server) targetPods(ctx context.Context, h *http.Client, ns string) podObservation {
	return sync.OnceValues(func() ([]m.ObjectMeta, error) {
		api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
		if err != nil {
			return nil, err
		}
		reader := corePageReader[targetPod]{api: api, namespace: ns, resource: "pods"}
		var pods []m.ObjectMeta
		err = scopedPages(ctx, ns, func(opts m.ListOptions) ([]targetPod, string, error) {
			list, err := reader.read(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			if !coreInventoryType(list.TypeMeta, "PodList") {
				return nil, "", errBadPage
			}
			for i := range list.Items {
				if !coreInventoryType(list.Items[i].TypeMeta, "Pod") {
					return nil, "", errBadPage
				}
			}
			return list.Items, list.Continue, nil
		}, func(p *targetPod) {
			if p.Status.Phase != v1.PodSucceeded && p.Status.Phase != v1.PodFailed {
				meta := p.Metadata
				pods = append(pods, m.ObjectMeta{
					Name: meta.Name, Namespace: meta.Namespace, UID: meta.UID,
					Labels: meta.Labels, DeletionTimestamp: meta.DeletionTimestamp, OwnerReferences: meta.OwnerReferences,
				})
			}
		})
		if err != nil {
			return nil, err
		}
		return pods, nil
	})
}

func (s *Server) guestInventory(ctx context.Context, h *http.Client, ns string, pods podObservation) (*lbInventory, error) {
	kv, e := kube.Core(s.Cluster.Base, h)
	if e != nil {
		return nil, e
	}
	pp, e := kube.Pools(s.Cluster.Base, h)
	if e != nil {
		return nil, e
	}
	a := &lbInventory{pools: map[string]*pool.VirtualMachinePool{}, vms: map[string]*virt.VirtualMachine{}, instances: map[string]*virt.VirtualMachineInstance{}, warnings: []string{}}
	e = scopedPages(ctx, ns, func(o m.ListOptions) ([]pool.VirtualMachinePool, string, error) {
		l, e := pp.VirtualMachinePools(ns).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(p *pool.VirtualMachinePool) { a.pools[p.Name] = p })
	if e != nil {
		a.pools = nil
		a.warnings = append(a.warnings, "VM pools unavailable. Check the pool API and list permission.")
	}
	e = scopedPages(ctx, ns, func(o m.ListOptions) ([]virt.VirtualMachine, string, error) {
		l, e := kv.VirtualMachines(ns).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(v *virt.VirtualMachine) { a.vms[v.Name] = v })
	if e != nil {
		return nil, e
	}
	e = scopedPages(ctx, ns, func(o m.ListOptions) ([]virt.VirtualMachineInstance, string, error) {
		l, e := kv.VirtualMachineInstances(ns).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(v *virt.VirtualMachineInstance) { a.instances[v.Name] = v })
	if e != nil {
		return nil, e
	}
	a.pods, e = pods()
	return a, e
}
func lbOwned(obj m.Object, kind string, parent m.Object) bool {
	o := m.GetControllerOf(obj)
	if o == nil {
		return false
	}
	group := "kubevirt.io"
	if kind == "VirtualMachinePool" {
		group = "pool.kubevirt.io"
	}
	gv, err := schema.ParseGroupVersion(o.APIVersion)
	return err == nil && gv.Group == group && gv.Version != "" && o.Kind == kind && o.Name == parent.GetName() && o.UID != "" && o.UID == parent.GetUID() && obj.GetNamespace() == parent.GetNamespace()
}
func lbMasquerade(spec *virt.VirtualMachineInstanceSpec) bool {
	for _, n := range spec.Networks {
		if n.Pod != nil {
			for _, i := range spec.Domain.Devices.Interfaces {
				if i.Name == n.Name && i.Masquerade != nil && i.State != "absent" {
					return true
				}
			}
		}
	}
	return false
}
func (a *lbInventory) binding(kind, name string, persistent bool) lbBinding {
	b := lbBinding{target: client.LBTarget{Kind: kind, Name: name}, labels: map[string]string{serviceManager: "cluster-desk"}}
	fail := func(reason string) lbBinding { b.target.Reason = reason; return b }
	if lbWorkloadKind(kind) {
		return a.workloadBinding(b, "")
	}
	var p *pool.VirtualMachinePool
	var vm *virt.VirtualMachine
	switch kind {
	case "VirtualMachinePool":
		p = a.pools[name]
		if p == nil {
			return fail("Pool unavailable. Check its identity and list permission.")
		}
		b.target.UID = string(p.UID)
		b.target.Version = p.ResourceVersion
		t := p.Spec.VirtualMachineTemplate
		sel := p.Spec.Selector
		if p.UID == "" || p.ResourceVersion == "" || p.Labels[poolManager] != "true" || externallyManaged(p.ObjectMeta) || len(p.OwnerReferences) > 0 || t == nil || t.Spec.Template == nil || sel == nil || len(sel.MatchLabels) != 1 || len(sel.MatchExpressions) != 0 {
			return fail("Choose a standalone managed pool with its original selector.")
		}
		id := sel.MatchLabels[poolLabel]
		if id == "" || t.ObjectMeta.Labels[poolLabel] != id || t.Spec.Template.ObjectMeta.Labels[poolLabel] != id || !lbMasquerade(&t.Spec.Template.Spec) {
			return fail("Pool identity must reach the launcher template with primary masquerade networking.")
		}
		b.owner = m.OwnerReference{APIVersion: "pool.kubevirt.io/v1beta1", Kind: kind, Name: name, UID: p.UID}
		b.selector = maps.Clone(sel.MatchLabels)
		b.labels[poolLabel] = id
		ports, _ := podInterface(&t.Spec.Template.Spec)
		b.ports = append(b.ports, ports)
		desired := int32(1)
		if p.Spec.Replicas != nil {
			desired = *p.Spec.Replicas
		}
		b.target.Summary = fmt.Sprintf("%d desired · %s", desired, t.Spec.Template.Spec.Architecture)
		b.scaledToZero = desired == 0
		for _, other := range a.pools {
			if t := other.Spec.VirtualMachineTemplate; other.UID != p.UID && t != nil && (t.ObjectMeta.Labels[poolLabel] == id || t.Spec.Template != nil && t.Spec.Template.ObjectMeta.Labels[poolLabel] == id) {
				return fail("Conflicting pool template on " + other.Name)
			}
			if other.UID != p.UID && other.Spec.Selector != nil {
				match, e := m.LabelSelectorAsSelector(other.Spec.Selector)
				if e != nil || match.Matches(labels.Set(t.ObjectMeta.Labels)) {
					return fail("Conflicting pool selector on " + other.Name)
				}
			}
		}
		for _, v := range a.vms {
			owned := lbOwned(v, kind, p)
			if owned && v.Spec.Template != nil {
				ports, _ := podInterface(&v.Spec.Template.Spec)
				b.ports = append(b.ports, ports)
			}
			if !owned && v.Spec.Template != nil && v.Spec.Template.ObjectMeta.Labels[poolLabel] == id {
				return fail("Conflicting launcher template on " + v.Name)
			}
			if owned != (v.Labels[poolLabel] == id) || owned && (v.Spec.Template == nil || v.Spec.Template.ObjectMeta.Labels[poolLabel] != id || !lbMasquerade(&v.Spec.Template.Spec)) {
				return fail("Review conflicting VM membership on " + v.Name)
			}
		}
	case "VirtualMachine":
		vm = a.vms[name]
		if vm == nil || vm.UID == "" || vm.ResourceVersion == "" || vm.DeletionTimestamp != nil {
			return fail("VM unavailable.")
		}
		i := a.instances[name]
		q := guestServices{vm: *vm, name: name, instance: i}
		b.target.UID = string(vm.UID)
		b.target.Version = vm.ResourceVersion
		if i != nil {
			if !lbOwned(i, "VirtualMachine", vm) {
				return fail("Instance ownership changed.")
			}
			q.report.InstanceUID = string(i.UID)
			b.target.Instance = q.report.InstanceUID
		}
		temporary := i != nil && !persistent
		b.owner, b.selector = q.binding(temporary)
		b.labels[serviceVMLabel] = string(vm.UID)
		if reason := q.publishReason(); reason != "" {
			return fail(reason)
		}
		spec := &vm.Spec.Template.Spec
		b.target.Summary = "Persistent · follows the VM across starts"
		if temporary {
			spec = &i.Spec
			b.target.Summary = "Temporary · ends with this instance"
		} else if vm.Spec.Template.ObjectMeta.Labels[serviceVMLabel] != string(vm.UID) {
			if i != nil {
				return fail("Review the persistent identity in the VM source.")
			}
			b.template = vm
		}
		ports, ok := podInterface(spec)
		if !ok {
			return fail("Choose a supported primary pod interface.")
		}
		b.ports = append(b.ports, ports)
	default:
		return fail("Choose a VM or pool.")
	}
	sel := labels.SelectorFromSet(b.selector)
	for j := range a.pods {
		pod := &a.pods[j]
		if !sel.Matches(labels.Set(pod.Labels)) {
			if ref := m.GetControllerOf(pod); p != nil && ref != nil && ref.Kind == "VirtualMachineInstance" && pod.Labels["kubevirt.io"] == "virt-launcher" && pod.DeletionTimestamp == nil {
				if v := a.vms[ref.Name]; v != nil && lbOwned(v, kind, p) {
					return fail("Missing pool label on launcher " + pod.Name)
				}
			}
			continue
		}
		bad := "Unexpected matching pod " + pod.Name + ". Review its labels and owners."
		ref := m.GetControllerOf(pod)
		if ref == nil || ref.Kind != "VirtualMachineInstance" || pod.Labels["kubevirt.io"] != "virt-launcher" {
			return fail(bad)
		}
		i := a.instances[ref.Name]
		if i == nil || !lbOwned(pod, "VirtualMachineInstance", i) {
			return fail(bad)
		}
		v := a.vms[i.Name]
		if v == nil || !lbOwned(i, "VirtualMachine", v) || p != nil && (!lbOwned(v, "VirtualMachinePool", p) || !lbMasquerade(&i.Spec)) || vm != nil && v.UID != vm.UID {
			return fail(bad)
		}
		ports, ok := podInterface(&i.Spec)
		if !ok {
			return fail(bad)
		}
		b.ports = append(b.ports, ports)
		b.members = append(b.members, lbMember{Pod: pod.Name, PodUID: pod.UID, Owner: i.Name, OwnerUID: i.UID})
	}
	b.sortMembers()
	b.target.Summary += fmt.Sprintf(" · %d matching launchers", len(b.members))
	return b
}
func (s *Server) lbTargets(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns := r.PathValue("ns")
	if !s.permitWrite(r, "POST /api/v1/namespaces/{ns}/load-balancers") {
		return kube.E(403, "Choose a writable namespace.")
	}
	if !s.Modules.Enabled("workloads") && !s.Modules.Enabled("vms") {
		return kube.E(404, "Feature disabled.")
	}
	w.Header().Set("Cache-Control", "no-store")
	pods := s.targetPods(r.Context(), h, ns)
	out := client.LBTargets{Items: []client.LBTarget{}, Warnings: []string{}}
	if s.Modules.Enabled("workloads") {
		a, err := s.workloadInventory(r.Context(), h, ns, pods)
		if err != nil {
			out.Warnings = append(out.Warnings, lbInventoryWarning("Workload", err))
		}
		if a != nil {
			for _, kind := range []string{"Deployment", "StatefulSet"} {
				workloads := a.deployments
				if kind == "StatefulSet" {
					workloads = a.statefulSets
				}
				for _, name := range sortedSGKeys(workloads) {
					b := a.binding(kind, name, false)
					if err != nil {
						b.target.Reason = "Complete workload inventory is required to verify this selector."
					}
					out.Items = append(out.Items, b.target)
				}
			}
		}
	}
	if s.Modules.Enabled("vms") {
		a, err := s.guestInventory(r.Context(), h, ns, pods)
		if err != nil {
			out.Warnings = append(out.Warnings, lbInventoryWarning("VM", err))
		} else {
			out.Warnings = append(out.Warnings, a.warnings...)
			for _, name := range sortedSGKeys(a.pools) {
				b := a.binding("VirtualMachinePool", name, false)
				if len(b.members) == 0 && b.target.Reason == "" {
					b.target.Reason = "Start a replica to verify launcher membership first."
				}
				out.Items = append(out.Items, b.target)
			}
			for _, name := range sortedSGKeys(a.vms) {
				out.Items = append(out.Items, a.binding("VirtualMachine", name, false).target)
			}
		}
	}
	output(w, 200, out)
	return nil
}

func lbInventoryWarning(kind string, err error) string {
	var upstream *kube.Error
	if errors.As(err, &upstream) {
		switch upstream.Code {
		case http.StatusForbidden:
			return kind + " inventory access was denied. Check namespace list permissions."
		case http.StatusNotFound:
			return kind + " inventory API is unavailable."
		}
	}
	return kind + " inventory could not be read. Refresh and try again."
}

func lbExternal(s *v1.Service) bool {
	copy := s.ObjectMeta.DeepCopy()
	delete(copy.Labels, serviceManager)
	return externallyManaged(*copy)
}

var lbOwnershipConflict = kube.E(409, "External, changed or unsupported Service. Manage it at its source.")

func lbManageable(s *v1.Service) error {
	if s.UID == "" || s.ResourceVersion == "" || s.Labels[serviceManager] != "cluster-desk" || len(s.OwnerReferences) != 1 || lbExternal(s) || !lbSupported(s) {
		return lbOwnershipConflict
	}
	return nil
}

func (a *lbInventory) owned(s *v1.Service) (lbBinding, error) {
	if err := lbManageable(s); err != nil {
		return lbBinding{}, err
	}
	ref := s.OwnerReferences[0]
	kind := ref.Kind
	if kind == "VirtualMachineInstance" {
		kind = "VirtualMachine"
	}
	var b lbBinding
	if release := s.Labels[accessRelease]; release != "" && lbWorkloadKind(kind) {
		// A separate access Service can be withdrawn, never repurposed to
		// publish other ports through the ordinary Service editor.
		b = a.accessBinding(kind, ref.Name, release)
		if b.target.Reason == "" {
			b.target.Reason = "Withdraw this access Service and use Apps to publish a replacement."
		}
	} else {
		b = a.binding(kind, ref.Name, ref.Kind == "VirtualMachine")
	}
	if ref.UID == "" || ref.UID != b.owner.UID || ref.Kind != b.owner.Kind || ref.APIVersion != b.owner.APIVersion || ref.Controller != nil && *ref.Controller || len(b.selector) == 0 || !maps.Equal(s.Spec.Selector, b.selector) {
		return b, lbOwnershipConflict
	}
	for k, v := range b.labels {
		if s.Labels[k] != v {
			return b, lbOwnershipConflict
		}
	}
	return b, nil
}

// Pool deletion orphans children. A retained Service can expose later replicas.
func (s *Server) checkPoolServices(ctx context.Context, h *http.Client, p *pool.VirtualMachinePool) error {
	api, e := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if e != nil {
		return e
	}
	var conflict string
	e = scopedPages(ctx, p.Namespace, func(o m.ListOptions) ([]v1.Service, string, error) {
		l, e := api.Services(p.Namespace).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(svc *v1.Service) {
		for _, ref := range svc.OwnerReferences {
			if ref.UID == p.UID {
				conflict = svc.Name
			}
		}
		if len(svc.Spec.Selector) == 0 {
			return
		}
		if t := p.Spec.VirtualMachineTemplate; t != nil && t.Spec.Template != nil {
			launcher := maps.Clone(t.Spec.Template.ObjectMeta.Labels)
			if launcher == nil {
				launcher = map[string]string{}
			}
			launcher["kubevirt.io"] = "virt-launcher"
			if labels.SelectorFromSet(svc.Spec.Selector).Matches(labels.Set(launcher)) {
				conflict = svc.Name
			}
		}
		if p.Spec.Selector != nil && svc.Spec.Selector[poolLabel] != "" && svc.Spec.Selector[poolLabel] == p.Spec.Selector.MatchLabels[poolLabel] {
			conflict = svc.Name
		}
	})
	if e != nil {
		return e
	}
	if conflict != "" {
		return kube.E(409, "Withdraw or retarget Service "+conflict+" at its source before deleting this pool.")
	}
	return nil
}
