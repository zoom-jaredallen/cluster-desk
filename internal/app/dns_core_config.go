package app

import (
	"net/netip"
	"slices"
	"strings"

	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
)

const coreDir = "/etc/coredns"
const coreCustom = "coredns-custom"
const coreNS = "kube-system"

// Check the actual command and both directory projections. A subPath mount
// would keep serving an old inode after a ConfigMap update.
func coreMounts(p core.PodSpec) bool {
	for _, c := range p.Containers {
		if c.Name != "coredns" {
			continue
		}
		if len(c.Command) > 0 && !slices.Equal(c.Command, []string{"/coredns"}) || !slices.Equal(c.Args, []string{"-conf", coreDir + "/Corefile"}) {
			return false
		}
		main, custom := false, false
		for _, m := range c.VolumeMounts {
			if m.MountPath != coreDir && m.MountPath != coreDir+"/custom" {
				if strings.HasPrefix(m.MountPath, coreDir+"/") {
					return false
				}
				continue
			}
			if m.SubPath != "" || m.SubPathExpr != "" {
				return false
			}
			for _, v := range p.Volumes {
				cm := v.ConfigMap
				if v.Name != m.Name || cm == nil {
					continue
				}
				if m.MountPath == coreDir+"/custom" {
					custom = cm.Name == coreCustom && len(cm.Items) == 0
				} else if cm.Name == "coredns" {
					main = len(cm.Items) == 0 || slices.ContainsFunc(cm.Items, func(i core.KeyToPath) bool { return i.Key == "Corefile" && i.Path == "Corefile" })
				}
			}
		}
		return main && custom
	}
	return false
}

func coreService(s *core.Service, d *apps.Deployment) bool {
	if s.Spec.Type != core.ServiceTypeClusterIP || len(s.Spec.ExternalIPs) > 0 || len(s.Spec.Selector) == 0 {
		return false
	}
	for key, value := range s.Spec.Selector {
		if got, ok := d.Spec.Template.Labels[key]; !ok || got != value {
			return false
		}
	}
	udp, tcp := false, false
	for _, p := range s.Spec.Ports {
		if p.Port != 53 || p.TargetPort.StrVal != "" || p.TargetPort.IntVal != 0 && p.TargetPort.IntVal != 53 {
			continue
		}
		udp = udp || p.Protocol == core.ProtocolUDP
		tcp = tcp || p.Protocol == core.ProtocolTCP
	}
	return udp && tcp
}

// Recognize the stock, line-oriented K3s layout and simple conditional
// forwarding blocks. Fail closed on syntax that can introduce hidden zones,
// imports or alternate origins. Never include any imported text in an error.
type coreImports struct {
	zone                              string
	root, cluster, servers, overrides bool
}

func (p coreImports) disjoint(token string) bool {
	domain := strings.TrimSuffix(strings.ToLower(token), ".")
	return coreName(domain) && !coreBelow(domain, p.zone) && !coreBelow(p.zone, domain)
}

func (p *coreImports) scan(raw, kind string) bool {
	depth, base := 0, 0
	plugin := ""
	root := kind == "override"
	if root {
		depth, base = 1, 1
	}
	for line := range strings.SplitSeq(raw, "\n") {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if fields[0] == "}" {
			if len(fields) != 1 || depth <= base {
				return false
			}
			depth--
			continue
		}
		opens := fields[len(fields)-1] == "{"
		if opens {
			fields = fields[:len(fields)-1]
		}
		if len(fields) == 0 || strings.ContainsAny(strings.Join(fields, " "), "\"'`\\{}$") {
			return false
		}
		directive := fields[0]
		switch {
		case directive == "import":
			if kind != "main" || len(fields) != 2 || opens {
				return false
			}
			switch {
			case depth == 0 && fields[1] == coreDir+"/custom/*.server" && !p.servers:
				p.servers = true
			case depth == 1 && root && fields[1] == coreDir+"/custom/*.override" && !p.overrides:
				p.overrides = true
			default:
				return false
			}
		case depth == 0:
			if !opens {
				return false
			}
			root = false
			for _, token := range fields {
				zone := strings.TrimSuffix(token, ":53")
				if zone == "." && len(fields) == 1 && kind == "main" && !p.root {
					root, p.root = true, true
					continue
				}
				if !p.disjoint(zone) {
					return false
				}
			}
		case depth == 2 && plugin == "hosts":
			switch directive {
			case "ttl", "reload", "fallthrough", "no_reverse":
			default:
				// A separate server can contain static hosts for a disjoint zone.
				// Never accept arbitrary file paths or inline aliases in the root block.
				if kind != "server" || opens || len(fields) < 2 {
					return false
				}
				if _, err := netip.ParseAddr(directive); err != nil {
					return false
				}
				for _, name := range fields[1:] {
					if !p.disjoint(name) {
						return false
					}
				}
			}
		case depth == 1:
			plugin = directive
			switch directive {
			case "kubernetes":
				if !root || kind != "main" || p.cluster || len(fields) < 2 {
					return false
				}
				for _, domain := range fields[1:] {
					if !p.disjoint(domain) {
						return false
					}
				}
				p.cluster = true
			case "forward":
				if len(fields) < 3 || fields[1] != "." && !p.disjoint(fields[1]) {
					return false
				}
			case "hosts":
				stock := root && kind == "main" && slices.Equal(fields, []string{"hosts", coreDir + "/NodeHosts"})
				inline := kind == "server" && opens && len(fields) == 1
				if !stock && !inline {
					return false
				}
			case "file":
				if root {
					return false
				}
			case "errors", "health", "ready", "prometheus", "cache", "loop", "reload", "loadbalance", "log", "debug", "whoami", "bufsize", "nsid":
			default:
				return false
			}
		}
		if opens {
			depth++
		}
	}
	return depth == base
}

func (z coreZone) imports(main, custom *core.ConfigMap) bool {
	p := coreImports{zone: z.binding.Zone}
	if strings.Contains(main.Data["Corefile"], z.zoneKey()) {
		return false
	}
	if _, ok := main.BinaryData["NodeHosts"]; ok {
		return false
	}
	if !p.scan(main.Data["Corefile"], "main") || !p.root || !p.cluster || !p.servers {
		return false
	}
	for line := range strings.SplitSeq(main.Data["NodeHosts"], "\n") {
		line, _, _ = strings.Cut(line, "#")
		for i, name := range strings.Fields(line) {
			if i > 0 && coreBelow(strings.TrimSuffix(strings.ToLower(name), "."), p.zone) {
				return false
			}
		}
	}
	for k := range custom.BinaryData {
		if strings.HasSuffix(k, ".server") || strings.HasSuffix(k, ".override") || k == z.zoneKey() {
			return false
		}
	}
	for k, v := range custom.Data {
		if k != z.serverKey() && strings.HasSuffix(k, ".server") && (strings.Contains(v, z.zoneKey()) || !p.scan(v, "server")) {
			return false
		}
		if p.overrides && strings.HasSuffix(k, ".override") && !p.scan(v, "override") {
			return false
		}
	}
	return true
}
