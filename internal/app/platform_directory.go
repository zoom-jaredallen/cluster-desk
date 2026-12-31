package app

import (
	"net/http"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func (q managedResource) directory(w http.ResponseWriter) error {
	query := q.request.URL.Query()
	name := query.Get("name")
	if name != "" && !kube.Name(name) {
		return kube.E(400, "Invalid name.")
	}
	namesOnly := q.gvr.Resource == "namespaces" && query.Get("view") == "scope"
	if namesOnly && name != "" {
		return kube.E(400, "Scope selection requires a namespace list.")
	}
	result := client.ManagedList{Items: []client.ManagedItem{}}
	// Avoid permission and ownership lookups and storage inventory for the scope picker.
	summarize := func(o *u.Unstructured) client.ManagedItem {
		return client.ManagedItem{Name: o.GetName(), Actions: []string{}}
	}
	if !namesOnly {
		result.CanCreate = q.allow("create", "")
		if q.gvr.Resource == "helmreleases" && name == "" {
			result.Sources = q.helmSources()
		}
		summarize = q.summarizer(name)
	}
	if name != "" {
		o, err := q.read(name)
		if err != nil {
			return err
		}
		result.Items = append(result.Items, summarize(o))
	} else if err := q.listDirectory(&result, namesOnly, summarize); err != nil {
		return err
	}
	if q.gvr.Resource == "namespaces" && name == "" && !namesOnly {
		directoryStorage(q.request.Context(), q.dyn, result.Items)
	}
	output(w, 200, result)
	return nil
}

func (q managedResource) listDirectory(result *client.ManagedList, namesOnly bool, summarize func(*u.Unstructured) client.ManagedItem) error {
	// A cluster may send short or empty pages with distinct continuation
	// tokens. Bound requests as well as rows. The compact namespace picker
	// can still return up to 32,000 names in 128 full pages.
	const maxItems, maxPages = 2000, 128
	seen := map[string]bool{}
	cursor := ""
	for {
		items, next, err := q.directoryPage(cursor, namesOnly)
		if err != nil {
			return err
		}
		count := len(result.Items) + len(items)
		if !namesOnly && (count > maxItems || count == maxItems && next != "") {
			return kube.E(413, "Too many resources in this scope.")
		}
		for i := range items {
			result.Items = append(result.Items, summarize(&items[i]))
		}
		if next == "" {
			return nil
		}
		if len(seen) >= maxPages-1 {
			return kube.E(502, "Resource listing exceeded the page limit. Narrow the scope or check the API server.")
		}
		if seen[next] {
			return kube.E(502, "Resource listing stalled. Refresh to retry.")
		}
		seen[next] = true
		cursor = next
	}
}

func (q managedResource) directoryPage(cursor string, namesOnly bool) ([]u.Unstructured, string, error) {
	if q.gvr.Resource == "secrets" {
		return q.secretPage("", cursor)
	}
	opts := meta.ListOptions{Limit: 50, Continue: cursor}
	if namesOnly {
		opts.Limit = 250
	}
	list, err := q.api.List(q.request.Context(), opts)
	if err != nil {
		return nil, "", workErr(err)
	}
	return list.Items, list.GetContinue(), nil
}

// Resolve permissions and namespace ownership once for the whole response.
func (q managedResource) summarizer(name string) func(*u.Unstructured) client.ManagedItem {
	k, ctx, dyn := q.gvr.Resource, q.request.Context(), q.dyn
	patch, del := q.allow("patch", name), q.allow("delete", name)
	var guard namespaceGuard
	if k == "namespaces" {
		guard = q.server.namespaceGuard(ctx, dyn)
	}
	return func(o *u.Unstructured) client.ManagedItem {
		v := managedSummary(k, o, name != "")
		if k == "namespaces" {
			v = guard.summary(o)
			if name != "" {
				namespaceImpact(ctx, dyn, &v)
			}
		}
		v.Actions = slices.DeleteFunc(v.Actions, func(a string) bool {
			if a == "delete" {
				return !del
			}
			return !patch
		})

		return v
	}
}

func (q managedResource) helmSources() []string {
	var sources []string
	dyn, ctx, ns := q.dyn, q.request.Context(), q.namespace
	// Discovery is optional. Keep manual references available with narrower RBAC.
	repos := dyn.Resource(schema.GroupVersionResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmrepositories"})
	scopes := []string{ns}
	if ns != "flux-system" {
		scopes = append(scopes, "flux-system")
	}
	for _, scope := range scopes {
		list, e := repos.Namespace(scope).List(ctx, meta.ListOptions{Limit: 100})
		if e == nil {
			for i := range list.Items {
				sources = append(sources, scope+"/"+list.Items[i].GetName())
			}
		}
	}

	slices.Sort(sources)
	return sources
}
