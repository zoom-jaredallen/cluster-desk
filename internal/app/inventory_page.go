package app

import (
	"bytes"
	"context"
	"io"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	strict "sigs.k8s.io/json"
)

// One reader per traversal. The caller's SDK transport bounds every body.
// Only the byte buffer is reused. Decode every page into a fresh destination
// so an omitted field or cursor can never inherit the previous page's value.
type corePageReader[T any] struct {
	api                 coreclient.CoreV1Interface
	namespace, resource string
	buf                 bytes.Buffer
}

type inventoryList[T any] struct {
	meta.TypeMeta
	meta.ListMeta `json:"metadata"`
	Items         []T `json:"items"`
}

func (r *corePageReader[T]) read(ctx context.Context, opts meta.ListOptions) (*inventoryList[T], error) {
	body, err := r.api.RESTClient().Get().NamespaceIfScoped(r.namespace, r.namespace != "").
		Resource(r.resource).VersionedParams(&opts, scheme.ParameterCodec).Stream(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := readInventoryPage(&r.buf, body)
	if err != nil {
		return nil, err
	}
	var page inventoryList[T]
	invalid, err := strict.UnmarshalStrict(raw, &page, strict.DisallowDuplicateFields)
	if err != nil || len(invalid) > 0 || page.Items == nil || int64(len(page.Items)) > opts.Limit {
		return nil, errBadPage
	}
	return &page, nil
}

// The result aliases this traversal's scratch space until its next read.
// Drop unusually large backing arrays instead of carrying them across pages.
func readInventoryPage(buf *bytes.Buffer, body io.ReadCloser) ([]byte, error) {
	defer body.Close()
	buf.Reset()
	if _, err := buf.ReadFrom(body); err != nil {
		return nil, err
	}
	raw := buf.Bytes()
	if buf.Cap() > 1<<20 {
		*buf = bytes.Buffer{}
	}
	return raw, nil
}

// Core inventory responses can omit type metadata. Reject contradictory values.
func coreInventoryType(m meta.TypeMeta, kind string) bool {
	return (m.Kind == "" || m.Kind == kind) && (m.APIVersion == "" || m.APIVersion == "v1")
}
