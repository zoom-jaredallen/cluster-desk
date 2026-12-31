package kube

import (
	"context"
	"encoding/json"
	"strconv"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	core "k8s.io/client-go/kubernetes/typed/core/v1"
	strict "sigs.k8s.io/json"
)

// PageQuery contains only the query parameters forwarded to Kubernetes.
type PageQuery struct {
	Limit                                  int64
	Continue, LabelSelector, FieldSelector string
}

// PageResource defines type identity independently of the returned JSON.
// A nonstandard list kind must come from trusted local configuration.
type PageResource struct {
	schema.GroupVersionResource
	Kind     string
	ListKind string
}

func (r PageResource) MatchesList(identity meta.TypeMeta) bool {
	kind := r.ListKind
	if kind == "" {
		kind = r.Kind + "List"
	}
	return identity.Kind == kind && identity.APIVersion == r.GroupVersion().String()
}

type itemTypeValue string

func (v *itemTypeValue) UnmarshalJSON(raw []byte) error {
	var value string
	if json.Unmarshal(raw, &value) != nil || value == "" {
		return E(502, "Invalid resource type metadata.")
	}
	*v = itemTypeValue(value)
	return nil
}

// ItemType preserves absent row type fields and rejects a supplied null or
// empty value. Embed it in the projection or beside an SDK object to validate
// the identity during the same decode as the rest of the row.
type ItemType struct {
	ItemKind       itemTypeValue `json:"kind"`
	ItemAPIVersion itemTypeValue `json:"apiVersion"`
}

func (t ItemType) Matches(r PageResource) bool {
	return (t.ItemKind == "" || string(t.ItemKind) == r.Kind) &&
		(t.ItemAPIVersion == "" || string(t.ItemAPIVersion) == r.GroupVersion().String())
}

func (t ItemType) Meta() meta.TypeMeta {
	return meta.TypeMeta{Kind: string(t.ItemKind), APIVersion: string(t.ItemAPIVersion)}
}

type ResourcePage[T any] struct {
	meta.TypeMeta `json:",inline"`
	meta.ListMeta `json:"metadata"`
	Items         []T `json:"items"`
}

// DecodeResourcePage preserves the original envelope and rejects duplicate
// projected keys, wrong list identity and invalid page boundaries.
func DecodeResourcePage[T any](data []byte, res PageResource, query PageQuery) (ResourcePage[T], error) {
	var page ResourcePage[T]
	issues, err := strict.UnmarshalStrict(data, &page, strict.DisallowDuplicateFields)
	if err != nil || len(issues) > 0 || !res.MatchesList(page.TypeMeta) || !ValidPageBoundary(query, page.Continue, len(page.Items), page.Items != nil) {
		return ResourcePage[T]{}, E(502, "The cluster returned an incomplete or unexpected resource list.")
	}
	return page, nil
}

// ValidPageBoundary checks the decoded rows and continuation against the
// request. A missing or null items field is never an empty collection.
func ValidPageBoundary(query PageQuery, next string, count int, hasItems bool) bool {
	return hasItems && int64(count) <= query.Limit &&
		(next == "" || next != query.Continue)
}

func ReadResourcePage[T any](ctx context.Context, c *Clients, res PageResource, ns string, query PageQuery) (ResourcePage[T], error) {
	api, err := c.CoreV1()
	if err != nil {
		return ResourcePage[T]{}, err
	}
	data, err := pageBytes(ctx, api, res.GroupVersionResource, ns, query)
	if err != nil {
		return ResourcePage[T]{}, err
	}
	page, err := DecodeResourcePage[T](data, res, query)
	if ctx.Err() != nil {
		return ResourcePage[T]{}, ctx.Err()
	}
	return page, err
}

// ViewerPage shares the bounded discovery transport. Callers must validate
// the list identity before projecting rows.
func (c *Clients) ViewerPage(ctx context.Context, gvr schema.GroupVersionResource, ns string, query PageQuery) ([]byte, error) {
	api, err := c.discovery()
	if err != nil {
		return nil, err
	}
	return pageBytes(ctx, api, gvr, ns, query)
}

func pageBytes(ctx context.Context, api *core.CoreV1Client, gvr schema.GroupVersionResource, ns string, query PageQuery) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req := api.RESTClient().Get().AbsPath(groupPath(gvr.GroupVersion())).
		NamespaceIfScoped(ns, ns != "").Resource(gvr.Resource).
		SetHeader("Accept", "application/json").Param("limit", strconv.FormatInt(query.Limit, 10))
	if query.LabelSelector != "" {
		req = req.Param("labelSelector", query.LabelSelector)
	}
	if query.FieldSelector != "" {
		req = req.Param("fieldSelector", query.FieldSelector)
	}
	if query.Continue != "" {
		req = req.Param("continue", query.Continue)
	}
	b, err := req.DoRaw(ctx)
	return b, SDKError(err)
}
