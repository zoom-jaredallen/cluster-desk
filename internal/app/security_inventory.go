package app

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	networking "k8s.io/client-go/kubernetes/typed/networking/v1"
	virt "kubevirt.io/api/core/v1"
)

type sgGuestInfo struct {
	vm        *virt.VirtualMachine
	instance  *virt.VirtualMachineInstance
	launchers []core.Pod
}
type sgInventory struct {
	dynamic            dynamic.Interface
	providers          map[string]sgProvider
	secondary          map[string]*netv1.NetworkPolicy
	base               string
	caller             *http.Client
	network            *networking.NetworkingV1Client
	guests             map[string]*sgGuestInfo
	interfaces         map[client.SGMember]client.SGInterface
	policies           map[string]*netv1.NetworkPolicy
	warnings, blockers []string
}

func sgPages[T any](read func(meta.ListOptions) ([]T, string, error), visit func(*T)) error {
	opts := meta.ListOptions{Limit: 40}
	for {
		items, next, err := read(opts)
		if err != nil {
			return kube.SDKError(err)
		}
		for j := range items {
			visit(&items[j])
		}
		if next == "" {
			return nil
		}
		opts.Continue = next
	}
}
func readSGInventory(ctx context.Context, base string, c *http.Client, clients *kube.Clients, scopes []string) (*sgInventory, error) {
	kv, err := kube.Core(base, c)
	if err != nil {
		return nil, err
	}
	network, err := clients.NetworkingV1()
	if err != nil {
		return nil, err
	}
	api, err := clients.CoreV1()
	if err != nil {
		return nil, err
	}
	inv := &sgInventory{base: base, caller: c, network: network, guests: map[string]*sgGuestInfo{}, interfaces: map[client.SGMember]client.SGInterface{}, policies: map[string]*netv1.NetworkPolicy{}}
	if err := inv.loadProviders(ctx, clients, scopes); err != nil {
		return nil, err
	}
	instances := map[types.UID]*sgGuestInfo{}
	for _, ns := range scopes {
		err = sgPages(func(o meta.ListOptions) ([]virt.VirtualMachine, string, error) {
			l, e := kv.VirtualMachines(ns).List(ctx, o)
			if e != nil {
				return nil, "", e
			}
			return l.Items, l.Continue, nil
		}, func(vm *virt.VirtualMachine) {
			if vm.Spec.Template != nil && vm.UID != "" {
				inv.guests[string(vm.UID)] = &sgGuestInfo{vm: vm}
			}
		})
		if err != nil {
			return nil, err
		}
		err = sgPages(func(o meta.ListOptions) ([]virt.VirtualMachineInstance, string, error) {
			l, e := kv.VirtualMachineInstances(ns).List(ctx, o)
			if e != nil {
				return nil, "", e
			}
			return l.Items, l.Continue, nil
		}, func(v *virt.VirtualMachineInstance) {
			owner := meta.GetControllerOf(v)
			if owner == nil || owner.Kind != "VirtualMachine" {
				return
			}
			if g := inv.guests[string(owner.UID)]; g != nil && g.vm.Namespace == v.Namespace && g.vm.Name == v.Name {
				g.instance = v
				instances[v.UID] = g
			}
		})
		if err != nil {
			return nil, err
		}
		// Include every labelled pod so a copied or unrelated identity is visible.
		seen := map[types.UID]bool{}
		for _, selector := range []string{"kubevirt.io=virt-launcher", sgGuest, sgSecondary} {
			err = sgPages(func(o meta.ListOptions) ([]core.Pod, string, error) {
				o.LabelSelector = selector
				l, e := api.Pods(ns).List(ctx, o)
				if e != nil {
					return nil, "", e
				}
				return l.Items, l.Continue, nil
			}, func(p *core.Pod) {
				if seen[p.UID] || p.Status.Phase == core.PodSucceeded || p.Status.Phase == core.PodFailed {
					return
				}
				seen[p.UID] = true
				var g *sgGuestInfo
				if owner := meta.GetControllerOf(p); owner != nil && owner.Kind == "VirtualMachineInstance" {
					g = instances[owner.UID]
				}
				for _, key := range []string{sgGuest, sgSecondary} {
					if id, ok := p.Labels[key]; ok && (g == nil || id != string(g.vm.UID) || g.vm.Namespace != p.Namespace) {
						inv.blockers = append(inv.blockers, "Unexpected membership label on "+p.Namespace+"/"+p.Name+".")
					}
				}
				if g != nil {
					g.launchers = append(g.launchers, core.Pod{ObjectMeta: p.ObjectMeta, Status: core.PodStatus{Phase: p.Status.Phase}})
				}
			})
			if err != nil {
				return nil, err
			}
		}
		err = sgPages(func(o meta.ListOptions) ([]netv1.NetworkPolicy, string, error) {
			l, e := network.NetworkPolicies(ns).List(ctx, o)
			if e != nil {
				return nil, "", e
			}
			return l.Items, l.Continue, nil
		}, func(p *netv1.NetworkPolicy) { inv.policies[p.Namespace+"/"+p.Name] = p })
		if err != nil {
			return nil, err
		}
	}
	attachments := map[string]string{}
	for _, g := range inv.guests {
		vm := g.vm
		for _, iface := range guestInterfaces(g, inv.policies) {
			if iface.Attachment != "" {
				name := strings.Split(iface.Attachment, "/")
				if len(name) == 2 && kube.Label(name[0]) && kube.Name(name[1]) && (scopes[0] == "" || slices.Contains(scopes, name[0])) {
					if _, read := attachments[iface.Attachment]; !read {
						uid := ""
						dynamic, e := clients.Dynamic()
						if e == nil {
							resource := sgNAD
							obj, e := dynamic.Resource(resource).Namespace(name[0]).Get(ctx, name[1], meta.GetOptions{})
							if e == nil && obj.GetDeletionTimestamp() == nil {
								uid = string(obj.GetUID())
							}
						}
						attachments[iface.Attachment] = uid
					}
				}
				iface.Member.AttachmentUID = attachments[iface.Attachment]
				if pin, ok := inv.providers[iface.Attachment]; ok && strings.HasPrefix(iface.Attachment, vm.Namespace+"/") {
					iface.Provider = "unknown"
					iface.Status = "Review attachment"
					iface.Detail = "Check the pinned attachment and select a single secondary bridge interface."
					if pin.UID == iface.Member.AttachmentUID && bridgeAttachment(&vm.Spec.Template.Spec, vm.Namespace, iface.Member.Network, iface.Attachment) {
						iface.Provider = sgMulti
						iface.Status = "Provider configured"
						iface.Detail = "MultiNetworkPolicy targets this attachment only. Verify guest traffic separately."
					}
				}
				if iface.Member.AttachmentUID == "" {
					iface.Provider = "unknown"
					iface.Status = "Attachment unavailable"
					iface.Detail = "Check attachment identity and namespace permissions."
				}
			}
			inv.interfaces[iface.Member] = iface
		}
		if uid, ok := vm.Spec.Template.ObjectMeta.Labels[sgGuest]; ok && uid != string(vm.UID) {
			inv.blockers = append(inv.blockers, "Foreign membership label on "+vm.Namespace+"/"+vm.Name+".")
		}
	}
	return inv, nil
}

func guestInterfaces(g *sgGuestInfo, policies map[string]*netv1.NetworkPolicy) []client.SGInterface {
	vm := g.vm
	spec := vm.Spec.Template.Spec
	networks := spec.Networks
	implicit := len(networks) == 0 && len(spec.Domain.Devices.Interfaces) == 0 && (spec.Domain.Devices.AutoattachPodInterface == nil || *spec.Domain.Devices.AutoattachPodInterface)
	if implicit {
		networks = []virt.Network{{Name: "default", NetworkSource: virt.NetworkSource{Pod: &virt.PodNetwork{}}}}
	}
	var out []client.SGInterface
	for _, n := range networks {
		row := client.SGInterface{Member: client.SGMember{Namespace: vm.Namespace, Vm: vm.Name, UID: string(vm.UID), Network: n.Name}, Architecture: spec.Architecture, Binding: "Unknown", Provider: "unknown", Status: "Unsupported binding", Detail: "Confirm the guest network and binding before assigning a provider.", Policies: []string{}}
		if g.instance != nil && g.instance.Spec.Architecture != "" {
			row.Architecture = g.instance.Spec.Architecture
		}
		masquerade := false
		for _, nic := range spec.Domain.Devices.Interfaces {
			if nic.Name != n.Name || nic.State == "absent" {
				continue
			}
			switch {
			case nic.Masquerade != nil:
				masquerade = true
				row.Binding = "Masquerade"
			case nic.Bridge != nil:
				row.Binding = "Bridge"
			case nic.SRIOV != nil:
				row.Binding = "SR-IOV"
			case nic.Binding != nil:
				row.Binding = nic.Binding.Name
			}
		}
		switch {
		case n.Multus != nil:
			row.Attachment = n.Multus.NetworkName
			if !strings.Contains(row.Attachment, "/") {
				row.Attachment = vm.Namespace + "/" + row.Attachment
			}
			row.Provider = "multus"
			row.Status = "External provider required"
			row.Detail = "Intent only. This Multus path has no qualified enforcement provider."
		case n.Pod != nil:
			if implicit {
				row.Binding = "Automatic"
				row.Detail = "Select an explicit masquerade binding on the pod network before assigning a primary group."
			}
			if masquerade {
				row.Provider = "primary"
				row.Status = "Eligible"
				row.Detail = "Kubernetes NetworkPolicy targets the primary launcher path. Traffic enforcement is unverified."
			}
			// Show policies selecting actual launchers, including independent allowances.
			row.Policies = matchingPolicies(g, policies, func(*netv1.NetworkPolicy) bool { return true })
		}
		out = append(out, row)
	}
	return out
}

func matchingPolicies(g *sgGuestInfo, policies map[string]*netv1.NetworkPolicy, include func(*netv1.NetworkPolicy) bool) []string {
	names := []string{}
	for _, p := range policies {
		if p.Namespace != g.vm.Namespace || !include(p) {
			continue
		}
		selector, err := meta.LabelSelectorAsSelector(&p.Spec.PodSelector)
		if err != nil {
			continue
		}
		if slices.ContainsFunc(g.launchers, func(pod core.Pod) bool { return selector.Matches(labels.Set(pod.Labels)) }) {
			names = append(names, p.Name)
		}
	}
	slices.Sort(names)
	return names
}
