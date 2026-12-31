package app

import (
	"context"
	"errors"
	"net/http"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	typed "k8s.io/client-go/kubernetes/typed/apps/v1"
)

// Project releases as we page. Keep only validated install settings and response
// rows across pages, never the embedded chart content or Deployment bodies.
func marketInventory(ctx context.Context, c *kube.Clients, gvr schema.GroupVersionResource, kind, ns, name, uid string, local bool, out *client.ManagedList) error {
	seen := make(map[string]bool)
	var duplicate bool
	add := func(o *u.Unstructured) {
		in, ok := marketRead(o, local)
		if !ok || o.GetUID() == "" {
			return
		}
		if seen[in.Name] {
			duplicate = true
			return
		}
		seen[in.Name] = true
		item := client.ManagedItem{
			Name: in.Name, UID: string(o.GetUID()), ResourceVersion: o.GetResourceVersion(),
			Chart: in.Chart, Version: in.Version, Data: in.Data,
			Status: "Reconciling", Actions: []string{"delete"},
		}
		if !local {
			item.Status = fluxStatus(o)
		}
		if out.CanCreate {
			item.Actions = append(item.Actions, "update")
			if prev, ok := marketPrevious(o, in); ok {
				item.Actions = append(item.Actions, "rollback")
				item.History = []string{prev.Version}
				item.Values = marketRecord(prev)
			}
		}
		out.Items = append(out.Items, item)
	}
	detail := name != "" || uid != ""
	if detail {
		if !kube.Label(name) || uid == "" {
			return kube.E(400, "Specify an application and its release identity.")
		}
		d, err := c.Dynamic()
		if err != nil {
			return workErr(err)
		}
		o, err := d.Resource(gvr).Namespace(ns).Get(ctx, name, meta.GetOptions{})
		if err != nil {
			return workErr(err)
		}
		if o.GetNamespace() != ns || o.GetName() != name || string(o.GetUID()) != uid {
			return kube.E(409, "This release has been replaced. Open it again from Applications.")
		}
		add(o)
	} else {
		err := scopedPages(ctx, ns, func(opts meta.ListOptions) ([]u.Unstructured, string, error) {
			opts.LabelSelector = marketLabel
			return c.ObjectPage(ctx, gvr, kind, ns, kube.PageQuery{Limit: opts.Limit, Continue: opts.Continue, LabelSelector: opts.LabelSelector})
		}, add)
		if err != nil {
			return workErr(err)
		}
	}
	if duplicate {
		return kube.E(502, "Duplicate application in the release inventory.")
	}
	if len(out.Items) == 0 || (!detail && !local) {
		return nil
	}
	a, err := c.AppsV1()
	if err != nil {
		return workErr(err)
	}
	deps := a.Deployments(ns)
	if len(out.Items) > 1 {
		err := joinMarketDeployments(ctx, deps, ns, out.Items)
		// Some roles permit GET on named objects only. Never turn a failed
		// continuation, timeout or malformed response into a burst of GETs.
		if err != errNamedDeploymentReads {
			return err
		}
	}
	for i := range out.Items {
		item := &out.Items[i]
		in := marketInstall(item)
		if err := ctx.Err(); err != nil {
			return err
		}
		dep, err := deps.Get(ctx, in.Name, meta.GetOptions{})
		if err != nil {
			dep = nil
		}
		if local {
			switch {
			case err == nil:
				item.Status = marketDeploymentStatus(dep, ns, in)
			case !kube.IsNotFound(err):
				item.Status = "Unknown"
			}
		}
		if detail {
			item.Runtime = marketRuntime(ctx, c, ns, in, dep)
			marketRoute(ctx, c, ns, item)
		}
	}
	return ctx.Err()
}

var errNamedDeploymentReads = errors.New("only named deployment reads available")

func marketInstall(item *client.ManagedItem) client.ManagedChange {
	return client.ManagedChange{Name: item.Name, Chart: item.Chart, Version: item.Version, Data: item.Data}
}

func joinMarketDeployments(ctx context.Context, deps typed.DeploymentInterface, ns string, items []client.ManagedItem) error {
	index := make(map[string]*client.ManagedItem, len(items))
	for i := range items {
		index[items[i].Name] = &items[i]
	}
	// The bundled charts put desk-app on the Pod template only. Filtering
	// Deployment metadata by that label would silently drop valid installs.
	duplicate := false
	err := scopedPages(ctx, ns, func(opts meta.ListOptions) ([]apps.Deployment, string, error) {
		page, err := deps.List(ctx, opts)
		if err != nil {
			var denied *kube.Error
			if opts.Continue == "" && errors.As(err, &denied) && denied.Code == http.StatusForbidden {
				return nil, "", errNamedDeploymentReads
			}
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(dep *apps.Deployment) {
		if item, ok := index[dep.Name]; ok {
			if item == nil {
				duplicate = true
				return
			}
			item.Status = marketDeploymentStatus(dep, ns, marketInstall(item))
			index[dep.Name] = nil
		}
	})
	if err == nil && duplicate {
		return kube.E(502, "Duplicate application deployment in the inventory.")
	}
	return err
}

func marketDeploymentOwned(dep *apps.Deployment, ns, name string) bool {
	return dep != nil && dep.UID != "" && dep.Namespace == ns && dep.Name == name && marketOwned(dep) && dep.Spec.Template.Labels["desk-app"] == name
}
func marketDeploymentCurrent(dep *apps.Deployment, rev string) bool {
	return dep.Generation > 0 && dep.Status.ObservedGeneration == dep.Generation && dep.Spec.Template.Labels["desk-revision"] == rev
}
func marketDeploymentStatus(dep *apps.Deployment, ns string, in client.ManagedChange) string {
	if !marketDeploymentOwned(dep, ns, in.Name) || !marketDeploymentCurrent(dep, marketRevision(in)) {
		return "Reconciling"
	}
	s := dep.Status
	if dep.Spec.Replicas == nil || *dep.Spec.Replicas != 1 || s.Replicas != 1 || s.UpdatedReplicas != 1 || s.AvailableReplicas != 1 || s.ReadyReplicas != 1 || s.UnavailableReplicas != 0 {
		return "Waiting for pod"
	}
	return "Ready"
}
