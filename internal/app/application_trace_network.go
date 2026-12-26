package app

import (
	"fmt"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	networking "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/labels"
)

const traceMaxPaths = 100

func (g *traceGraph) ingress(root *traceObject) {
	if len(root.Spec.TLS) > 0 {
		if certs := g.list("Certificate"); certs != nil {
			for _, cert := range certs.objects {
				if cert.Spec.SecretName != "" && slices.ContainsFunc(root.Spec.TLS, func(t networking.IngressTLS) bool { return t.SecretName == cert.Spec.SecretName }) {
					g.add(root, cert, "TLS Secret name")
				}
			}
		}
	}
	route := func(label string, b networking.IngressBackend) {
		if len(g.report.Paths) >= traceMaxPaths {
			g.warn("The route limit was reached. Some paths are omitted.")
			return
		}
		if len(label) > 512 {
			label = "Long route " + fmt.Sprint(len(g.report.Paths)+1)
			g.warn("Long route labels were abbreviated.")
		}
		p := client.ApplicationTracePath{Label: label, Health: "unsupported", Reason: "External or resource backend is unverified"}
		if b.Service != nil {
			services := g.list("Service")
			if services == nil {
				p.Health, p.Reason = "unknown", "Service evidence unavailable"
			} else if svc := services.names[b.Service.Name]; svc == nil {
				p.Health, p.Reason, p.FirstFailure = "failed", "Backend Service is missing", root.id()
			} else {
				port := ingressServicePort(&core.Service{Spec: svc.Service}, int(b.Service.Port.Number), b.Service.Port.Name)
				if port == nil {
					g.add(root, svc, "Backend name")
					p.Backend = svc.id()
					p.Health, p.Reason, p.FirstFailure = "failed", "Backend TCP port does not match the Service", svc.id()
				} else {
					g.add(root, svc, fmt.Sprintf("Backend port %d", port.Port))
					p = g.backend(label, svc, *port)
				}
			}
		}
		g.report.Paths = append(g.report.Paths, p)
	}
	for _, rule := range root.Spec.Rules {
		if rule.HTTP == nil {
			continue
		}
		for _, path := range rule.HTTP.Paths {
			route(rule.Host+strings.SplitN(path.Path, "?", 2)[0], path.Backend)
		}
	}
	if b := root.Spec.DefaultBackend; b != nil {
		route("Default backend", *b)
	}
	if len(g.report.Paths) == 0 {
		g.warn("No HTTP routes were reported.")
	}
}

func (g *traceGraph) service(svc *traceObject) {
	for _, port := range svc.Service.Ports {
		if len(g.report.Paths) >= traceMaxPaths {
			g.warn("The port limit was reached. Some ports are omitted.")
			break
		}
		g.report.Paths = append(g.report.Paths, g.backend(fmt.Sprintf("%s · %d/%s", svc.Name, port.Port, port.Protocol), svc, port))
	}
	if len(g.report.Paths) == 0 {
		g.report.Paths = append(g.report.Paths, client.ApplicationTracePath{Label: svc.Name, Health: "unsupported", Reason: "No Service ports to verify"})
	}
}

func (g *traceGraph) serviceOwner(svc *traceObject) *traceObject {
	if len(svc.OwnerReferences) != 1 {
		return nil
	}
	ref := svc.OwnerReferences[0]
	if ref.APIVersion != "apps/v1" || (ref.Kind != "Deployment" && ref.Kind != "StatefulSet") {
		return nil
	}
	owners := g.list(ref.Kind)
	if owners == nil {
		return nil
	}
	owner := owners.names[ref.Name]
	if owner == nil || owner.UID != ref.UID {
		g.warn("Service owner identity changed. Refresh the trace.")
		return nil
	}
	g.add(svc, owner, "Owner UID")
	return owner
}

func (g *traceGraph) backend(label string, svc *traceObject, port core.ServicePort) client.ApplicationTracePath {
	result := func(health, why string, failed *traceObject) client.ApplicationTracePath {
		p := client.ApplicationTracePath{Label: label, Health: health, Reason: why, Backend: svc.id()}
		if failed != nil {
			p.FirstFailure = failed.id()
		}
		return p
	}
	if svc.Service.Type == core.ServiceTypeExternalName || len(svc.Service.Selector) == 0 {
		return result("unsupported", "External or selectorless backend is unverified", nil)
	}
	owner := g.serviceOwner(svc)
	all, pods := g.list("EndpointSlice"), g.list("Pod")
	if pods == nil || all == nil {
		return result("unknown", "Pod or EndpointSlice evidence unavailable", nil)
	}
	selector := labels.SelectorFromSet(svc.Service.Selector)
	selected := map[string]*traceObject{}
	for _, pod := range pods.objects {
		if pod.DeletionTimestamp == nil && pod.Status.Phase != "Succeeded" && pod.Status.Phase != "Failed" && selector.Matches(labels.Set(pod.Labels)) {
			selected[pod.Name] = pod
		}
	}
	var ready, missing, inconsistent, hasEndpoint, wrongPort bool
	var failing *traceObject
	linked := map[string]bool{}
	for _, sl := range all.objects {
		if sl.Labels[discovery.LabelServiceName] != svc.Name {
			continue
		}
		if !traceOwnedBy(sl, svc) || sl.Labels[discovery.LabelManagedBy] != "endpointslice-controller.k8s.io" || sl.DeletionTimestamp != nil {
			inconsistent = true
			continue
		}
		g.add(svc, sl, "Service owner UID")
		for _, ep := range sl.Endpoints {
			ref := ep.TargetRef
			if ref == nil || ref.Kind != "Pod" || ref.Namespace != svc.Namespace || ref.APIVersion != "" && ref.APIVersion != "v1" {
				inconsistent = true
				continue
			}
			pod := selected[ref.Name]
			if pod == nil || pod.UID != ref.UID || !traceAddresses(pod, ep.Addresses) {
				inconsistent = true
				continue
			}
			if !tracePortMatches(sl, port, pod) {
				wrongPort = true
				continue
			}
			hasEndpoint = true
			linked[pod.Name] = true
			if g.add(sl, pod, "Endpoint target UID") {
				g.claims(pod)
				g.ancestors(pod)
			}
			h, _ := pod.health()
			switch {
			case ep.Conditions.Ready == nil || h == "unknown":
				missing = true
			case ep.Conditions.Terminating != nil && *ep.Conditions.Terminating:
				continue
			case h == "failed":
				failing = pod
			case *ep.Conditions.Ready:
				ready = true
			}
		}
	}
	// Selector-only associations remain useful when the endpoint controller
	// has not yet published a target. Do not present them as verified targets.
	for _, pod := range pods.objects {
		if selected[pod.Name] != nil && !linked[pod.Name] && g.add(svc, pod, "Service selector") {
			g.claims(pod)
			g.ancestors(pod)
		}
	}
	if inconsistent {
		g.warn("Endpoint identity or address changed. Refresh the trace.")
		return result("unknown", "Endpoint identity is inconsistent", nil)
	}
	if svc.DeletionTimestamp != nil {
		return result("unknown", "Service deletion in progress", nil)
	}
	if len(selected) == 0 {
		if owner != nil && owner.Spec.Replicas != nil && *owner.Spec.Replicas == 0 && selector.Matches(labels.Set(owner.Spec.Template.Metadata.Labels)) {
			return result("scaledDown", "The owning workload is scaled to zero", nil)
		}
		return result("failed", "Service selector matches no pods", svc)
	}
	if ready {
		return result("ready", "Ready endpoint observed", nil)
	}
	if missing {
		return result("unknown", "Endpoint or Pod readiness is unknown", nil)
	}
	if !hasEndpoint {
		if wrongPort {
			return result("failed", "Endpoint port does not match the Service target", svc)
		}
		return result("failed", "No endpoints published for the selected pods", svc)
	}
	if failing != nil {
		_, why := failing.health()
		return result("failed", why, failing)
	}
	return result("failed", "No ready endpoints", svc)
}

func traceAddresses(pod *traceObject, addresses []string) bool {
	if len(addresses) == 0 {
		return false
	}
	for _, ip := range addresses {
		if ip == "" || ip != pod.Status.PodIP && !slices.ContainsFunc(pod.Status.PodIPs, func(p core.PodIP) bool { return p.IP == ip }) {
			return false
		}
	}
	return true
}

func tracePortMatches(sl *traceObject, port core.ServicePort, pod *traceObject) bool {
	target := port.TargetPort.IntVal
	if name := port.TargetPort.StrVal; name != "" {
		for _, c := range pod.Spec.Containers {
			for _, p := range c.Ports {
				if p.Name == name && p.Protocol == port.Protocol {
					target = p.ContainerPort
				}
			}
		}
		if target == 0 {
			return false
		}
	} else if target == 0 {
		target = port.Port
	}
	for _, p := range sl.Ports {
		name := ""
		if p.Name != nil {
			name = *p.Name
		}
		proto := core.ProtocolTCP
		if p.Protocol != nil {
			proto = *p.Protocol
		}
		if name == port.Name && proto == port.Protocol && p.Port != nil && *p.Port == target {
			return true
		}
	}
	return false
}
