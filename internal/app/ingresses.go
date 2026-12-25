package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	networking "k8s.io/client-go/kubernetes/typed/networking/v1"
)

const ingressFieldManager = "cluster-desk-ingress"
const ingressManager = "clusterdesk.local/managed-ingress"
const ingressCertificate = "clusterdesk.local/ingress-certificate"

func (s *Server) registerIngresses(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	const root = "/api/v1/namespaces/{ns}"
	route("GET /api/v1/ingresses", false, s.ingresses)
	route("GET "+root+"/ingress-options", false, s.ingressOptions)
	route("GET "+root+"/ingresses/{name}", false, s.ingresses)
	route("POST "+root+"/ingresses", true, s.createIngress)
	route("DELETE "+root+"/ingresses/{name}", true, s.withdrawIngress)
}

func ingressOwned(v *netv1.Ingress) bool {
	if v.Labels[ingressManager] != "true" || len(v.OwnerReferences) != 0 || externallyManaged(v.ObjectMeta) || len(v.Spec.Rules) == 0 || v.Spec.IngressClassName == nil {
		return false
	}
	// A copied label is insufficient. Leave routes taken over by a different
	// spec manager at their source, while allowing controller status updates.
	owned := false
	for _, entry := range v.ManagedFields {
		if entry.Subresource != "" || entry.FieldsV1 == nil {
			continue
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(entry.FieldsV1.Raw, &fields) != nil {
			return false
		}
		spec, ok := fields["f:spec"]
		if !ok {
			continue
		}
		if entry.Manager != ingressFieldManager {
			return false
		}
		var keys map[string]json.RawMessage
		if json.Unmarshal(spec, &keys) != nil {
			return false
		}
		owned = owned || (keys["f:rules"] != nil && keys["f:ingressClassName"] != nil && (len(v.Spec.TLS) == 0 || keys["f:tls"] != nil))
	}
	return owned
}

func ingressRule(host, path, pathType string, backend netv1.IngressBackend) client.IngressRule {
	rule := client.IngressRule{Host: host, Path: path, PathType: pathType}
	if backend.Service != nil {
		rule.Service = backend.Service.Name
		rule.Port = int(backend.Service.Port.Number)
		rule.PortName = backend.Service.Port.Name
	}
	if backend.Resource != nil {
		rule.Resource = backend.Resource.Kind + " " + backend.Resource.Name
	}
	return rule
}

func ingressSummary(v *netv1.Ingress) client.IngressSummary {
	row := client.IngressSummary{
		Name: v.Name, Namespace: v.Namespace, UID: string(v.UID), Version: v.ResourceVersion,
		Managed: ingressOwned(v), Withdrawing: v.DeletionTimestamp != nil,
		Rules: []client.IngressRule{}, Tls: []client.IngressTLS{}, Addresses: []string{},
	}
	if v.Spec.IngressClassName != nil {
		row.ClassName = *v.Spec.IngressClassName
	} else {
		row.ClassName = v.Annotations["kubernetes.io/ingress.class"]
	}
	for _, host := range v.Spec.Rules {
		if host.HTTP == nil || len(host.HTTP.Paths) == 0 {
			row.Rules = append(row.Rules, ingressRule(host.Host, "", "", netv1.IngressBackend{}))
			continue
		}
		for _, path := range host.HTTP.Paths {
			var kind string
			if path.PathType != nil {
				kind = string(*path.PathType)
			}
			row.Rules = append(row.Rules, ingressRule(host.Host, path.Path, kind, path.Backend))
		}
	}
	if v.Spec.DefaultBackend != nil {
		row.Rules = append(row.Rules, ingressRule("", "", "Default", *v.Spec.DefaultBackend))
	}
	for _, t := range v.Spec.TLS {
		row.Tls = append(row.Tls, client.IngressTLS{Hosts: append([]string{}, t.Hosts...), Secret: t.SecretName})
	}
	for _, address := range v.Status.LoadBalancer.Ingress {
		for _, value := range []string{address.IP, address.Hostname} {
			if value != "" && !slices.Contains(row.Addresses, value) {
				row.Addresses = append(row.Addresses, value)
			}
		}
	}
	if row.Managed && len(row.Tls) == 1 {
		row.Certificate = v.Annotations[ingressCertificate]
	}
	return row
}

func (s *Server) ingresses(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if s.Mode == "proxy-viewer" {
		return kube.E(403, "Ingress inventory requires cluster access.")
	}
	ctx := r.Context()
	clients := kube.NewClients(s.Cluster.Base, h)
	api, err := clients.NetworkingV1()
	if err != nil {
		return err
	}
	if name := r.PathValue("name"); name != "" {
		v, err := api.Ingresses(r.PathValue("ns")).Get(ctx, name, meta.GetOptions{})
		if err != nil {
			return kube.SDKError(err)
		}
		row := ingressSummary(v)
		readIngressBackends(ctx, clients, &row)
		output(w, 200, row)
		return nil
	}
	ns := r.URL.Query().Get("namespace")
	if ns != "" && !kube.Label(ns) {
		return kube.E(400, "Invalid namespace.")
	}
	result := client.IngressList{Items: []client.IngressSummary{}}
	err = visitIngresses(ctx, api, ns, func(v *netv1.Ingress) error {
		result.Items = append(result.Items, ingressSummary(v))
		return nil
	})
	if err != nil {
		return err
	}
	output(w, 200, result)
	return nil
}

func (s *Server) ingressOptions(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if s.Mode == "proxy-viewer" {
		return kube.E(403, "Ingress options require cluster access.")
	}
	ctx, ns := r.Context(), r.PathValue("ns")
	clients := kube.NewClients(s.Cluster.Base, h)
	network, err := clients.NetworkingV1()
	if err != nil {
		return err
	}
	services, err := clients.CoreV1()
	if err != nil {
		return err
	}
	var classes []client.IngressClassOption
	var backends []client.IngressServiceOption
	out := client.IngressOptions{
		Classes: []client.IngressClassOption{}, Services: []client.IngressServiceOption{},
		Warnings: []string{}, CertificateEnabled: s.Modules.Enabled("certificates"),
	}
	err = networkPages(ctx, "", func(o meta.ListOptions) ([]netv1.IngressClass, string, error) {
		l, e := network.IngressClasses().List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(v *netv1.IngressClass) {
		if v.DeletionTimestamp == nil && v.Spec.Controller != "" {
			classes = append(classes, client.IngressClassOption{
				Name: v.Name, Controller: v.Spec.Controller, Default: v.Annotations["ingressclass.kubernetes.io/is-default-class"] == "true",
			})
		}
	})
	if err == nil {
		out.Classes = append(out.Classes, classes...)
	} else {
		out.Warnings = append(out.Warnings, ingressOptionsWarning(err, "Ingress classes"))
	}
	err = networkPages(ctx, ns, func(o meta.ListOptions) ([]core.Service, string, error) {
		l, e := services.Services(ns).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(v *core.Service) {
		if !ingressBackendService(v) {
			return
		}
		option := client.IngressServiceOption{Name: v.Name, Ports: []client.IngressServicePort{}}
		for _, p := range v.Spec.Ports {
			if p.Protocol == core.ProtocolTCP && p.Port > 0 && p.Port <= 65535 {
				option.Ports = append(option.Ports, client.IngressServicePort{Name: p.Name, Port: int(p.Port)})
			}
		}
		if len(option.Ports) > 0 {
			backends = append(backends, option)
		}
	})
	if err == nil {
		out.Services = append(out.Services, backends...)
	} else {
		out.Warnings = append(out.Warnings, ingressOptionsWarning(err, "Services"))
	}
	output(w, 200, out)
	return nil
}

func ingressOptionsWarning(err error, resource string) string {
	var problem *kube.Error
	if errors.As(err, &problem) {
		switch problem.Code {
		case 401, 403:
			return resource + " cannot be listed with the current permissions."
		case 404:
			return resource + " API is unavailable."
		}
	}
	return resource + " could not be listed. Refresh to try again."
}

func ingressBackendService(v *core.Service) bool {
	// A selector ties this route to a namespace workload. ExternalName and
	// manually supplied endpoints can instead target arbitrary network peers.
	return v.DeletionTimestamp == nil && len(v.Spec.Selector) > 0 && v.Spec.Type != core.ServiceTypeExternalName
}

func ingressServicePort(v *core.Service, port int, name string) *core.ServicePort {
	for i := range v.Spec.Ports {
		p := &v.Spec.Ports[i]
		if p.Protocol == core.ProtocolTCP && (name != "" && p.Name == name || name == "" && int(p.Port) == port) {
			return p
		}
	}
	return nil
}

func readIngressBackends(ctx context.Context, clients *kube.Clients, row *client.IngressSummary) {
	const maxBackends = 12
	api, err := clients.CoreV1()
	if err != nil {
		return
	}
	names := []string{}
	for _, rule := range row.Rules {
		if validServiceName(rule.Service) && !slices.Contains(names, rule.Service) {
			names = append(names, rule.Service)
			if len(names) == maxBackends {
				break
			}
		}
	}
	if len(names) == 0 {
		return
	}
	services := make(map[string]*core.Service, len(names))
	missing := make(map[string]bool)
	for _, name := range names {
		service, err := api.Services(row.Namespace).Get(ctx, name, meta.GetOptions{})
		if err == nil {
			services[name] = service
		} else {
			var problem *kube.Error
			missing[name] = errors.As(kube.SDKError(err), &problem) && problem.Code == 404
		}
	}
	byService, sliceError := lbSlices(ctx, clients, row.Namespace, names)
	for i := range row.Rules {
		rule := &row.Rules[i]
		if rule.Service == "" {
			continue
		}
		svc := services[rule.Service]
		switch {
		case missing[rule.Service]:
			rule.Diagnostic = "Service is missing"
		case svc == nil:
			rule.Diagnostic = "Service could not be verified"
		case svc.DeletionTimestamp != nil:
			rule.Diagnostic = "Service is being withdrawn"
		case svc.Spec.Type == core.ServiceTypeExternalName:
			rule.Diagnostic = "ExternalName Service"
		default:
			p := ingressServicePort(svc, rule.Port, rule.PortName)
			if p == nil {
				rule.Diagnostic = "TCP Service port is missing"
				continue
			}
			if sliceError != nil || svc.Spec.PublishNotReadyAddresses {
				rule.Diagnostic = "Endpoint readiness unknown"
				continue
			}
			backendSlices := slices.DeleteFunc(slices.Clone(byService[row.Namespace+"/"+rule.Service]), func(sl discovery.EndpointSlice) bool {
				return !slices.ContainsFunc(sl.Ports, func(ep discovery.EndpointPort) bool {
					name := ""
					if ep.Name != nil {
						name = *ep.Name
					}
					return ep.Port != nil && name == p.Name && (ep.Protocol == nil || *ep.Protocol == core.ProtocolTCP)
				})
			})
			status := lbSummary(svc, backendSlices, true, false)
			if !status.Known {
				rule.Diagnostic = "Endpoint readiness unknown"
			} else {
				rule.Diagnostic = fmt.Sprintf("%d / %d endpoints ready", status.Ready, status.Total)
			}
		}
	}
}

// A selector alone cannot exclude manually supplied EndpointSlices. Check
// each destination against live selected Pods. An empty Service may scale up.
func verifyIngressEndpoints(ctx context.Context, clients *kube.Clients, service *core.Service) error {
	ns := service.Namespace
	byService, err := lbSlices(ctx, clients, ns, []string{service.Name})
	if err != nil {
		return err
	}
	endpoints := byService[ns+"/"+service.Name]
	if len(endpoints) == 0 {
		return nil
	}
	api, err := clients.CoreV1()
	if err != nil {
		return err
	}
	selector := labels.SelectorFromSet(service.Spec.Selector)
	addresses := map[string]map[string]bool{}
	err = networkPages(ctx, ns, func(o meta.ListOptions) ([]core.Pod, string, error) {
		o.LabelSelector = selector.String()
		page, e := api.Pods(ns).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return page.Items, page.Continue, nil
	}, func(p *core.Pod) {
		if p.Namespace != ns || p.UID == "" || !selector.Matches(labels.Set(p.Labels)) {
			return
		}
		ips := map[string]bool{}
		for _, ip := range p.Status.PodIPs {
			ips[ip.IP] = true
		}
		addresses[p.Name+"/"+string(p.UID)] = ips
	})
	if err != nil {
		return err
	}
	unsafe := kube.E(409, "The Service has endpoints that cannot be verified against its selected pods. Check EndpointSlice ownership and retry.")
	for i := range endpoints {
		sl := &endpoints[i]
		owner := meta.GetControllerOf(sl)
		if sl.Labels[discovery.LabelManagedBy] != "endpointslice-controller.k8s.io" || owner == nil || owner.Kind != "Service" || owner.APIVersion != "v1" || owner.Name != service.Name || owner.UID != service.UID {
			return unsafe
		}
		for _, ep := range sl.Endpoints {
			ref := ep.TargetRef
			if ref == nil || ref.Kind != "Pod" || ref.Namespace != ns || ref.UID == "" || len(ep.Addresses) == 0 {
				return unsafe
			}
			ips := addresses[ref.Name+"/"+string(ref.UID)]
			for _, ip := range ep.Addresses {
				if ip == "" || !ips[ip] {
					return unsafe
				}
			}
		}
	}
	return nil
}

// Stop requesting pages once a conflict has been established. A clean result
// requires complete, namespace-checked inventory within the network budget.
func visitIngresses(ctx context.Context, api networking.NetworkingV1Interface, ns string, visit func(*netv1.Ingress) error) error {
	var conflict error
	err := networkPages(ctx, ns, func(o meta.ListOptions) ([]netv1.Ingress, string, error) {
		if conflict != nil {
			return nil, "", conflict
		}
		page, err := api.Ingresses(ns).List(ctx, o)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(v *netv1.Ingress) {
		if conflict == nil {
			conflict = visit(v)
		}
	})
	if err != nil {
		return err
	}
	return conflict
}
