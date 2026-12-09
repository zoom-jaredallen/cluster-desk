package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"sort"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/virtualnet"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Keep unknown device fields visible to the removal guard. Never serialize the
// projected VM back to Kubernetes.
type networkVM struct {
	Metadata struct {
		UID, ResourceVersion, DeletionTimestamp string
		Labels                                  map[string]string
		OwnerReferences                         []struct{ Controller bool }
	}
	Status struct {
		PrintableStatus                       string
		Created, Ready                        bool
		StateChangeRequests                   []json.RawMessage
		RestoreInProgress, SnapshotInProgress *string
	}
	Spec struct {
		RunStrategy              string
		Running                  *bool
		Instancetype, Preference *json.RawMessage
		Template                 struct{ Spec networkSpec }
	}
}
type networkSpec struct {
	Affinity *core.Affinity
	Networks []map[string]any
	Domain   struct {
		Devices struct {
			Interfaces             []map[string]any
			AutoattachPodInterface *bool
		}
	}
}

type attachmentObject struct {
	Metadata struct {
		Namespace, Name, UID, ResourceVersion, DeletionTimestamp string
		Annotations                                              map[string]string
	}
	Spec struct{ Config string }
}

func (a attachmentObject) available(ns string) bool {
	m := a.Metadata
	return m.Namespace == ns && kube.Name(m.Name) && m.UID != "" && m.ResourceVersion != "" && m.DeletionTimestamp == ""
}

// Project only the first CNI plugin and its allocation provider. A chained
// definition may contain credentials and unrelated node configuration.
func pluginSummary(config string) (string, string) {
	type plugin struct {
		Type string
		IPAM struct{ Type string }
	}
	var c struct {
		plugin
		Plugins []plugin
	}
	if json.Unmarshal([]byte(config), &c) != nil {
		return "", ""
	}
	p := c.plugin
	if len(c.Plugins) > 0 {
		p = c.Plugins[0]
	}
	short := func(v string) string {
		if len(v) <= 63 && kube.Name(v) {
			return v
		}
		return ""
	}
	return short(p.Type), short(p.IPAM.Type)
}

func discoverAttachments(ctx context.Context, c *http.Client, uri, ns string, out *client.VMNetworks) {
	var list struct{ Items []attachmentObject }
	if err := kube.JSON(ctx, c, "GET", uri, "", nil, &list); err != nil {
		out.DiscoveryWarning = "Could not list network attachments. Check that Multus is installed and you have permission to list NetworkAttachmentDefinitions in this namespace."
		return
	}
	for _, a := range list.Items {
		if a.available(ns) {
			m := a.Metadata
			plugin, ipam := pluginSummary(a.Spec.Config)
			out.Attachments = append(out.Attachments, client.NetworkAttachment{Name: m.Name, UID: m.UID, ResourceVersion: m.ResourceVersion, Plugin: plugin, Ipam: ipam})
		}
	}
	sort.Slice(out.Attachments, func(i, j int) bool { return out.Attachments[i].Name < out.Attachments[j].Name })
}

func (vm *networkVM) checkStopped(ctx context.Context, c *http.Client, base, ns, name string) error {
	spec, status := vm.Spec, vm.Status
	halted := spec.RunStrategy == "Manual" || spec.RunStrategy == "Halted" || spec.RunStrategy == "" && spec.Running != nil && !*spec.Running
	busy := len(status.StateChangeRequests) > 0 || status.RestoreInProgress != nil || status.SnapshotInProgress != nil
	if !halted || busy || vm.Metadata.DeletionTimestamp != "" || status.PrintableStatus != "Stopped" || status.Created || status.Ready {
		return kube.E(409, "Stop the VM and wait for pending operations to finish. Use a Halted or Manual run strategy.")
	}
	err := kube.CheckInstance(ctx, c, base, ns, name)
	if err == nil {
		return kube.E(409, "Wait for the VM instance to stop.")
	}
	var upstream *kube.Error
	if errors.As(err, &upstream) && upstream.Code == 404 {
		return nil
	}
	return err
}

func networkString(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func onlyNetworkFields(m map[string]any, fields ...string) bool {
	for key := range m {
		if !slices.Contains(fields, key) {
			return false
		}
	}
	return true
}

func describeInterface(ns string, nic, net map[string]any) client.VMInterface {
	row := client.VMInterface{
		Name:       networkString(nic, "name"),
		Model:      networkString(nic, "model"),
		MacAddress: networkString(nic, "macAddress"),
		Binding:    "Cluster default",
		Network:    "Unknown network",
	}
	for _, kind := range []string{"bridge", "masquerade", "sriov", "passtBinding", "passt", "slirp", "macvtap"} {
		if nic[kind] != nil {
			row.Binding = kind
		}
	}
	if plugin, ok := nic["binding"].(map[string]any); ok {
		row.Binding = "Plugin " + networkString(plugin, "name")
	}
	multus, _ := net["multus"].(map[string]any)
	ref := networkString(multus, "networkName")
	if net["pod"] != nil {
		row.Primary = true
		row.Network = "Pod network"
	} else if multus != nil {
		row.Primary = multus["default"] == true
		row.Network = ref
		if !strings.Contains(ref, "/") {
			row.Network = ns + "/" + ref
		}
	}
	bridge, ok := nic["bridge"].(map[string]any)
	switch {
	case row.Primary:
		row.Reason = "Default network"
	case !kube.Name(strings.TrimPrefix(ref, ns+"/")):
		row.Reason = "Only secondary Multus networks in this namespace can be removed."
	case nic["bootOrder"] != nil:
		row.Reason = "Clear this interface’s boot priority before removing it."
	case !ok || len(bridge) != 0 ||
		!onlyNetworkFields(nic, "name", "bridge", "model", "macAddress") ||
		!onlyNetworkFields(net, "name", "multus") ||
		!onlyNetworkFields(multus, "networkName", "default"):
		row.Reason = "Manage this binding or its advanced options in the VM manifest."
	default:
		row.Removable = true
	}
	return row
}

// Match by name because KubeVirt does not require the two arrays to have the
// same order. Reject ambiguous layouts before using either index for a patch.
func (vm *networkVM) inventory(ns string) (client.VMNetworks, map[string]int) {
	spec := vm.Spec.Template.Spec
	devices := spec.Domain.Devices
	out := client.VMNetworks{
		ResourceVersion: vm.Metadata.ResourceVersion,
		Interfaces:      []client.VMInterface{},
		Attachments:     []client.NetworkAttachment{},
	}
	indices := map[string]int{}
	seen := map[string]bool{}
	valid := len(devices.Interfaces) == len(spec.Networks)
	for i, n := range spec.Networks {
		name := networkString(n, "name")
		if _, exists := indices[name]; exists || name == "" {
			valid = false
		}
		indices[name] = i
	}
	primary := 0
	for _, nic := range devices.Interfaces {
		name := networkString(nic, "name")
		var net map[string]any
		if i, ok := indices[name]; ok && !seen[name] {
			net = spec.Networks[i]
		} else {
			valid = false
		}
		seen[name] = true
		row := describeInterface(ns, nic, net)
		if row.Primary {
			primary++
		}
		out.Interfaces = append(out.Interfaces, row)
	}
	if !valid {
		out.ReadOnlyReason = "Resolve unmatched or duplicate network and interface names in the VM manifest."
	} else if primary == 0 && len(out.Interfaces) > 0 && allLAN(out.Interfaces) {
		// Keep the first LAN adapter. Never remove the last guest path or
		// accidentally enable an implicit pod network on the next boot.
		out.Interfaces[0].Removable = false
		out.Interfaces[0].Reason = "First LAN adapter. Keep one guest interface."
	} else if primary != 1 {
		out.ReadOnlyReason = "Editing requires one explicit default network and its matching interface."
		if len(spec.Networks) == 0 && (devices.AutoattachPodInterface == nil || *devices.AutoattachPodInterface) {
			out.Interfaces = append(out.Interfaces, client.VMInterface{Name: "default", Network: "Pod network", Binding: "Cluster default", Primary: true, Reason: "Implicit default network"})
		}
	}
	if vm.Spec.Instancetype != nil || vm.Spec.Preference != nil {
		out.ReadOnlyReason = "VMs with an instance type or preference require network changes in the manifest."
	}
	for _, owner := range vm.Metadata.OwnerReferences {
		if owner.Controller {
			out.ReadOnlyReason = "Manage networking through the VM’s controller."
		}
	}
	if vm.Metadata.Labels["kustomize.toolkit.fluxcd.io/name"] != "" || vm.Metadata.Labels["helm.toolkit.fluxcd.io/name"] != "" {
		out.ReadOnlyReason = "Flux manages this VM. Change its network interfaces in Git."
	}
	return out, indices
}

func (s *Server) vmNetworks(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	uid := r.Header.Get("X-ClusterDesk-VM-UID")
	if uid == "" {
		return kube.E(400, "Select a VM with a known UID")
	}
	var change client.VMNetworkChange
	if r.Method == http.MethodPatch {
		if err := decode(w, r, &change); err != nil {
			return err
		}
		if change.ResourceVersion == "" || change.Name == "" || (change.Action == "add" && !kube.Label(change.Name)) {
			return kube.E(400, "Provide the VM revision and a valid interface name")
		}
		switch change.Action {
		case "add":
			if !slices.Contains([]string{"", "virtio", "e1000", "e1000e"}, change.Model) {
				return kube.E(400, "Choose a supported adapter model.")
			}
			if change.MacAddress != "" {
				mac, err := net.ParseMAC(change.MacAddress)
				if err != nil || len(mac) != 6 || mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" {
					return kube.E(400, "Provide a six-byte unicast MAC address.")
				}
				change.MacAddress = mac.String()
			}
			if !kube.Name(change.Attachment) || change.AttachmentUID == "" || change.AttachmentVersion == "" {
				return kube.E(400, "Select a network attachment in this namespace with a known UID and revision")
			}
		case "remove":
			if change.Model != "" || change.MacAddress != "" || change.Attachment != "" || change.AttachmentUID != "" || change.AttachmentVersion != "" {
				return kube.E(400, "Remove an interface by name only")
			}
		default:
			return kube.E(400, "Choose add or remove")
		}
	}
	ns, name := r.PathValue("ns"), r.PathValue("name")

	definitions := s.Cluster.Base + "/apis/k8s.cni.cncf.io/v1/namespaces/" + ns + "/network-attachment-definitions"
	var vm networkVM
	if err := kube.ReadVM(r.Context(), c, s.Cluster.Base, ns, name, &vm); err != nil {
		return err
	}
	version := vm.Metadata.ResourceVersion
	if uid != vm.Metadata.UID || version == "" || change.ResourceVersion != "" && change.ResourceVersion != version {
		return kube.E(409, "The VM changed. Refresh networks and review the current configuration.")
	}
	out, indices := vm.inventory(ns)
	if out.ReadOnlyReason == "" && s.Writes {
		if err := vm.checkStopped(r.Context(), c, s.Cluster.Base, ns, name); err != nil {
			if r.Method == http.MethodPatch {
				return err
			}
			out.ReadOnlyReason = "Could not verify a stopped VM. Check VM instance access."
			var upstream *kube.Error
			if errors.As(err, &upstream) && upstream.Code == 409 {
				out.ReadOnlyReason = upstream.Message
			}
		}
	}
	if r.Method != http.MethodPatch {
		if !s.Writes {
			out.ReadOnlyReason = "This Cluster Desk instance is read-only."
		}
		discoverAttachments(r.Context(), c, definitions, ns, &out)
		output(w, 200, out)
		return nil
	}
	if out.ReadOnlyReason != "" {
		return kube.E(422, out.ReadOnlyReason)
	}
	patch := []settingsOp{{"test", "/metadata/uid", uid}, {"test", "/metadata/resourceVersion", version}}
	const nets = "/spec/template/spec/networks/"
	const interfaces = domainPath + "devices/interfaces/"
	if change.Action == "add" {
		if _, exists := indices[change.Name]; exists {
			return kube.E(409, "This interface name is already in use")
		}
		if change.MacAddress != "" {
			for _, nic := range out.Interfaces {
				mac, err := net.ParseMAC(nic.MacAddress)
				if err == nil && mac.String() == change.MacAddress {
					return kube.E(409, "This MAC address is already assigned to another interface on the VM.")
				}
			}
		}
		var a attachmentObject
		if err := kube.JSON(r.Context(), c, "GET", definitions+"/"+change.Attachment, "", nil, &a); err != nil {
			return err
		}
		if !a.available(ns) || a.Metadata.Name != change.Attachment || a.Metadata.UID != change.AttachmentUID || a.Metadata.ResourceVersion != change.AttachmentVersion {
			return kube.E(409, "The network attachment changed. Refresh networks and select it again.")
		}
		if hosts := a.Metadata.Annotations[virtualnet.Hosts]; hosts != "" && !pinnedTo(vm.Spec.Template.Spec.Affinity, strings.Split(hosts, ",")) {
			return kube.E(409, "This bridge lists specific hosts. Pin the VM to an allowed node before attaching it.")
		}
		network := map[string]any{"name": change.Name, "multus": map[string]string{"networkName": change.Attachment}}
		nic := map[string]any{"name": change.Name, "bridge": struct{}{}}
		if change.Model != "" {
			nic["model"] = change.Model
		}
		if change.MacAddress != "" {
			nic["macAddress"] = change.MacAddress
		}
		patch = append(patch,
			settingsOp{"add", nets + "-", network},
			settingsOp{"add", interfaces + "-", nic},
		)
	} else {
		index, ok := indices[change.Name]
		if !ok {
			return kube.E(404, "Interface not found")
		}
		i := slices.IndexFunc(out.Interfaces, func(row client.VMInterface) bool { return row.Name == change.Name })
		if i < 0 {
			return kube.E(422, "Interface has no matching network")
		}
		if !out.Interfaces[i].Removable {
			return kube.E(422, out.Interfaces[i].Reason)
		}
		patch = append(patch,
			settingsOp{"remove", fmt.Sprint(nets, index), nil},
			settingsOp{"remove", fmt.Sprint(interfaces, i), nil},
		)
	}
	if err := kube.PatchVM(r.Context(), c, s.Cluster.Base, ns, name, types.JSONPatchType, patch); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func allLAN(rows []client.VMInterface) bool {
	for _, r := range rows {
		if r.Binding != "bridge" || !strings.Contains(r.Network, "/") {
			return false
		}
	}
	return true
}
func pinnedTo(a *core.Affinity, hosts []string) bool {
	if a == nil || a.NodeAffinity == nil || a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution == nil {
		return false
	}
	terms := a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	for _, term := range terms {
		ok := false
		for _, f := range term.MatchFields {
			if f.Key == "metadata.name" && f.Operator == core.NodeSelectorOpIn && len(f.Values) == 1 && slices.Contains(hosts, f.Values[0]) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return len(terms) > 0
}
