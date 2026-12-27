package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

const routeOperations = "/api/v1/namespaces/{ns}/operations/"

func (s *Server) registerRouteDiagnosis(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET "+routeOperations+"route-diagnosis", false, s.routeDiagnosis)
	route("POST "+routeOperations+"route-checks", false, s.routeCheck)
}

type routeRoot struct {
	Kind, Name, UID string
}

type diagnosedRoute struct {
	path          client.RoutePath
	root, ingress *traceObject
	service       *traceObject
	port          core.ServicePort
	pathType      networking.PathType
}

func routeRootValid(root routeRoot) bool {
	return slices.Contains([]string{"Deployment", "Ingress", "Service"}, root.Kind) &&
		storageValidName(root.Name) && deliveryIdentityToken(root.UID)
}

func (s *Server) routeDiagnosis(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	query, err := url.ParseQuery(r.URL.RawQuery)
	root := routeRoot{query.Get("kind"), query.Get("name"), query.Get("uid")}
	if err != nil || len(query) != 3 || len(query["kind"]) != 1 || len(query["name"]) != 1 || len(query["uid"]) != 1 || !routeRootValid(root) {
		return kube.E(400, "Choose a Deployment, Ingress or Service by name and UID.")
	}
	ns := r.PathValue("ns")
	result, routes, err := s.diagnoseRoutes(r, h, ns, root)
	if err != nil {
		return err
	}
	used := 0
	for _, row := range routes {
		path := row.path
		path.Checks = s.routeCheckOptions(r, ns, root, row)
		encoded, _ := json.Marshal(path)
		used += len(encoded) + 1
		if used > 480<<10 {
			result.State = "partial"
			result.Warnings = append(result.Warnings, "Route evidence reached the response limit.")
			break
		}
		result.Paths = append(result.Paths, path)
	}
	w.Header().Set("Cache-Control", "no-store")
	output(w, 200, result)
	return nil
}

func (s *Server) diagnoseRoutes(r *http.Request, h *http.Client, ns string, root routeRoot) (client.RouteDiagnosis, []diagnosedRoute, error) {
	if ns == "" {
		return client.RouteDiagnosis{}, nil, kube.E(400, "Choose a namespace.")
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return client.RouteDiagnosis{}, nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	graph := &traceGraph{
		ctx: ctx, clients: kube.NewClients(s.Cluster.Base, h), ns: ns, budget: 32,
		cache:   map[string]*traceInventory{"Certificate": nil, "Kustomization": nil, "HelmRelease": nil, "PersistentVolumeClaim": nil},
		indices: map[string]int{}, linked: map[client.ApplicationTraceEdge]bool{}, expanded: map[string]bool{},
		report: client.ApplicationTrace{State: "complete", Warnings: []string{}},
	}
	selected, err := diagnosticRouteRoot(graph, root)
	if err != nil {
		return client.RouteDiagnosis{}, nil, err
	}
	if s.Modules.Enabled("certificates") {
		delete(graph.cache, "Certificate")
	}
	graph.add(nil, selected, "")
	builder := routeBuilder{graph: graph, root: selected, seen: map[string]bool{}, health: map[routeBackend]client.ApplicationTracePath{}}
	switch root.Kind {
	case "Ingress":
		builder.addIngress(selected, nil)
	case "Service":
		builder.addService(selected)
		builder.relatedIngresses(map[string]bool{selected.Name: true})
	case "Deployment":
		builder.deployment()
	}
	if err := r.Context().Err(); err != nil {
		return client.RouteDiagnosis{}, nil, err
	}
	result := client.RouteDiagnosis{
		Root: routeObject(selected), ObservedAt: time.Now().UTC().Format(time.RFC3339),
		State: graph.report.State, Paths: []client.RoutePath{}, Warnings: graph.report.Warnings,
	}
	return result, builder.routes, nil
}

func diagnosticRouteRoot(graph *traceGraph, root routeRoot) (*traceObject, error) {
	api, err := graph.clients.Dynamic()
	if err != nil {
		return nil, diagnosticReadError(err, "Route inventory is unavailable.")
	}
	item, err := api.Resource(traceResource(root.Kind)).Namespace(graph.ns).Get(graph.ctx, root.Name, meta.GetOptions{})
	if err != nil {
		return nil, diagnosticReadError(err, "Could not read the selected object.")
	}
	raw, err := item.MarshalJSON()
	if err != nil {
		return nil, kube.E(502, "Could not read the selected object.")
	}
	o, err := decodeTraceObject(raw, root.Kind, graph.ns, root.Name)
	if err != nil {
		return nil, kube.E(502, "The selected object has invalid identity.")
	}
	if string(o.UID) != root.UID || o.DeletionTimestamp != nil {
		return nil, kube.E(409, "The selected object changed. Open it again before checking routes.")
	}
	return o, nil
}

func routeObject(o *traceObject) client.RouteObject {
	return client.RouteObject{Kind: o.Kind, Namespace: o.Namespace, Name: o.Name, UID: string(o.UID), ResourceVersion: o.ResourceVersion}
}

type routeBackend struct {
	name, port, target, protocol string
	number                       int32
}

type routeBuilder struct {
	graph  *traceGraph
	root   *traceObject
	routes []diagnosedRoute
	seen   map[string]bool
	health map[routeBackend]client.ApplicationTracePath
}

func (b *routeBuilder) deployment() {
	g := b.graph
	services := g.list("Service")
	if services == nil {
		return
	}
	// The current template can identify selector relationships even when
	// the Deployment is scaled down. Existing Pods need a live owner chain.
	var pods []*traceObject
	if sets, all := g.list("ReplicaSet"), g.list("Pod"); sets != nil && all != nil {
		for _, pod := range all.objects {
			ref := traceOwner(pod)
			if ref != nil {
				rs := sets.names[ref.Name]
				if rs != nil && traceOwnedBy(pod, rs) && traceOwnedBy(rs, b.root) {
					pods = append(pods, pod)
				}
			}
		}
	}
	related := map[string]bool{}
	for _, svc := range services.objects {
		selector := labels.SelectorFromSet(svc.Service.Selector)
		references := len(svc.Service.Selector) > 0 && (selector.Matches(labels.Set(b.root.Spec.Template.Metadata.Labels)) ||
			slices.ContainsFunc(pods, func(pod *traceObject) bool { return selector.Matches(labels.Set(pod.Labels)) }))
		if references || traceOwnedBy(svc, b.root) {
			related[svc.Name] = true
			b.addService(svc)
		}
	}
	if len(related) > 0 {
		b.relatedIngresses(related)
	}
}

func (b *routeBuilder) relatedIngresses(services map[string]bool) {
	if ingress := b.graph.list("Ingress"); ingress != nil {
		for _, in := range ingress.objects {
			b.addIngress(in, services)
		}
	}
}

func (b *routeBuilder) addIngress(in *traceObject, filter map[string]bool) {
	appendPath := func(host, path string, kind *networking.PathType, backend networking.IngressBackend) {
		if filter != nil && (backend.Service == nil || !filter[backend.Service.Name]) {
			return
		}
		row := diagnosedRoute{root: b.root, ingress: in, path: client.RoutePath{Host: host, Path: path, Protocol: "HTTP"}}
		if len(path) > 440 || strings.ContainsAny(path, "?#") || host != "" && !routeHostShape(host) {
			b.graph.warn("An invalid or oversized Ingress path was omitted.")
			return
		}
		if kind != nil {
			row.pathType = *kind
		}
		row.path.Label = host + path
		if row.path.Label == "" {
			row.path.Label = "Default backend"
		}
		row.path.Hops = b.ingressHops(in, host)
		if len(row.path.Hops) > 1 && row.path.Hops[1].Kind == "tls" {
			row.path.Protocol = "HTTPS"
		}
		if backend.Service == nil {
			row.path.Health, row.path.Reason = "unsupported", "Resource backends require provider-specific observation."
		} else {
			svcs := b.graph.list("Service")
			switch {
			case svcs == nil:
				row.path.Health, row.path.Reason = "unknown", "Backend Service evidence is unavailable."
			case svcs.names[backend.Service.Name] == nil:
				row.path.Health, row.path.Reason, row.path.FirstFailure = "failed", "Backend Service is missing.", "service"
			default:
				row.service = svcs.names[backend.Service.Name]
				port := ingressServicePort(&core.Service{Spec: row.service.Service}, int(backend.Service.Port.Number), backend.Service.Port.Name)
				if port == nil {
					row.path.Health, row.path.Reason, row.path.FirstFailure = "failed", "The Ingress port does not match a Service TCP port.", "service"
				} else {
					row.port = *port
				}
			}
		}
		b.add(row)
	}
	for _, rule := range in.Spec.Rules {
		if rule.HTTP == nil {
			continue
		}
		for _, path := range rule.HTTP.Paths {
			appendPath(rule.Host, path.Path, path.PathType, path.Backend)
		}
	}
	if backend := in.Spec.DefaultBackend; backend != nil {
		appendPath("", "", nil, *backend)
	}
}

func (b *routeBuilder) addService(svc *traceObject) {
	for _, port := range svc.Service.Ports {
		protocol := string(port.Protocol)
		if protocol == "" {
			protocol = "TCP"
		}
		b.add(diagnosedRoute{root: b.root, service: svc, port: port, path: client.RoutePath{
			Label: fmt.Sprintf("%s · %d/%s", svc.Name, port.Port, protocol), Protocol: protocol,
		}})
	}
}

func (b *routeBuilder) ingressHops(in *traceObject, host string) []client.RouteHop {
	ref := routeObject(in)
	detail := "The Ingress rule is configured. Controller acceptance and client reachability are unverified."
	if in.Spec.IngressClassName != nil && storageValidName(*in.Spec.IngressClassName) {
		detail = "Class " + *in.Spec.IngressClassName + " is configured. Controller acceptance is unverified."
	}
	hops := []client.RouteHop{{Kind: "dns", State: "unknown", Evidence: "unknown", Detail: "DNS has not been tested from a client."}}
	for _, tls := range in.Spec.TLS {
		if tls.SecretName == "" || host == "" || !slices.Contains(tls.Hosts, host) {
			continue
		}
		detail := "TLS is configured. Client trust and hostname validity are unverified."
		if certificates := b.graph.list("Certificate"); certificates != nil {
			var matches []*traceObject
			for _, cert := range certificates.objects {
				if cert.Spec.SecretName == tls.SecretName {
					matches = append(matches, cert)
				}
			}
			if len(matches) == 1 {
				health, _ := matches[0].health()
				switch health {
				case "ready":
					detail = "The Certificate reports Ready. The served certificate is unverified."
				case "failed":
					detail = "The Certificate reports NotReady. The served certificate is unverified."
				default:
					detail = "The Certificate status is unconfirmed. The served certificate is unverified."
				}
			}
		}
		hops = append(hops, client.RouteHop{Kind: "tls", State: "observed", Evidence: "observed", Detail: detail, Resource: &ref})
		break
	}
	hops = append(hops, client.RouteHop{Kind: "ingress", State: "observed", Evidence: "observed", Detail: detail, Resource: &ref})
	for _, e := range in.Status.LoadBalancer.Ingress {
		if routeAddress(e.IP) || validDNSHost(e.Hostname) {
			hops = append(hops, client.RouteHop{Kind: "loadBalancer", State: "observed", Evidence: "observed", Detail: "The Ingress reports an address. Client reachability is unverified.", Resource: &ref})
			break
		}
	}
	return hops
}

func routeHostShape(host string) bool {
	return validDNSHost(strings.TrimPrefix(host, "*."))
}

func (b *routeBuilder) add(row diagnosedRoute) {
	if len(b.routes) >= traceMaxPaths {
		b.graph.warn("Route diagnosis reached the path limit.")
		return
	}
	path := &row.path
	if row.service != nil {
		ref := routeObject(row.service)
		if row.port.Port > 0 {
			port := int(row.port.Port)
			path.Port = &port
		}
		if path.Health == "" {
			key := routeBackend{row.service.Name, row.port.Name, row.port.TargetPort.String(), string(row.port.Protocol), row.port.Port}
			backend, found := b.health[key]
			if !found {
				b.graph.add(nil, row.service, "")
				backend = b.graph.backend(path.Label, row.service, row.port)
				// A selected Deployment may be scaled down even if its Service
				// has no owner reference. Confirm selector and live absence.
				if b.root.Kind == "Deployment" && b.root.Spec.Replicas != nil && *b.root.Spec.Replicas == 0 &&
					backend.Reason == "Service selector matches no pods" &&
					labels.SelectorFromSet(row.service.Service.Selector).Matches(labels.Set(b.root.Spec.Template.Metadata.Labels)) {
					backend.Health, backend.Reason, backend.FirstFailure = "scaledDown", "Deployment is scaled to zero.", ""
				}
				b.health[key] = backend
			}
			path.Health, path.Reason = backend.Health, backend.Reason
			if kind, _, ok := strings.Cut(backend.FirstFailure, "/"); ok {
				path.FirstFailure = strings.ToLower(kind)
			}
			serviceType := row.service.Service.Type
			if serviceType == "" {
				serviceType = core.ServiceTypeClusterIP
			}
			service := fmt.Sprintf("%s · %s port %d", serviceType, row.port.Protocol, row.port.Port)
			if row.port.TargetPort.String() != "0" {
				service += " → " + row.port.TargetPort.String()
			}
			if row.port.NodePort > 0 {
				service += fmt.Sprintf(" · NodePort %d", row.port.NodePort)
			}
			path.Hops = append(path.Hops, client.RouteHop{Kind: "service", State: "observed", Evidence: "observed", Detail: service, Resource: &ref})
			if row.service.Service.Type == core.ServiceTypeLoadBalancer {
				path.Hops = append(path.Hops, loadBalancerHop(row.service))
			}
			kind, location := "endpoint", &ref
			if path.FirstFailure == "pod" {
				kind = "pod"
				if i, ok := b.graph.indices[backend.FirstFailure]; ok {
					node := b.graph.report.Nodes[i]
					location = &client.RouteObject{Kind: node.Kind, Namespace: node.Namespace, Name: node.Name, UID: node.UID, ResourceVersion: node.ResourceVersion}
				}
			}
			evidence := "observed"
			if slices.Contains([]string{"unknown", "unsupported"}, path.Health) {
				evidence = "unknown"
			}
			path.Hops = append(path.Hops, client.RouteHop{Kind: kind, State: path.Health, Evidence: evidence, Detail: path.Reason, Resource: location})
			if path.FirstFailure == "service" {
				for i := range path.Hops {
					if path.Hops[i].Kind == "service" {
						path.Hops[i].State, path.Hops[i].Detail = "failed", path.Reason
					}
				}
			}
		} else {
			path.Hops = append(path.Hops, client.RouteHop{Kind: "service", State: path.Health, Evidence: "observed", Detail: path.Reason, Resource: &ref})
		}
	} else if path.FirstFailure == "service" || path.Health == "unknown" && row.ingress != nil {
		evidence := "unknown"
		if path.Health == "failed" {
			evidence = "observed"
		}
		path.Hops = append(path.Hops, client.RouteHop{Kind: "service", State: path.Health, Evidence: evidence, Detail: path.Reason})
	}
	policy := "Effective policy is unverified."
	if policies := b.graph.list("NetworkPolicy"); policies != nil {
		if len(policies.objects) > 0 {
			policy = "Namespace NetworkPolicies are present. Their effect on this client path is unverified."
		} else {
			policy = "No namespace NetworkPolicies found. Other network restrictions may still apply."
		}
	}
	path.Hops = append(path.Hops, client.RouteHop{Kind: "policy", State: "unknown", Evidence: "unknown", Detail: policy})
	ingress, service := "", ""
	if row.ingress != nil {
		ingress = string(row.ingress.UID)
	}
	if row.service != nil {
		service = string(row.service.UID)
	}
	path.Id = lbToken([]any{ingress, service, path.Host, path.Path, row.pathType, path.Port, path.Label, path.Protocol})
	if b.seen[path.Id] {
		b.graph.warn("An ambiguous or duplicate route was omitted.")
		return
	}
	b.seen[path.Id] = true
	b.routes = append(b.routes, row)
}

func loadBalancerHop(svc *traceObject) client.RouteHop {
	ref := routeObject(svc)
	hop := client.RouteHop{Kind: "loadBalancer", State: "unknown", Evidence: "unknown", Detail: "No valid load balancer address observed.", Resource: &ref}
	for _, e := range svc.Status.LoadBalancer.Ingress {
		if routeAddress(e.IP) || validDNSHost(e.Hostname) {
			hop.State, hop.Evidence, hop.Detail = "observed", "observed", "An address is allocated. Client reachability is unverified."
			break
		}
	}
	return hop
}
