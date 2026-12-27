package app

import (
	"encoding/json"
	"slices"

	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

// Namespace adoption is optional. Profile writes always check ownership,
// including the inventory of reconcilers that leave no tracking labels.
// Only absence of the entire group establishes that Flux is not installed.
// A missing v1 endpoint after discovery, denied list or partial inventory
// cannot authorize a write.
func (q *setupSession) fluxOwners(api coreclient.CoreV1Interface) (namespace, policy, verified bool) {
	ctx := q.r.Context()
	gvr := driftResources["Kustomization"]
	data, err := api.RESTClient().Get().AbsPath("/apis/" + gvr.Group).DoRaw(ctx)
	if err != nil {
		return false, false, storageReadState(err, false) == "missing"
	}
	var group meta.APIGroup
	if json.Unmarshal(data, &group) != nil || group.Kind != "APIGroup" || group.Name != gvr.Group || !slices.ContainsFunc(group.Versions, func(v meta.GroupVersionForDiscovery) bool {
		return v.GroupVersion == gvr.GroupVersion().String() && v.Version == gvr.Version
	}) {
		return false, false, false
	}
	type owner struct {
		meta.TypeMeta
		Metadata meta.ObjectMeta `json:"metadata"`
		Status   struct {
			Inventory struct {
				Entries []struct {
					ID string `json:"id"`
				} `json:"entries"`
			} `json:"inventory"`
		} `json:"status"`
	}
	budget := rolloutMaxPages
	invalid := kube.E(502, "Could not verify Flux inventory.")
	err = rolloutList(ctx, &budget, meta.ListOptions{}, func(opts meta.ListOptions) ([]owner, string, error) {
		var page struct {
			meta.TypeMeta
			Metadata meta.ListMeta `json:"metadata"`
			Items    []owner       `json:"items"`
		}
		if err := q.clients.ListPage(ctx, gvr, "", opts.Continue, opts.Limit, &page); err != nil {
			return nil, "", err
		}
		if page.Kind != "KustomizationList" || page.APIVersion != gvr.GroupVersion().String() {
			return nil, "", invalid
		}
		return page.Items, page.Metadata.Continue, nil
	}, func(o *owner) error {
		if o.Kind != "Kustomization" || o.APIVersion != gvr.GroupVersion().String() || !rolloutIdentity(&o.Metadata, "", "") || o.Status.Inventory.Entries == nil {
			return invalid
		}
		for _, entry := range o.Status.Inventory.Entries {
			switch entry.ID {
			case "":
				return invalid
			case "_" + q.in.Namespace + "__Namespace":
				namespace = true
			case q.in.Namespace + "_" + setupName + "__ResourceQuota":
				policy = true
			case q.in.Namespace + "_" + setupName + "__LimitRange":
				policy = policy || len(q.profile.DefaultRequest) > 0
			}
		}
		return nil
	})
	return namespace, policy, err == nil
}
