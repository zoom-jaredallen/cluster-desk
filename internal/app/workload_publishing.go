package app

import (
	"encoding/json"
	"maps"
	"net/http"
	"strconv"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

// A selector match explains traffic, never write authority. All mutations go
// through the existing Service and Ingress review endpoints with live checks.
func (s *Server) workloadPublishing(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ns, name, uid := r.PathValue("ns"), r.PathValue("name"), r.URL.Query().Get("uid")
	if s.Mode == "managed" && !s.managesNamespace(r, ns) {
		return kube.E(403, "Namespace access required.")
	}
	if uid == "" {
		return kube.E(400, "Select a live Deployment.")
	}
	ctx := r.Context()
	clients := kube.NewClients(s.Cluster.Base, h)
	apps, err := clients.AppsV1()
	if err != nil {
		return err
	}
	dep, err := apps.Deployments(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	if dep.Namespace != ns || dep.Name != name || string(dep.UID) != uid || dep.ResourceVersion == "" {
		return kube.E(409, "Deployment changed. Reopen it from Workloads.")
	}
	out := client.WorkloadPublishing{
		Target:   client.LBTarget{Kind: "Deployment", Name: name, UID: uid, Version: dep.ResourceVersion},
		Services: []client.LBService{}, Ports: []client.LBPort{}, Ingresses: []client.IngressSummary{}, Warnings: []string{},
	}
	sel := dep.Spec.Selector
	if externallyManaged(dep.ObjectMeta) || k3sManaged(dep.ObjectMeta) || len(dep.OwnerReferences) > 0 {
		out.Target.Reason = "This Deployment is managed elsewhere. Change networking at its source."
	} else if sel == nil || len(sel.MatchLabels) == 0 || len(sel.MatchExpressions) > 0 {
		out.Target.Reason = "Publishing requires a simple Deployment label selector."
	}
	seen := map[string]bool{}
	for _, container := range dep.Spec.Template.Spec.Containers {
		for _, p := range container.Ports {
			protocol := string(p.Protocol)
			if protocol == "" {
				protocol = "TCP"
			}
			target := strconv.Itoa(int(p.ContainerPort))
			if (protocol != "TCP" && protocol != "UDP") || seen[protocol+target] || len(out.Ports) >= 64 {
				continue
			}
			seen[protocol+target] = true
			portName := p.Name
			if portName == "" {
				portName = "port-" + target
			}
			out.Ports = append(out.Ports, client.LBPort{Name: portName, Protocol: protocol, Port: int(p.ContainerPort), Target: target})
		}
	}
	api, err := clients.CoreV1()
	if err != nil {
		return err
	}
	var services []core.Service
	var names []string
	selected := map[string]bool{}
	truncated := false
	err = scopedPages(ctx, ns, func(o meta.ListOptions) ([]core.Service, string, error) {
		l, e := api.Services(ns).List(ctx, o)
		if e != nil {
			return nil, "", e
		}
		return l.Items, l.Continue, nil
	}, func(svc *core.Service) {
		if len(svc.Spec.Selector) == 0 || svc.Spec.Type == core.ServiceTypeExternalName || !labels.SelectorFromSet(svc.Spec.Selector).Matches(labels.Set(dep.Spec.Template.Labels)) {
			return
		}
		if len(services) >= 100 {
			truncated = true
			return
		}
		selected[svc.Name] = true
		services = append(services, *svc)
		names = append(names, svc.Name)
	})
	if err != nil {
		return err
	}
	slices, sliceErr := lbSlices(ctx, clients, ns, names)
	if sliceErr != nil {
		out.Warnings = append(out.Warnings, "Endpoint readiness unavailable. Check EndpointSlice access.")
	}
	for i := range services {
		svc := &services[i]
		row := lbSummary(svc, slices[ns+"/"+svc.Name], sliceErr == nil, false)
		if lbManageable(svc) == nil && out.Target.Reason == "" && maps.Equal(svc.Spec.Selector, sel.MatchLabels) {
			ref := svc.OwnerReferences[0]
			row.Managed = ref.Kind == "Deployment" && ref.APIVersion == "apps/v1" && ref.Name == name && string(ref.UID) == uid
			row.Editable = row.Managed
		}
		out.Services = append(out.Services, row)
	}
	if len(names) > 0 {
		network, e := clients.NetworkingV1()
		if e != nil {
			return e
		}
		err = scopedPages(ctx, ns, func(o meta.ListOptions) ([]networking.Ingress, string, error) {
			l, e := network.Ingresses(ns).List(ctx, o)
			if e != nil {
				return nil, "", e
			}
			return l.Items, l.Continue, nil
		}, func(in *networking.Ingress) {
			row := ingressSummary(in)
			for _, rule := range row.Rules {
				if !selected[rule.Service] {
					continue
				}
				if len(out.Ingresses) >= 100 {
					truncated = true
					return
				}
				// Never offer whole-resource withdrawal for a shared rule set.
				row.Managed = row.Managed && len(row.Rules) == 1 && in.Spec.DefaultBackend == nil
				out.Ingresses = append(out.Ingresses, row)
				return
			}
		})
		if err != nil {
			out.Ingresses = []client.IngressSummary{}
			out.Warnings = append(out.Warnings, "Ingress inventory unavailable. Routes may still exist.")
		}
	}
	if truncated {
		out.Warnings = append(out.Warnings, "Only the first 100 matching Services and Ingresses are shown. Check Networking for all routes.")
	}
	data, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if len(data) > 512*1024 {
		return kube.E(503, "Routing data exceeds the display limit. Inspect Services in Networking.")
	}
	output(w, 200, out)
	return nil
}
