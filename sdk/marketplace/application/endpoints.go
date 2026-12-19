package application

import (
	"fmt"
	"k8s.io/apimachinery/pkg/util/validation"
	"slices"
)

func (p Profile) endpoints() error {
	policies := map[string]TLS{}
	for _, t := range p.TLS {
		if !key.MatchString(t.ID) || policies[t.ID].ID != "" || !one(t.Termination, "none", "ingress", "application", "reencrypt", "passthrough") {
			return fmt.Errorf("invalid tls policy")
		}
		if t.Termination == "none" {
			if len(t.CertificateSources) > 0 || t.Renewal != "" {
				return fmt.Errorf("inconsistent disabled TLS")
			}
		} else {
			if !allowed(t.CertificateSources, "existingSecret", "certManager") || !one(t.Renewal, "controllerReload", "restart", "automatic") {
				return fmt.Errorf("incomplete certificate policy")
			}
			if t.Termination != "ingress" && (t.SecretType == "" || t.CertificateKey == "" || t.PrivateKey == "" || len(t.Mounts) == 0) {
				return fmt.Errorf("native TLS requires mount and key bindings")
			}
		}
		policies[t.ID] = t
	}
	protocols := map[string]string{}
	combinations := 1
	for i, e := range p.Networking.Endpoints {
		if !id(e.ID) || protocols[e.ID] != "" || !one(e.ApplicationProtocol, "http", "https", "dns", "smb", "ssh", "tcp", "udp", "mqtt") || len(e.Ports) == 0 || len(e.Options) == 0 || !one(e.DefaultAudience, "", "cluster") {
			return fmt.Errorf("endpoints[%d]: invalid endpoint", i)
		}
		protocols[e.ID] = e.ApplicationProtocol
		combinations *= len(e.Options)
		if combinations > 32 {
			return fmt.Errorf("too many endpoint combinations")
		}
		names := map[string]bool{}
		ports := map[string]bool{}
		for _, r := range e.Ports {
			if len(validation.IsValidPortName(r.ServicePortName)) != 0 || names[r.ServicePortName] || !one(r.Transport, "TCP", "UDP") || r.ServicePort < 1 || r.ServicePort > 65535 || r.TargetPort < 0 || r.TargetPort > 65535 || e.FixedClientPort != 0 && e.FixedClientPort != r.ServicePort {
				return fmt.Errorf("endpoints[%d]: invalid port", i)
			}
			names[r.ServicePortName] = true
			pair := fmt.Sprintf("%s/%d", r.Transport, r.ServicePort)
			if ports[pair] {
				return fmt.Errorf("duplicate transport and port")
			}
			ports[pair] = true
		}
		choices := map[string]string{}
		encryption := map[string]bool{}
		for _, o := range e.Options {
			t, ok := policies[o.TLS]
			if !ok || !id(o.ID) || choices[o.ID] != "" || !one(o.Audience, "cluster", "vpn", "lan", "public") || !one(o.ServiceType, "ClusterIP", "NodePort", "LoadBalancer") || !one(o.Route, "none", "ingress") {
				return fmt.Errorf("endpoints[%d]: invalid option", i)
			}
			if secure, seen := encryption[o.Audience]; seen && secure != (t.Termination != "none") {
				return fmt.Errorf("ambiguous TLS downgrade")
			}
			encryption[o.Audience] = t.Termination != "none"
			if o.Route == "ingress" {
				if !one(e.ApplicationProtocol, "http", "https") || o.ServiceType != "ClusterIP" || e.FixedClientPort != 0 || len(e.Ports) != 1 || e.Ports[0].Transport != "TCP" || o.Audience == "cluster" {
					return fmt.Errorf("incompatible ingress option")
				}
			} else if (o.Audience == "cluster") != (o.ServiceType == "ClusterIP") || one(t.Termination, "ingress", "passthrough", "reencrypt") {
				return fmt.Errorf("incompatible route")
			}
			if o.ServiceType != "ClusterIP" && len(e.ServiceTypePath) == 0 || e.FixedClientPort != 0 && o.ServiceType == "NodePort" {
				return fmt.Errorf("unsafe service binding")
			}
			for _, r := range o.Requirements {
				if !id(r) {
					return fmt.Errorf("invalid network requirement")
				}
			}
			choices[o.ID] = o.Audience
		}
		for a, v := range e.Preferred {
			if a == "" || choices[v] != a {
				return fmt.Errorf("invalid preferred option")
			}
		}
		if e.DefaultAudience != "" && !slices.ContainsFunc(e.Options, func(o Option) bool { return e.DefaultAudience == o.Audience }) {
			return fmt.Errorf("unsupported default audience")
		}
	}
	dest := map[string]bool{}
	for _, d := range p.Experience.Destinations {
		if !id(d.ID) || dest[d.ID] || !one(protocols[d.Endpoint], "http", "https") || !local(d.Path) || !one(d.AudienceRole, "user", "administrator") {
			return fmt.Errorf("unsafe destination")
		}
		dest[d.ID] = true
	}
	for _, h := range p.Health.Checks {
		if h.RequireReadinessProbe && (h.Type != "http" || protocols[h.Endpoint] != "http" || !slices.ContainsFunc(p.Networking.Endpoints, func(e Endpoint) bool { return e.ID == h.Endpoint && len(e.Ports) == 1 && e.Ports[0].Transport == "TCP" })) {
			return fmt.Errorf("required readiness needs one HTTP port")
		}
		if !one(h.Type, "http", "tcp", "udp", "dns", "jobSuccess", "ready") || h.Type == "http" && (!local(h.Path) || !one(protocols[h.Endpoint], "http", "https")) || !one(h.Type, "jobSuccess", "ready") && protocols[h.Endpoint] == "" {
			return fmt.Errorf("invalid health check")
		}
	}
	return nil
}
