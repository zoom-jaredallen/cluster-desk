package catalog

import (
	"encoding/json"

	"clusterdesk.local/clusterdesk/api/client"
	app "clusterdesk.local/clusterdesk/sdk/marketplace/application"
)

// Project publisher guidance separately from effective plans and permissions.
// Never expose raw Helm inputs, credential material or unverified launch links.
func applicationGuidance(t app.Template) *client.ApplicationGuidance {
	d := t.Spec.Deployment
	out := &client.ApplicationGuidance{
		ChartDefault:       d.Namespace.ChartDefault,
		ChartVersion:       t.Spec.Distribution.Version,
		ChartDigest:        t.Spec.Distribution.ArchiveDigest,
		SuggestedName:      d.Namespace.SuggestedName,
		PreferredIsolation: d.Namespace.PreferredIsolation,
		Profiles:           []client.ApplicationProfileGuide{},
	}
	for _, p := range d.Profiles {
		g := client.ApplicationProfileGuide{
			Profile:              p.ID,
			RetainExistingClaims: append([]string{}, p.Lifecycle.RetainExistingClaims...),
			BackupInputs:         append([]string{}, p.Lifecycle.BackupInputs...),
			Recovery:             p.Lifecycle.Recovery,
			Migration:            p.Lifecycle.Migration,
			Workload:             p.Resources.Workload,
			Minimum:              applicationSizing(p.Resources.Minimum),
			Recommended:          applicationSizing(p.Resources.Recommended),
			Storage:              []client.ApplicationMount{},
			Endpoints:            []client.ApplicationEndpointGuide{},
			Dependencies:         []client.ApplicationPrerequisite{},
			HostReads:            append([]string{}, p.Permissions.HostReads...),
			InstallerResources:   append([]string{}, p.Permissions.InstallerResources...),
			RuntimeApiAccess:     p.Permissions.RuntimeAPIAccess,
			ElevatedAccess:       append([]string{}, p.Permissions.ElevatedAccess...),
			Exclusions:           append([]string{}, p.Qualification.Exclusions...),
		}
		for _, m := range p.Storage {
			g.Storage = append(g.Storage, client.ApplicationMount{
				Input:           m.Input,
				Purpose:         m.Purpose,
				Mount:           m.Mount,
				ReadOnly:        m.ReadOnly,
				AccessMode:      m.AccessMode,
				MinimumCapacity: m.MinimumCapacity,
			})
		}
		for _, dep := range p.Dependencies {
			prerequisite := client.ApplicationPrerequisite{
				Id:             dep.ID,
				Kind:           dep.Kind,
				Capability:     dep.Capability,
				Class:          dep.Class,
				Providers:      append([]string{}, dep.Providers...),
				MinimumVersion: dep.MinimumVersion,
			}
			if dep.When != nil {
				prerequisite.ConditionField = dep.When.Field
				raw, _ := json.Marshal(dep.When.Equals)
				prerequisite.ConditionEqualsJson = string(raw)
			}
			g.Dependencies = append(g.Dependencies, prerequisite)
		}
		for _, ep := range p.Networking.Endpoints {
			g.Endpoints = append(g.Endpoints, endpointGuidance(ep, p.TLS))
		}
		out.Profiles = append(out.Profiles, g)
	}
	return out
}

func applicationSizing(s *app.Size) *client.ApplicationSizing {
	if s == nil {
		return nil
	}
	return &client.ApplicationSizing{
		Scope:   s.Scope,
		CPU:     s.CPU,
		Memory:  s.Memory,
		Storage: s.Storage,
	}
}

func endpointGuidance(ep app.Endpoint, policies []app.TLS) client.ApplicationEndpointGuide {
	out := client.ApplicationEndpointGuide{
		Endpoint:        ep.ID,
		Protocol:        ep.ApplicationProtocol,
		DefaultAudience: ep.DefaultAudience,
		Ports:           []client.ApplicationPort{},
		Options:         []client.ApplicationAccessChoice{},
	}
	for _, p := range ep.Ports {
		out.Ports = append(out.Ports, client.ApplicationPort{
			Name:        p.ServicePortName,
			ServicePort: p.ServicePort,
			Transport:   p.Transport,
		})
	}
	for _, o := range ep.Options {
		choice := client.ApplicationAccessChoice{
			Option:             o.ID,
			Audience:           o.Audience,
			ServiceType:        o.ServiceType,
			Route:              o.Route,
			Tls:                o.TLS,
			Preferred:          ep.Preferred[o.Audience] == o.ID,
			Requirements:       append([]string{}, o.Requirements...),
			CertificateSources: []string{},
		}
		for _, tls := range policies {
			if tls.ID == o.TLS {
				choice.Termination = tls.Termination
				choice.CertificateSources = append(choice.CertificateSources, tls.CertificateSources...)
				break
			}
		}
		out.Options = append(out.Options, choice)
	}
	return out
}
