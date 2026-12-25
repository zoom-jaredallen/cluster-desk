package modules

import (
	"context"
	"errors"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/projection"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	strict "sigs.k8s.io/json"
)

type resourcePage struct {
	meta.TypeMeta `json:",inline"`
	Metadata      struct {
		Continue string `json:"continue"`
	} `json:"metadata"`
	Items []resourceObject `json:"items"`
}

func listPage(ctx context.Context, c *kube.Clients, res resource, custom bool, namespace, cursor string) (resourcePage, error) {
	const limit = 100
	var page resourcePage
	if custom {
		data, err := c.ViewerPage(ctx, gvr(res), namespace, cursor, limit)
		if err != nil {
			return resourcePage{}, err
		}
		page, err = decodeCustomPage(data, limit)
		if err != nil {
			return resourcePage{}, err
		}
	} else if err := c.ListPage(ctx, gvr(res), namespace, cursor, limit, &page); err != nil {
		return resourcePage{}, err
	}
	if page.Items == nil || len(page.Items) > limit {
		return resourcePage{}, errors.New("invalid resource page size")
	}
	// The reader separately filters rows without an exact namespace match.
	for i := range page.Items {
		if page.Items[i].Metadata.Name == "" {
			return resourcePage{}, errors.New("missing resource name")
		}
	}
	return page, nil
}

func decodeCustomPage(data []byte, limit int) (resourcePage, error) {
	var page resourcePage
	// Unlike encoding/json this decoder never folds field names. A field of
	// another type can be valid for a CRD, so retain the exact-key fallback.
	if err := strict.UnmarshalCaseSensitivePreserveInts(data, &page); err != nil {
		var raw struct {
			Metadata struct {
				Continue string `json:"continue"`
			} `json:"metadata"`
			Items []map[string]any `json:"items"`
		}
		if e := strict.UnmarshalCaseSensitivePreserveInts(data, &raw); e != nil || raw.Items == nil || len(raw.Items) > limit {
			return resourcePage{}, errors.New("invalid custom resource page")
		}
		page = resourcePage{Items: make([]resourceObject, len(raw.Items))}
		page.Metadata.Continue = raw.Metadata.Continue
		for i, v := range raw.Items {
			page.Items[i] = projection.Custom(v)
		}
	}
	return page, nil
}

func customObject(item unstructured.Unstructured) resourceObject {
	return projection.Custom(item.Object)
}
