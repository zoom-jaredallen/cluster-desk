package app

import (
	"context"
	"net/url"
	"strconv"

	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// A partial consumer scan cannot establish that a disk is unused. Propagate
// failures even after finding candidates, and never silently restart a list.
func runtimePages(read func(meta.ListOptions) (string, error)) error {
	opts := meta.ListOptions{Limit: 100}
	for {
		next, err := read(opts)
		if err != nil {
			return kube.SDKError(err)
		}
		if next == "" {
			return nil
		}
		if next == opts.Continue {
			return kube.E(502, "Cluster returned a repeated continuation token")
		}
		opts.Continue = next
	}
}

func corePages[T any](ctx context.Context, q *runtimeReview, path string, visit func(*T)) error {
	return runtimePages(func(opts meta.ListOptions) (string, error) {
		var page struct {
			Metadata meta.ListMeta
			Items    []T
		}
		params := url.Values{"limit": {strconv.FormatInt(opts.Limit, 10)}}
		if opts.Continue != "" {
			params.Set("continue", opts.Continue)
		}
		if err := kube.JSON(ctx, q.http, "GET", q.base+path+"?"+params.Encode(), "", nil, &page); err != nil {
			return "", err
		}
		if page.Items == nil {
			return "", kube.E(502, "Cluster returned an incomplete resource list")
		}
		for i := range page.Items {
			visit(&page.Items[i])
		}
		return page.Metadata.Continue, nil
	})
}
