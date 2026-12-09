// Package virtualnet projects the safe subset of Multus definitions used for guest bridges.
package virtualnet

import (
	"encoding/json"
	"net/netip"
	"regexp"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const Subnet = "clusterdesk.local/lan-subnet"
const Hosts = "clusterdesk.local/bridge-hosts"

var device = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,14}$`)

func ValidBridge(s string) bool { return device.MatchString(s) && s != "lo" && s != "." && s != ".." }
func ValidMetadata(subnet string, hosts []string) bool {
	if subnet != "" {
		p, e := netip.ParsePrefix(subnet)
		if e != nil || p.Masked().String() != subnet {
			return false
		}
	}
	seen := map[string]bool{}
	for _, n := range hosts {
		if !kube.Name(n) || seen[n] {
			return false
		}
		seen[n] = true
	}
	return true
}

type Definition struct {
	APIVersion string          `json:"apiVersion"`
	Kind       string          `json:"kind"`
	Metadata   meta.ObjectMeta `json:"metadata"`
	Spec       struct {
		Config string `json:"config"`
	} `json:"spec"`
}
type plugin struct {
	Type, Bridge string
	Vlan         *int
	VlanTrunk    []json.RawMessage
	IPAM         struct{ Type string }
}

func Describe(obj *Definition) client.BridgeNetwork {
	m := obj.Metadata
	row := client.BridgeNetwork{Name: m.Name, Namespace: m.Namespace, UID: string(m.UID), ResourceVersion: m.ResourceVersion}
	if f := m.Labels["kustomize.toolkit.fluxcd.io/name"]; f != "" {
		row.FluxOwner = m.Labels["kustomize.toolkit.fluxcd.io/namespace"] + "/" + f
	}
	if f := m.Labels["helm.toolkit.fluxcd.io/name"]; f != "" {
		row.FluxOwner = m.Labels["helm.toolkit.fluxcd.io/namespace"] + "/" + f
	}
	row.Subnet = m.Annotations[Subnet]
	if hosts := m.Annotations[Hosts]; hosts != "" {
		row.Hosts = strings.Split(hosts, ",")
	}
	if !ValidMetadata(row.Subnet, row.Hosts) {
		row.Subnet = ""
		row.Hosts = nil
		row.Issue = "Invalid subnet or host declaration"
	}
	var c struct {
		plugin
		Plugins []plugin
	}
	if json.Unmarshal([]byte(obj.Spec.Config), &c) != nil {
		row.Issue = "Cannot read network configuration"
		return row
	}
	p := c.plugin
	if len(c.Plugins) > 0 {
		p = c.Plugins[0]
	}
	if kube.Name(p.Type) {
		row.Plugin = p.Type
	}
	if kube.Name(p.IPAM.Type) {
		row.Ipam = p.IPAM.Type
	}
	switch {
	case m.DeletionTimestamp != nil:
		row.Issue = "Definition is being removed"
	case p.Type != "bridge" || !ValidBridge(p.Bridge):
		row.Issue = "Requires an explicit Linux bridge"
	case len(p.VlanTrunk) > 0 || p.Vlan != nil && (*p.Vlan < 0 || *p.Vlan > 4094):
		row.Issue = "Unsupported VLAN configuration"
	default:
		row.Bridge = p.Bridge
		row.Vlan = p.Vlan
		if p.IPAM.Type != "" {
			row.Issue = "This network delegates addressing to CNI. Use a guest-addressed bridge."
		}
	}
	return row
}
