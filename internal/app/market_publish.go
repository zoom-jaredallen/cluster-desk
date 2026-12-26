package app

import (
	"context"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
)

const marketReleaseUID = "clusterdesk.local/release-uid"
const marketServiceUID = "clusterdesk.local/service-uid"

func marketWebPort(s *core.Service, in client.IngressCreate, chart string) bool {
	port := 80
	if chart == "home-assistant" {
		port = 8123
	}
	if s.UID == "" || !marketOwned(s) || s.Name != in.Service || in.Name != s.Name+"-web" || in.Path != "/" || in.PathType != "Prefix" || in.Port != port || len(s.Spec.Selector) != 1 || s.Spec.Selector["desk-app"] != s.Name {
		return false
	}
	for _, p := range s.Spec.Ports {
		if p.Name == "http" && p.Protocol == "TCP" && int(p.Port) == port {
			return true
		}
	}
	return false
}
func (s *Server) bindMarketRoute(ctx context.Context, c *kube.Clients, svc *core.Service, in client.IngressCreate, want *netv1.Ingress, controller string) error {
	if controller != "traefik.io/ingress-controller" {
		return kube.E(400, "Choose a Traefik class.")
	}
	d, e := c.Dynamic()
	if e != nil {
		return e
	}
	gvr := schema.GroupVersionResource{Group: helmGroup, Version: "v2", Resource: "helmreleases"}
	if s.accountsEnabled() {
		gvr = schema.GroupVersionResource{Group: "helm.cattle.io", Version: "v1", Resource: "helmcharts"}
	}
	o, e := d.Resource(gvr).Namespace(svc.Namespace).Get(ctx, svc.Name, meta.GetOptions{})
	if e != nil {
		return workErr(e)
	}
	release, ok := marketRead(o, s.accountsEnabled())
	if !ok || string(o.GetUID()) != in.ReleaseUID || !marketWebPort(svc, in, release.Chart) {
		return kube.E(409, "The application or its web Service changed. Refresh the workspace.")
	}
	if want.Annotations == nil {
		want.Annotations = map[string]string{}
	}
	want.Annotations[marketReleaseUID] = in.ReleaseUID
	want.Annotations[marketServiceUID] = string(svc.UID)
	return nil
}

// Never offer a link from an unrelated or redirected route.
func marketRoute(ctx context.Context, c *kube.Clients, ns string, item *client.ManagedItem) {
	r := item.Runtime
	r.RouteState = "unavailable"
	n, err := c.NetworkingV1()
	if err != nil {
		return
	}
	ingress, err := n.Ingresses(ns).Get(ctx, item.Name+"-web", meta.GetOptions{})
	if kube.IsNotFound(err) {
		r.RouteState = "private"
		return
	}
	if err != nil {
		return
	}
	row := ingressSummary(ingress)
	r.RouteState = "conflict"
	if !row.Managed || len(row.Rules) != 1 || ingress.Annotations[marketReleaseUID] != item.UID {
		return
	}
	rule := row.Rules[0]
	if rule.Service != item.Name || rule.Host == "" || !kube.Name(rule.Host) {
		return
	}
	r.Route = &row
	r.RouteState = "changed"
	k, err := c.CoreV1()
	if err != nil {
		return
	}
	svc, err := k.Services(ns).Get(ctx, item.Name, meta.GetOptions{})
	if err != nil || string(svc.UID) != ingress.Annotations[marketServiceUID] || !marketWebPort(svc, client.IngressCreate{Name: row.Name, Path: rule.Path, PathType: rule.PathType, Service: rule.Service, Port: rule.Port}, item.Chart) {
		return
	}
	r.RouteState = "configured"
	if len(row.Addresses) > 0 {
		r.RouteState = "addressed"
	}
}

// A Service name is reusable. Prevent inadvertent publication on reinstallation.
func marketRouteGuard(ctx context.Context, c *kube.Clients, ns, name string) error {
	n, e := c.NetworkingV1()
	if e != nil {
		return e
	}
	return visitIngresses(ctx, n, ns, func(item *netv1.Ingress) error {
		incomplete := kube.E(502, "Cannot verify Ingress routes. Refresh the release before reusing this Service name.")
		if !kube.Name(item.Name) || item.UID == "" || item.ResourceVersion == "" ||
			(item.Spec.DefaultBackend == nil && len(item.Spec.Rules) == 0) {
			return incomplete
		}
		check := func(backend netv1.IngressBackend) error {
			if ref := backend.Resource; ref != nil {
				if backend.Service != nil || ref.Kind == "" || ref.Name == "" {
					return incomplete
				}
				return nil
			}
			svc := backend.Service
			if svc == nil || !kube.Label(svc.Name) {
				return incomplete
			}
			if svc.Name == name {
				return kube.E(409, "Withdraw the Ingress targeting this Service before removing or reusing the release name.")
			}
			port := svc.Port
			if port.Name != "" {
				if port.Number != 0 || len(validation.IsValidPortName(port.Name)) != 0 {
					return incomplete
				}
			} else if port.Number < 1 || port.Number > 65535 {
				return incomplete
			}
			return nil
		}
		if backend := item.Spec.DefaultBackend; backend != nil {
			if err := check(*backend); err != nil {
				return err
			}
		}
		for _, rule := range item.Spec.Rules {
			if rule.HTTP == nil || len(rule.HTTP.Paths) == 0 {
				return incomplete
			}
			for _, path := range rule.HTTP.Paths {
				if err := check(path.Backend); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
