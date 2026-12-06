package app

import (
	"cmp"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
)

// Only the canonical output below can be edited. In particular, a hand-edited
// file must never be "cleaned up" by silently dropping unknown zone syntax.
type coreZone struct {
	binding DNSBinding
	ip      netip.Addr
	serial  uint32
	records []client.DNSRecord
}

func (z coreZone) serverKey() string { return "clusterdesk-" + z.binding.ID + ".server" }

func (z coreZone) zoneKey() string { return "clusterdesk-" + z.binding.ID + ".zone" }

func (z coreZone) server() string {
	return fmt.Sprintf("%s:53 {\n    errors\n    file /etc/coredns/custom/%s %s\n}\n", z.binding.Zone, z.zoneKey(), z.binding.Zone)
}

func coreName(s string) bool {
	if len(s) > 253 {
		return false
	}
	for label := range strings.SplitSeq(s, ".") {
		if !kube.Label(label) {
			return false
		}
	}
	return true
}

func coreBelow(name, zone string) bool { return name == zone || strings.HasSuffix(name, "."+zone) }

func coreValue(typ, v string) bool {
	if typ == "CNAME" {
		name, ok := strings.CutSuffix(v, ".")
		return ok && strings.Contains(name, ".") && coreName(name)
	}
	ip, err := netip.ParseAddr(v)
	return err == nil && ip.Zone() == "" && ip.String() == v && (typ == "A" && ip.Is4() || typ == "AAAA" && ip.Is6() && !ip.Is4In6())
}

func (z coreZone) render() (string, error) {
	zone := z.binding.Zone
	if !kube.Label(z.binding.ID) || !coreName("hostmaster."+zone) || !strings.Contains(zone, ".") || !z.ip.IsValid() || z.serial == 0 {
		return "", kube.E(422, "Check the pod zone, destination ID, nameserver and SOA serial.")
	}
	if len(z.records) > 1000 {
		return "", kube.E(422, "A pod zone can contain at most 1,000 record sets.")
	}
	var out strings.Builder
	family := "A"
	if z.ip.Is6() {
		family = "AAAA"
	}
	fmt.Fprintf(&out, "; Cluster Desk DNS v1 %s\n", z.binding.ID)
	fmt.Fprintf(&out, "%s. 300 IN SOA ns.%s. hostmaster.%s. %d 3600 600 1209600 30\n", zone, zone, zone, z.serial)
	fmt.Fprintf(&out, "%s. 300 IN NS ns.%s.\nns.%s. 300 IN %s %s\n", zone, zone, zone, family, z.ip)
	slices.SortFunc(z.records, func(a, b client.DNSRecord) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Type, b.Type))
	})
	aliases := map[string]string{}
	for i, r := range z.records {
		if !coreName(r.Name) || !strings.HasSuffix(r.Name, "."+zone) || r.Name == "ns."+zone {
			return "", kube.E(422, "Choose a name inside the pod zone. The apex and nameserver are reserved.")
		}
		if i > 0 && z.records[i-1].Name == r.Name && (z.records[i-1].Type == r.Type || z.records[i-1].Type == "CNAME" || r.Type == "CNAME") {
			return "", kube.E(409, "A record set already uses this key or conflicts with an alias.")
		}
		if r.Ttl < 30 || r.Ttl > 86400 || len(r.Values) == 0 || r.Type == "CNAME" && len(r.Values) != 1 {
			return "", kube.E(422, "Check the TTL and number of record values.")
		}
		slices.Sort(r.Values)
		for j, v := range r.Values {
			if !coreValue(r.Type, v) || j > 0 && v == r.Values[j-1] {
				return "", kube.E(422, "Use unique canonical addresses or one absolute alias target.")
			}
			if r.Type == "CNAME" {
				aliases[r.Name] = strings.TrimSuffix(v, ".")
			}
			fmt.Fprintf(&out, "%s. %d IN %s %s\n", r.Name, r.Ttl, r.Type, v)
			if out.Len() > 256<<10 {
				return "", kube.E(422, "The pod zone exceeds 256 KiB.")
			}
		}
	}
	for name := range aliases {
		for hops := 0; aliases[name] != ""; hops++ {
			if hops >= len(aliases) {
				return "", kube.E(422, "This change creates an alias cycle inside the pod zone.")
			}
			name = aliases[name]
		}
	}
	return out.String(), nil
}

func (z *coreZone) parse(raw string) error {
	drift := kube.E(409, "The pod zone no longer matches its generated format or DNS Service. Restore the managed keys with a newer serial through the original setup path.")
	if len(raw) > 256<<10 {
		return drift
	}
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	if len(lines) < 4 {
		return drift
	}
	soa := strings.Fields(lines[1])
	if len(soa) != 11 {
		return drift
	}
	serial, err := strconv.ParseUint(soa[6], 10, 32)
	if err != nil {
		return drift
	}
	next := coreZone{binding: z.binding, ip: z.ip, serial: uint32(serial)}
	for _, line := range lines[4:] {
		fields := strings.Fields(line)
		if len(fields) != 5 {
			return drift
		}
		ttl, err := strconv.Atoi(fields[1])
		if err != nil {
			return drift
		}
		name, typ := strings.TrimSuffix(fields[0], "."), fields[3]
		n := len(next.records)
		if n == 0 || next.records[n-1].Name != name || next.records[n-1].Type != typ {
			next.records = append(next.records, client.DNSRecord{Name: name, Type: typ, Ttl: ttl})
		}
		last := &next.records[len(next.records)-1]
		last.Values = append(last.Values, fields[4])
	}
	canonical, err := next.render()
	if err != nil || canonical != raw {
		return drift
	}
	*z = next
	return nil
}

// Kubernetes applies the 1 MiB cap to the combined lengths of the values.
func coreFits(cm *core.ConfigMap, changes map[string]string) bool {
	size := 0
	for k, v := range cm.Data {
		if _, replaced := changes[k]; !replaced {
			size += len(v)
		}
	}
	for _, v := range cm.BinaryData {
		size += len(v)
	}
	for _, v := range changes {
		size += len(v)
	}
	return size <= 1<<20
}
