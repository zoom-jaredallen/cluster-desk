package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

// ApplicationTrace reads one page of a UID-bound application graph.
// Append its nodes and edges to the previous pages until Continue is empty.
func (c *Client) ApplicationTrace(ctx context.Context, namespace, kind, name, uid, continuation string, limit int) (ApplicationTrace, error) {
	if len(namespace) > 63 || !label.MatchString(namespace) || name == "" || kind == "" || uid == "" || limit < 0 || limit > 100 {
		return ApplicationTrace{}, errors.New("expected a namespace, kind, name, UID and a page size of at most 100")
	}
	q := url.Values{"kind": {kind}, "name": {name}, "uid": {uid}}
	if limit != 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if continuation != "" {
		q.Set("continue", continuation)
	}
	return requestExtensionJSON[ApplicationTrace](ctx, c, http.MethodGet, "/api/v1/namespaces/"+namespace+"/operations/application-trace?"+q.Encode(), nil)
}
