package storage

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"slices"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/virtualnet"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	virt "kubevirt.io/api/core/v1"
)

// Keep the paged collision check independent of disk, firmware and cloud-init payloads.
type macProjection struct {
	Domain struct {
		Devices struct{ Interfaces []struct{ MacAddress string } }
	}
}

func (in VMCreate) guestDHCP() bool {
	p := in.NetworkPlan
	return p != nil && p.Dhcp != nil && *p.Dhcp
}

func (in VMCreate) verifyNetworks(ctx context.Context, c *http.Client, base, ns string, iso bool) error {
	p := in.NetworkPlan
	if p == nil {
		return nil
	}
	if !p.Acknowledge || len(p.Adapters) == 0 || (p.Mode != "lan" && p.Mode != "dual") {
		return kube.E(400, "Review the LAN adapters and confirm host connectivity.")
	}
	if in.guestDHCP() && (iso || p.Mode != "lan" || len(p.Adapters) != 1 || p.Adapters[0].MacAddress == "") {
		return kube.E(400, "First-boot DHCP needs a cloud-init disk and one LAN adapter with a fixed MAC.")
	}
	api, err := kube.NewClients(base, c).Dynamic()
	if err != nil {
		return err
	}
	defs := api.Resource(schema.GroupVersionResource{Group: "k8s.cni.cncf.io", Version: "v1", Resource: "network-attachment-definitions"}).Namespace(ns)
	names := map[string]bool{"default": p.Mode == "dual"}
	macs := map[string]bool{}
	for i := range p.Adapters {
		a := &p.Adapters[i]
		if !kube.Label(a.Name) || names[a.Name] || !kube.Name(a.Attachment) || a.UID == "" || a.ResourceVersion == "" || !slices.Contains([]string{"", "virtio", "e1000", "e1000e"}, a.Model) {
			return kube.E(400, "Choose current namespace networks, unique interface names and supported adapters.")
		}
		names[a.Name] = true
		if a.MacAddress != "" {
			mac, e := net.ParseMAC(a.MacAddress)
			if e != nil || len(mac) != 6 || mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" || macs[mac.String()] {
				return kube.E(400, "Use a unique six-byte unicast MAC for each adapter.")
			}
			a.MacAddress = mac.String()
			macs[a.MacAddress] = true
		}
		u, e := defs.Get(ctx, a.Attachment, meta.GetOptions{})
		if e != nil {
			return kube.SDKError(e)
		}
		var obj virtualnet.Definition
		if runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &obj) != nil {
			return kube.E(502, "Could not read the selected network.")
		}
		row := virtualnet.Describe(&obj)
		if row.Namespace != ns || row.Name != a.Attachment || row.UID != a.UID || row.ResourceVersion != a.ResourceVersion || row.Issue != "" {
			return kube.E(409, "Network changed or is incompatible. Refresh networks and select the bridge again.")
		}
		if len(row.Hosts) > 0 && (in.Placement == nil || !slices.Contains(row.Hosts, in.Placement.Node)) {
			return kube.E(409, "Choose a reviewed host listed for every restricted bridge.")
		}
	}
	if len(macs) == 0 {
		return nil
	}
	// Check configured addresses even on halted guests. This cannot reserve an
	// address on the physical LAN or prevent concurrent allocations.
	path := base + "/apis/kubevirt.io/v1/namespaces/" + ns + "/virtualmachines?limit=100&continue="
	for cursor := ""; ; {
		var page struct {
			Metadata meta.ListMeta
			Items    []struct {
				Spec struct{ Template struct{ Spec macProjection } }
			}
		}
		if err := kube.JSON(ctx, c, "GET", path+url.QueryEscape(cursor), "", nil, &page); err != nil {
			return err
		}
		if page.Items == nil {
			return kube.E(502, "Cannot check existing VM MAC addresses.")
		}
		for _, v := range page.Items {
			for _, nic := range v.Spec.Template.Spec.Domain.Devices.Interfaces {
				mac, e := net.ParseMAC(nic.MacAddress)
				if e == nil && macs[mac.String()] {
					return kube.E(409, "Another VM in this namespace already uses this MAC address.")
				}
			}
		}
		cursor = page.Metadata.Continue
		if cursor == "" {
			return nil
		}
	}
}

// A LAN-only guest omits the pod NIC. Multus still supplies a secondary
// launcher attachment. Setting multus.default would replace the pod CNI.
func (in VMCreate) configureNetworks(g *virt.VirtualMachineInstanceSpec) string {
	p := in.NetworkPlan
	if p == nil {
		return ""
	}
	if p.Mode == "lan" {
		g.Networks = nil
		g.Domain.Devices.Interfaces = nil
		g.Domain.Devices.AutoattachPodInterface = new(false)
	}
	for _, a := range p.Adapters {
		g.Networks = append(g.Networks, virt.Network{Name: a.Name, NetworkSource: virt.NetworkSource{Multus: &virt.MultusNetwork{NetworkName: a.Attachment}}})
		g.Domain.Devices.Interfaces = append(g.Domain.Devices.Interfaces, virt.Interface{Name: a.Name, Model: a.Model, MacAddress: a.MacAddress, InterfaceBindingMethod: virt.InterfaceBindingMethod{Bridge: &virt.InterfaceBridge{}}})
	}
	if !in.guestDHCP() {
		return ""
	}
	data, _ := json.Marshal(map[string]any{"version": 2, "ethernets": map[string]any{"lan": map[string]any{"match": map[string]string{"macaddress": p.Adapters[0].MacAddress}, "dhcp4": true}}})
	return string(data)
}

// Cloud images can match networking to the first boot MAC. Keep it on the
// VM template so a replacement instance gets the same address.
func podInterface() virt.Interface {
	nic := virt.DefaultMasqueradeNetworkInterface()
	mac := make(net.HardwareAddr, 6)
	rand.Read(mac)
	mac[0] = (mac[0] & 0xfc) | 0x02 // Locally administered unicast.
	nic.MacAddress = mac.String()
	return *nic
}
