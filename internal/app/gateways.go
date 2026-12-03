package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"unicode"

	"clusterdesk.local/clusterdesk/internal/inventory"
	"clusterdesk.local/clusterdesk/internal/kube"
)

type guestKey struct{ namespace, name, uid string }
type gateway struct{ Namespace, Name, UID, SSH, RDP string }
type Gateways map[guestKey]gateway

// Links are public connection locators within the VM inventory. Authorization
// for the guest session belongs to the independently authenticated gateway.
func validGateway(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || len(raw) > 2048 {
		return false
	}
	return !strings.ContainsAny(raw, "\\?") && !strings.ContainsAny(u.Fragment, "?\\") && strings.IndexFunc(raw, unicode.IsSpace) < 0
}

func ParseGateways(raw string) (Gateways, error) {
	if raw == "" {
		return nil, nil
	}
	invalid := errors.New("invalid CLUSTERDESK_GUEST_GATEWAYS: supply unique namespace, name, uid and public HTTPS connection links without credentials or query parameters")
	var entries []gateway
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&entries) != nil || entries == nil || d.Decode(new(any)) != io.EOF {
		return nil, invalid
	}
	out := make(Gateways, len(entries))
	for _, g := range entries {
		k := guestKey{g.Namespace, g.Name, g.UID}
		_, duplicate := out[k]
		if duplicate || !kube.Label(g.Namespace) || !kube.Name(g.Name) || g.UID == "" || (g.SSH == "" && g.RDP == "") || !validGateway(g.SSH) || !validGateway(g.RDP) {
			return nil, invalid
		}
		out[k] = g
	}
	return out, nil
}
func (links Gateways) apply(vms []inventory.VM) {
	if len(links) == 0 {
		return
	}
	for i := range vms {
		v := &vms[i]
		if v.Status != "Running" {
			continue
		}
		g := links[guestKey{v.Namespace, v.Name, v.UID}]
		v.SSHGateway, v.RDPGateway = g.SSH, g.RDP
	}
}
