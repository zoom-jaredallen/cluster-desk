package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"fmt"
)

// Only the reviewed pair can change versions. Unknown installations stay
// visible but read-only, and never fall through to fresh installation.
func (d dnsRegistry) describePackage(s *client.DNSSetupState, latest *externaldns.Package) *externaldns.Package {
	s.Version, s.Digest = latest.Template.Metadata.Version, latest.Digest
	s.InstalledDigest = d.cm.Data["package"]
	s.Installed = s.InstalledDigest != ""
	s.InstalledVersion, s.RollbackVersion, s.PendingVersion = "", "", ""
	if !s.Installed {
		return latest
	}
	if latest.Digest != externaldns.CurrentDigest {
		return nil
	}
	current, e := externaldns.Release(s.InstalledDigest)
	if e != nil {
		return nil
	}
	next := latest
	if current.Digest == latest.Digest {
		next = nil
		if pin := d.cm.Data["rollback"]; pin != "" && pin != latest.Digest {
			next, e = externaldns.Release(pin)
			if e != nil {
				return nil
			}
			s.RollbackVersion = next.Template.Metadata.Version
		}
	}
	if pending := d.cm.Data["pending"]; pending != "" {
		next, e = externaldns.Release(pending)
		if e != nil {
			return nil
		}
		s.PendingVersion = next.Template.Metadata.Version
	}
	s.InstalledVersion = current.Template.Metadata.Version
	if next != nil {
		s.TargetDigest, s.TargetVersion = next.Digest, next.Template.Metadata.Version
	}
	return current
}

func (p *dnsSetupPlan) changeVersion(ctx context.Context, c *kube.Clients, d dnsRegistry, current *externaldns.Package, in client.DNSSetupInput) error {
	deny := kube.E(409, "Refresh Marketplace and review the supported ExternalDNS versions.")
	if !p.result.Installed || in.Zone != "ExternalDNS" || p.result.Digest != externaldns.CurrentDigest {
		return deny
	}
	pending := d.cm.Data["pending"]
	if in.Digest == "" || (in.Digest != p.result.TargetDigest && !(pending != "" && in.Digest == current.Digest)) {
		return deny
	}
	target, e := externaldns.Release(in.Digest)
	if e != nil {
		return deny
	}
	verb := "Upgrade"
	rollback := target.Digest != externaldns.CurrentDigest
	if (in.Action == "rollbackPackage") != rollback {
		return deny
	}
	if rollback {
		verb = "Roll back"
	}
	if !externalDiscovery(ctx, c) {
		return kube.E(409, "Check the shared DNSEndpoint API before changing versions.")
	}
	p.result.TargetVersion, p.result.TargetDigest = target.Template.Metadata.Version, target.Digest
	p.proof = append(p.proof, current.Digest, target.Digest, pending)
	p.result.Summary = fmt.Sprintf("%s ExternalDNS from %s to %s.", verb, p.result.InstalledVersion, p.result.TargetVersion)
	if pending != "" {
		p.result.Summary = "Complete the change to ExternalDNS " + p.result.TargetVersion + "."
	}
	p.result.Warning = "Keep the shared DNS API, provider credentials and records."
	other := target
	if pending != "" {
		// A restore may already have saved the original digest as pending.
		// Only 1.0.2 differs in its probes from both later releases.
		candidate := pending
		if candidate == current.Digest {
			candidate = externaldns.CurrentDigest
			if current.Digest != externaldns.PreviousDigest {
				candidate = externaldns.PreviousDigest
			}
		}
		other, e = externaldns.Release(candidate)
		if e != nil {
			return deny
		}
	}
	return p.versionProfiles(ctx, c, d, current, target, other)
}

func (p *dnsSetupPlan) finishVersion(ctx context.Context, c *kube.Clients, d dnsRegistry, target *externaldns.Package) error {
	if old := d.cm.Data["package"]; old != target.Digest {
		if target.Digest == externaldns.CurrentDigest || old == externaldns.PreviousDigest {
			d.cm.Data["rollback"] = old
		} else {
			delete(d.cm.Data, "rollback")
		}
	}
	delete(d.cm.Data, "pending")
	d.cm.Data["package"] = target.Digest
	if e := d.save(ctx, c); e != nil {
		return e
	}
	p.result.InstalledVersion = target.Template.Metadata.Version
	p.result.InstalledDigest = target.Digest
	p.result.PendingVersion = ""
	p.result.Message = "ExternalDNS " + p.result.InstalledVersion + " is installed."
	return nil
}
