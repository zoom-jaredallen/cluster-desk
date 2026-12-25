package kube

import (
	"context"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	strict "sigs.k8s.io/json"
)

// ObjectPage validates the wire envelope before mapping its rows. The dynamic
// client's normal List decoder turns a missing or null items field into [].
// That loses the distinction between incomplete evidence and an empty scope.
func (c *Clients) ObjectPage(ctx context.Context, gvr schema.GroupVersionResource, kind, ns string, opts meta.ListOptions) ([]u.Unstructured, string, error) {
	api, err := c.CoreV1()
	if err != nil {
		return nil, "", err
	}
	data, err := pageBytes(ctx, api, gvr, ns, opts)
	if err != nil {
		return nil, "", err
	}
	var page struct {
		meta.TypeMeta `json:",inline"`
		meta.ListMeta `json:"metadata"`
		Items         []map[string]any `json:"items"`
	}
	version := gvr.GroupVersion().String()
	if err := strict.UnmarshalCaseSensitivePreserveInts(data, &page); err != nil || page.APIVersion != version || page.Kind != kind+"List" || page.Items == nil || int64(len(page.Items)) > opts.Limit {
		return nil, "", E(502, "The cluster returned an incomplete resource list.")
	}
	rows := make([]u.Unstructured, len(page.Items))
	for i, m := range page.Items {
		if m == nil {
			return nil, "", E(502, "The cluster returned an invalid resource.")
		}
		// Kubernetes may omit both type fields from individual list members.
		_, hasKind := m["kind"]
		_, hasVersion := m["apiVersion"]
		if !hasKind && !hasVersion {
			m["apiVersion"], m["kind"] = version, kind
		}
		if m["apiVersion"] != version || m["kind"] != kind {
			return nil, "", E(502, "Unexpected resource type in inventory.")
		}
		rows[i].Object = m
	}
	return rows, page.Continue, nil
}
