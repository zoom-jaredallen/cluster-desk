package kube

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"sync"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	netutil "k8s.io/apimachinery/pkg/util/net"
	core "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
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
	if err := ctx.Err(); err != nil {
		return ResourcePage[T]{}, err
	}
	req := pageRequest(api, res.GroupVersionResource, ns, query)
	buf := pageBuffers.Get().(*bytes.Buffer)
	defer func() {
		if resetPage(buf) {
			pageBuffers.Put(buf)
		}
	}()
	data, err := readPage(ctx, req, buf)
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b, err := pageRequest(api, gvr, ns, query).DoRaw(ctx)
	return b, SDKError(err)
}

// Pool only scratch storage. Strict decoding owns all returned strings and
// RawMessages. The viewer returns raw bytes to its caller and cannot reuse this.
var pageBuffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

func resetPage(buf *bytes.Buffer) bool {
	if buf.Cap() > 256<<10 {
		return false
	}
	clear(buf.Bytes())
	buf.Reset()
	return true
}

func readPage(ctx context.Context, req *rest.Request, buf *bytes.Buffer) ([]byte, error) {
	// Stream keeps the caller transport, including its MaxBytesReader. It
	// does not retry transient GET failures itself. Hand these back to the
	// standard client-go retry path, never retry a status or partial read.
	body, err := req.Stream(ctx)
	if err != nil {
		if status, ok := SDKError(err).(*Error); ok {
			return nil, status
		}
		if ctx.Err() == nil && (netutil.IsConnectionReset(err) || netutil.IsProbableEOF(err) || netutil.IsHTTP2ConnectionLost(err)) {
			data, err := req.MaxRetries(9).DoRaw(ctx)
			return data, SDKError(err)
		}
		return nil, SDKError(err)
	}
	defer body.Close()
	if _, err := buf.ReadFrom(body); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func pageRequest(api *core.CoreV1Client, gvr schema.GroupVersionResource, ns string, query PageQuery) *rest.Request {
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
	return req
}
