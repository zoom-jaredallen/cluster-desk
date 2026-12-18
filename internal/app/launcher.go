package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Read only the installed release identity. Never return Helm values, secrets,
// or a cluster DNS name as a browser destination.
func (s *Server) launcher(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ns := r.URL.Query().Get("namespace")
	if ns != "" && (!kube.Label(ns) || reservedNamespace(ns) && ns != "cluster-desk-lab") {
		return kube.E(400, "Choose an application namespace.")
	}
	scopes := []string{ns}
	if s.Mode == "managed" {
		if s.Managed == nil || !s.writable(r) || s.principal(r).role != "administrator" || ns != "" && !s.managesNamespace(r, ns) {
			return kube.E(403, "Application inventory is unavailable for this scope.")
		}
		if ns == "" && !s.allNamespaceAdmin(r) {
			scopes = s.Managed.namespaces
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	clients := kube.NewClients(s.Cluster.Base, c)
	dyn, err := clients.Dynamic()
	if err != nil {
		return workErr(err)
	}
	local := s.accountsEnabled()
	gvr := schema.GroupVersionResource{Group: helmGroup, Version: "v2", Resource: "helmreleases"}
	if local {
		gvr = schema.GroupVersionResource{Group: "helm.cattle.io", Version: "v1", Resource: "helmcharts"}
	}
	out := client.LauncherInventory{Items: []client.LauncherApp{}}
	// Do not guess a display name from the first node in a multi-node cluster.
	if s.ClusterName == "" && (s.Mode != "managed" || s.allNamespaceAdmin(r)) {
		if k, err := clients.CoreV1(); err == nil {
			lookup, cancel := context.WithTimeout(ctx, time.Second)
			nodes, err := k.Nodes().List(lookup, meta.ListOptions{Limit: 2})
			cancel()
			if err == nil && nodes.Continue == "" && len(nodes.Items) == 1 {
				out.NodeName = nodes.Items[0].Name
			}
		}
	}
	var specs []client.ManagedChange
	const limit = 100
	for _, scope := range scopes {
		if scope != "" && reservedNamespace(scope) && scope != "cluster-desk-lab" {
			continue
		}
		list, e := dyn.Resource(gvr).Namespace(scope).List(ctx, meta.ListOptions{LabelSelector: marketLabel, Limit: limit})
		if e != nil {
			// Optional Flux discovery must not hide native K3s applications.
			var problem *kube.Error
			if !local && errors.As(e, &problem) && problem.Code == http.StatusNotFound {
				continue
			}
			if len(scopes) == 1 {
				return workErr(e)
			}
			out.Partial = true
			continue
		}
		if list.GetContinue() != "" {
			out.Partial = true
		}
		for i := range list.Items {
			o := &list.Items[i]
			space := o.GetNamespace()
			if !kube.Label(space) || scope != "" && space != scope || reservedNamespace(space) && space != "cluster-desk-lab" || o.GetUID() == "" || o.GetDeletionTimestamp() != nil {
				continue
			}
			in, ok := marketRead(o, local)
			if !ok {
				continue
			}
			if len(specs) >= limit {
				out.Partial = true
				break
			}
			specs = append(specs, in)
			out.Items = append(out.Items, client.LauncherApp{Name: in.Name, Namespace: space, UID: string(o.GetUID()), Chart: in.Chart, Status: "Unknown"})
		}
	}
	// Do not run the full workspace diagnostics (pods, logs, metrics) per tile.
	jobs := make(chan int, len(specs))
	for i := range specs {
		jobs <- i
	}
	close(jobs)
	var group sync.WaitGroup
	for range min(4, len(specs)) {
		group.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				resolveLaunch(ctx, clients, specs[i], &out.Items[i])
			}
		})
	}
	group.Wait()
	s.appendApplicationRoutes(r, clients, ns, &out)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	output(w, 200, out)
	return nil
}

func resolveLaunch(ctx context.Context, c *kube.Clients, in client.ManagedChange, app *client.LauncherApp) {
	a, e := c.AppsV1()
	if e != nil {
		return
	}
	dep, e := a.Deployments(app.Namespace).Get(ctx, app.Name, meta.GetOptions{})
	if e != nil || !marketOwned(dep) {
		return
	}
	app.Status = "Starting"
	if dep.Spec.Template.Labels["desk-revision"] != marketRevision(in) || dep.Status.ObservedGeneration != dep.Generation || dep.Status.AvailableReplicas != 1 || dep.Status.UpdatedReplicas != 1 || dep.Status.Replicas != 1 {
		return
	}
	app.Status = "Ready"
	item := client.ManagedItem{Name: app.Name, UID: app.UID, Chart: app.Chart, Runtime: &client.MarketRuntime{}}
	marketRoute(ctx, c, app.Namespace, &item)
	rt := item.Runtime
	if rt.RouteState == "addressed" && !rt.Route.Withdrawing {
		host := rt.Route.Rules[0].Host
		scheme := "http://"
		for _, t := range rt.Route.Tls {
			if slices.Contains(t.Hosts, host) {
				scheme = "https://"
				break
			}
		}
		app.Address = scheme + host + "/"
		if app.Chart == "pihole" {
			app.Address += "admin/"
		}
	} else if rt.RouteState == "private" && app.Chart == "nginx" && in.Data["service"] == "LoadBalancer" {
		if k, err := c.CoreV1(); err == nil {
			if svc, err := k.Services(app.Namespace).Get(ctx, app.Name, meta.GetOptions{}); err == nil {
				app.Address = marketAddress(svc)
			}
		}
	} else if rt.RouteState != "private" {
		app.Status = "Check access"
	}
}
