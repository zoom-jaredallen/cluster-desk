package modules

import (
	"clusterdesk.local/clusterdesk/internal/projection"
	"context"

	"clusterdesk.local/clusterdesk/internal/kube"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type resourcePage struct {
	Metadata struct{ Continue string }
	Items    []resourceObject
}

func listPage(ctx context.Context, c *kube.Clients, res resource, custom bool, namespace, cursor string) (resourcePage, error) {
	const limit = 100
	var page resourcePage
	if !custom {
		err := c.ListPage(ctx, gvr(res), namespace, cursor, limit, &page)
		return page, err
	}
	api, err := c.Dynamic()
	if err != nil {
		return page, err
	}
	objects, err := api.Resource(gvr(res)).Namespace(namespace).List(ctx, metav1.ListOptions{Limit: limit, Continue: cursor})
	if err != nil {
		return page, kube.SDKError(err)
	}
	page.Metadata.Continue = objects.GetContinue()
	for _, item := range objects.Items {
		page.Items = append(page.Items, customObject(item))
	}
	return page, nil
}

func customObject(item unstructured.Unstructured) resourceObject {
	return projection.Custom(item.Object)
}
