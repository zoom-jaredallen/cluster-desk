package kube

import (
	"context"

	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// ObjectPage validates the wire envelope before mapping its rows. The dynamic
// client's normal List decoder turns a missing or null items field into [].
func (c *Clients) ObjectPage(ctx context.Context, gvr schema.GroupVersionResource, kind, ns string, query PageQuery) ([]u.Unstructured, string, error) {
	page, err := ReadResourcePage[map[string]any](ctx, c, PageResource{GroupVersionResource: gvr, Kind: kind}, ns, query)
	if err != nil {
		return nil, "", err
	}
	version := gvr.GroupVersion().String()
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
