package app

import (
	"encoding/json"
	"io"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/util/validation"
)

func validDNSHost(n string) bool {
	return len(validation.IsDNS1123Subdomain(n)) == 0 && validDNSLabels(n)
}
func validDNSLabels(n string) bool {
	for _, v := range strings.Split(n, ".") {
		if len(v) > 63 {
			return false
		}
	}
	return true
}
func dnsWithin(name, zone string) bool { return name == zone || strings.HasSuffix(name, "."+zone) }
func parseDNS(raw string) ([]DNSBinding, error) {
	if raw == "" {
		return nil, nil
	}
	bad := kube.E(503, "Invalid DNS destination configuration. Check the deployment settings.")
	var out []DNSBinding
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) > 32768 || d.Decode(&out) != nil || d.Decode(&struct{}{}) != io.EOF || len(out) > 12 {
		return nil, bad
	}
	for i := range out {
		b := &out[i]
		if !kube.Label(b.ID) || !validDNSHost(b.Zone) || !strings.Contains(b.Zone, ".") || !slices.Contains([]string{"observe", "git", "direct"}, b.Mode) {
			return nil, bad
		}
		for _, z := range []string{"cluster.local", "in-addr.arpa", "ip6.arpa", "localhost"} {
			if dnsWithin(b.Zone, z) || dnsWithin(z, b.Zone) {
				return nil, bad
			}
		}
		if b.GitURL != "" {
			u, e := url.Parse(b.GitURL)
			if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return nil, bad
			}
		}
		if b.Resolver != "" {
			ip, e := netip.ParseAddr(b.Resolver)
			if e != nil || !ip.IsGlobalUnicast() || ip.Zone() != "" {
				return nil, bad
			}
		}
		switch b.Kind {
		case "core":
			if b.Audience != "pods" || b.Controller != "" || b.Resolver != "" || len(b.Namespaces) > 0 || len(b.Labels) > 0 {
				return nil, bad
			}
			b.Types = []string{"A", "AAAA", "CNAME"}
		case "external":
			ns, n, ok := strings.Cut(b.Controller, "/")
			if !ok || !kube.Label(ns) || !kube.Name(n) || (b.Audience != "private" && b.Audience != "public") {
				return nil, bad
			}
			if len(b.Types) == 0 {
				b.Types = []string{"A"}
			}
			for _, name := range b.AllowedNames {
				if !validDNSHost(name) || !dnsWithin(name, b.Zone) {
					return nil, bad
				}
			}
			for _, t := range b.Types {
				if !slices.Contains([]string{"A", "AAAA", "CNAME"}, t) {
					return nil, bad
				}
			}
			for _, ns := range b.Namespaces {
				if !kube.Label(ns) {
					return nil, bad
				}
			}
			for k, v := range b.Labels {
				if len(validation.IsQualifiedName(k)) > 0 || len(validation.IsValidLabelValue(v)) > 0 {
					return nil, bad
				}
			}
		default:
			return nil, bad
		}
		for _, a := range out[:i] {
			if a.ID == b.ID {
				return nil, bad
			}
			if dnsWithin(a.Zone, b.Zone) || dnsWithin(b.Zone, a.Zone) {
				if a.Audience == b.Audience || a.Kind == "core" || b.Kind == "core" || a.Controller == b.Controller || len(a.Labels) == 0 || len(b.Labels) == 0 {
					return nil, bad
				}
			}
		}
	}
	return out, nil
}

func dnsQualified(zone, name string) (string, error) {
	name = strings.ToLower(name)
	absolute := strings.HasSuffix(name, ".")
	name = strings.TrimSuffix(name, ".")
	if !absolute && !dnsWithin(name, zone) {
		name += "." + zone
	}
	if !validDNSHost(name) || !dnsWithin(name, zone) || name == zone {
		return "", kube.E(422, "Choose a valid name inside the enrolled zone.")
	}
	return name, nil
}

func normalizeDNS(b DNSBinding, in *client.DNSIntent) error {
	bad := kube.E(422, "Check the record name, type, values, TTL and selected source.")
	if in.Action == "bootstrap" && b.Kind == "core" {
		if in.Name != "" || in.Namespace != "" || in.Type != "" || in.Ttl != 0 || len(in.Values) != 0 || in.UID != "" || in.Revision != "" || in.SourceName != "" {
			return bad
		}
		return nil
	}
	if !slices.Contains([]string{"create", "update", "delete"}, in.Action) || !slices.Contains(b.Types, in.Type) || len(in.Values) < 1 || len(in.Values) > 64 || in.Ttl < 30 || in.Ttl > 86400 {
		return bad
	}
	if in.Action != "create" && (in.UID == "" || in.Revision == "") {
		return bad
	}
	if in.Action == "create" && (in.UID != "" || in.Revision != "" || in.SourceName != "") {
		return bad
	}
	if b.Kind == "external" && !slices.Contains(b.Namespaces, in.Namespace) {
		return kube.E(403, "Select an enrolled endpoint namespace.")
	}
	n, err := dnsQualified(b.Zone, in.Name)
	if err != nil {
		return err
	}
	in.Name = n
	if len(b.AllowedNames) > 0 && !slices.Contains(b.AllowedNames, n) {
		return kube.E(403, "This name is outside the destination publication allowlist. Review the provider policy with the administrator.")
	}
	if b.Kind == "core" && (n == "ns."+b.Zone || in.Namespace != "") {
		return bad
	}
	for i, v := range in.Values {
		switch in.Type {
		case "A", "AAAA":
			ip, e := netip.ParseAddr(v)
			if e != nil || ip.Zone() != "" || ip.Is4In6() || (in.Type == "A") != ip.Is4() {
				return bad
			}
			in.Values[i] = ip.String()
		case "CNAME":
			target := strings.TrimSuffix(strings.ToLower(v), ".")
			if !strings.HasSuffix(v, ".") || len(in.Values) != 1 || !strings.Contains(target, ".") || !validDNSHost(target) || target == n {
				return bad
			}
			in.Values[i] = target + "."
		default:
			return bad
		}
	}
	slices.Sort(in.Values)
	for i := 1; i < len(in.Values); i++ {
		if in.Values[i] == in.Values[i-1] {
			return bad
		}
	}
	return nil
}
