package inventory

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// The opaque cursor is a Kubernetes continuation token. Every page is fetched
// as the current caller, including after permission changes or a server restart.
type Page[T any] struct {
	Items    []T      `json:"items"`
	Cursor   string   `json:"cursor,omitempty"`
	Warnings []string `json:"warnings"`
}

func page(ctx context.Context, c *http.Client, endpoint string, q url.Values) (listResult, error) {
	limit := 50
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > 100 {
			return listResult{}, &APIError{400, "limit must be 1 through 100"}
		}
		limit = n
	}
	result := listPage(ctx, c, endpoint, q.Get("cursor"), limit)
	if result.err != nil {
		return result, result.err
	}
	if result.status == 410 {
		return result, &APIError{410, "List cursor expired. Restart from the first page."}
	}
	if result.status != 200 {
		return result, &APIError{result.status, "Cannot list the requested resources"}
	}
	return result, nil
}

func DiskPage(ctx context.Context, c *http.Client, base, ns string, q url.Values) (Page[Disk], error) {
	var out Page[Disk]
	result, err := page(ctx, c, strings.TrimRight(base, "/")+"/apis/cdi.kubevirt.io/v1beta1/namespaces/"+ns+"/datavolumes", q)
	if err != nil {
		return out, err
	}
	return Page[Disk]{Items: projectDisks(result.items), Cursor: result.cursor, Warnings: []string{}}, nil
}

func VMPage(ctx context.Context, c *http.Client, base, ns string, q url.Values) (Page[VM], error) {
	var out Page[VM]
	base = strings.TrimRight(base, "/")
	root := base + "/apis/kubevirt.io/v1/namespaces/" + ns
	result, err := page(ctx, c, root+"/virtualmachines", q)
	if err != nil {
		return out, err
	}
	out.Cursor = result.cursor
	out.Warnings = []string{}
	placement := func(path, label string) ([]*object, error) {
		joined := list(ctx, c, path)
		if joined.err != nil {
			return nil, joined.err
		}
		switch joined.status {
		case 200:
			return joined.items, nil
		case 403, 404, 503:
			out.Warnings = append(out.Warnings, label+": "+http.StatusText(joined.status))
			return nil, nil
		default:
			return nil, &APIError{joined.status, "Cannot read " + label}
		}
	}
	instances, err := placement(root+"/virtualmachineinstances", "Virtual machine instances")
	if err != nil {
		return out, err
	}
	nodes, err := placement(base+"/api/v1/nodes", "Nodes")
	if err != nil {
		return out, err
	}
	byName := map[string]string{}
	for _, node := range nodes {
		byName[node.Metadata.Name] = node.Status.NodeInfo.Architecture
	}
	out.Items = projectVMs(result.items, instances, byName)
	return out, nil
}
