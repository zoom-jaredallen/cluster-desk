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
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const maxLauncherItems = 500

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
	for _, scope := range scopes {
		if scope != "" && reservedNamespace(scope) && scope != "cluster-desk-lab" {
			continue
		}
		if len(specs) >= maxLauncherItems {
			out.Partial = true
			break
		}
		resource := dyn.Resource(gvr).Namespace(scope)
		firstPage := true
		err := evidencePages(ctx, func(ctx context.Context, opts meta.ListOptions) (*unstructured.UnstructuredList, error) {
			// Stop at the first overflow. A later page cannot restore
			// completeness or make any of these routes safe to offer.
			if out.Partial && len(specs) >= maxLauncherItems {
				return nil, errIncompleteEvidence
			}
			opts.LabelSelector = marketLabel
			firstPage = opts.Continue == ""
			return resource.List(ctx, opts)
		}, func(list *unstructured.UnstructuredList) []unstructured.Unstructured {
			return list.Items
		}, func(items []unstructured.Unstructured) {
			for i := range items {
				o := &items[i]
				space := o.GetNamespace()
				if !kube.Label(space) || scope != "" && space != scope || reservedNamespace(space) && space != "cluster-desk-lab" || o.GetUID() == "" || o.GetDeletionTimestamp() != nil {
					continue
				}
				in, ok := marketRead(o, local)
				if !ok {
					continue
				}
				if len(specs) >= maxLauncherItems {
					out.Partial = true
					return
				}
				specs = append(specs, in)
				out.Items = append(out.Items, client.LauncherApp{Name: in.Name, Namespace: space, UID: string(o.GetUID()), Chart: in.Chart, Status: "Unknown"})
			}
		})
		if err != nil {
			// Missing optional Flux APIs are normal. A failed continuation
			// cannot prove a complete snapshot, even if the API vanished.
			var problem *kube.Error
			if firstPage && !local && errors.As(err, &problem) && problem.Code == http.StatusNotFound {
				continue
			}
			if firstPage && len(scopes) == 1 && !errors.Is(err, errIncompleteEvidence) {
				return workErr(err)
			}
			out.Partial = true
		}
	}
	// A partial list cannot supply addresses. Preserve the metadata and
	// avoid spending the remaining deadline on unusable route checks.
	if !out.Partial {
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
	}
	s.appendApplicationRoutes(r, clients, ns, &out)
	if out.Partial {
		for i := range out.Items {
			out.Items[i].Address = ""
		}
	}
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
