package app

import (
	"context"
	"encoding/json"
	"slices"

	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	typedcore "k8s.io/client-go/kubernetes/typed/core/v1"
)

// Resources can be inventoried by a Flux Kustomization without owner
// references or labels. Only a missing API or a complete negative check
// permits a standalone change.
func verifyNoFluxInventory(ctx context.Context, clients *kube.Clients, api typedcore.CoreV1Interface, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	gvr := driftResources["Kustomization"]
	raw, err := api.RESTClient().Get().AbsPath("/apis/" + gvr.Group).DoRaw(ctx)
	if err != nil {
		if storageReadState(err, false) == "missing" {
			return nil
		}
		return diagnosticReadError(err, "Could not confirm whether Flux owns this resource.")
	}
	blocked := kube.E(409, "Could not rule out Flux ownership. Check the Flux Kustomization inventory.")
	var group meta.APIGroup
	if json.Unmarshal(raw, &group) != nil || group.Kind != "APIGroup" || group.Name != gvr.Group || !slices.ContainsFunc(group.Versions, func(v meta.GroupVersionForDiscovery) bool {
		return v.GroupVersion == gvr.GroupVersion().String() && v.Version == gvr.Version
	}) {
		return blocked
	}
	dyn, err := clients.Dynamic()
	if err != nil {
		return blocked
	}
	budget := rolloutMaxPages
	return rolloutList(ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]u.Unstructured, string, error) {
		page, err := dyn.Resource(gvr).List(ctx, opts)
		if err != nil {
			return nil, "", diagnosticReadError(err, "Flux ownership inventory is unavailable.")
		}
		if page.GetKind() != "KustomizationList" || page.GetAPIVersion() != gvr.GroupVersion().String() {
			return nil, "", blocked
		}
		return page.Items, page.GetContinue(), nil
	}, func(item *u.Unstructured) error {
		if !rolloutIdentity(item, "", "") || item.GetAPIVersion() != gvr.GroupVersion().String() || item.GetKind() != "Kustomization" {
			return blocked
		}
		entries, found, err := u.NestedSlice(item.Object, "status", "inventory", "entries")
		if err != nil || !found {
			return blocked
		}
		for _, v := range entries {
			entry, ok := v.(map[string]any)
			if !ok || gitText(entry, "id") == "" || slices.Contains(ids, gitText(entry, "id")) {
				return blocked
			}
		}
		return nil
	})
}
