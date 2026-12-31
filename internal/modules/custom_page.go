package modules

import (
	"context"
	"encoding/json"
	"errors"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/projection"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	strict "sigs.k8s.io/json"
)

type projectedRow struct {
	Kind       json.RawMessage `json:"kind"`
	APIVersion json.RawMessage `json:"apiVersion"`
	projection.Object
}

type resourcePage = kube.ResourcePage[projectedRow]

func pageResource(res resource) kube.PageResource {
	return kube.PageResource{GroupVersionResource: gvr(res), Kind: res.Kind, ListKind: string(res.ListKind)}
}

func matchingType(value json.RawMessage, wanted string) bool {
	if value == nil {
		return true
	}
	var decoded string
	return json.Unmarshal(value, &decoded) == nil && decoded == wanted
}

func listPage(ctx context.Context, c *kube.Clients, res resource, custom bool, namespace, cursor string) (resourcePage, error) {
	query := kube.PageQuery{Continue: cursor, Limit: 100}
	id := pageResource(res)
	var page resourcePage
	var err error
	if custom {
		var data []byte
		data, err = c.ViewerPage(ctx, gvr(res), namespace, query)
		if err == nil {
			page, err = decodeCustomPage(data, id, query)
		}
	} else {
		page, err = kube.ReadResourcePage[projectedRow](ctx, c, id, namespace, query)
	}
	if err != nil {
		return resourcePage{}, err
	}
	if err := ctx.Err(); err != nil {
		return resourcePage{}, err
	}
	version := id.GroupVersion().String()
	for _, row := range page.Items {
		if !matchingType(row.Kind, id.Kind) || !matchingType(row.APIVersion, version) || row.Metadata.Name == "" {
			return resourcePage{}, errors.New("invalid resource identity")
		}
	}
	// The reader separately filters rows without an exact namespace match.
	return page, nil
}

func decodeCustomPage(data []byte, id kube.PageResource, query kube.PageQuery) (resourcePage, error) {
	var page resourcePage
	issues, err := strict.UnmarshalStrict(data, &page, strict.DisallowDuplicateFields)
	if len(issues) > 0 {
		return resourcePage{}, errors.New("duplicate resource page fields")
	}
	if err == nil {
		if !id.MatchesList(page.TypeMeta) || !kube.ValidPageBoundary(query, page.Continue, len(page.Items), page.Items != nil) {
			return resourcePage{}, errors.New("invalid custom resource page")
		}
		return page, nil
	}
	// A custom schema can give a familiar field a different type. Retain
	// exact-key projection in that case, after validating the same envelope.
	raw, err := kube.DecodeResourcePage[map[string]any](data, id, query)
	if err != nil {
		return resourcePage{}, err
	}
	page = resourcePage{TypeMeta: raw.TypeMeta, ListMeta: raw.ListMeta, Items: make([]projectedRow, len(raw.Items))}
	version := id.GroupVersion().String()
	for i, row := range raw.Items {
		if kind, found := row["kind"]; found && kind != id.Kind {
			return resourcePage{}, errors.New("unexpected custom resource kind")
		}
		if apiVersion, found := row["apiVersion"]; found && apiVersion != version {
			return resourcePage{}, errors.New("unexpected custom resource version")
		}
		page.Items[i].Object = projection.Custom(row)
	}
	return page, nil
}

func customObject(item unstructured.Unstructured) resourceObject {
	return projection.Custom(item.Object)
}
