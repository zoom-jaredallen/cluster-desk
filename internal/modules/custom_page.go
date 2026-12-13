package modules

import (
	"clusterdesk.local/clusterdesk/internal/projection"
	"context"

	"clusterdesk.local/clusterdesk/internal/kube"
	"errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	strict "sigs.k8s.io/json"
)

type resourcePage struct {
	Metadata struct {
		Continue string `json:"continue"`
	} `json:"metadata"`
	Items []resourceObject `json:"items"`
}

func listPage(ctx context.Context, c *kube.Clients, res resource, custom bool, namespace, cursor string) (resourcePage, error) {
	const limit = 100
	var page resourcePage
	if !custom {
		err := c.ListPage(ctx, gvr(res), namespace, cursor, limit, &page)
		return page, err
	}
	data, err := c.ViewerPage(ctx, gvr(res), namespace, cursor, limit)
	if err != nil {
		return page, err
	}
	// Unlike encoding/json this decoder never folds field names. A field of
	// another type can be valid for a CRD, so retain the exact-key fallback.
	if err := strict.UnmarshalCaseSensitivePreserveInts(data, &page); err != nil {
		var raw struct {
			Metadata struct {
				Continue string `json:"continue"`
			} `json:"metadata"`
			Items []map[string]any `json:"items"`
		}
		if e := strict.UnmarshalCaseSensitivePreserveInts(data, &raw); e != nil {
			return resourcePage{}, errors.New("invalid custom resource page")
		}
		page = resourcePage{}
		page.Metadata.Continue = raw.Metadata.Continue
		for _, v := range raw.Items {
			page.Items = append(page.Items, projection.Custom(v))
		}
	}
	if len(page.Items) > limit {
		return resourcePage{}, errors.New("server exceeded requested page size")
	}
	return page, nil
}

func customObject(item unstructured.Unstructured) resourceObject {
	return projection.Custom(item.Object)
}
