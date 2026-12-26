package client

import (
	"context"
	"errors"
	"net/url"
	"strconv"
)

// Incidents reads one on-demand page. Pass zero for the default page size.
func (c *Client) Incidents(ctx context.Context, namespace, cursor string, limit int) (IncidentInboxResult, error) {
	var result IncidentInboxResult
	if namespace != "" && (len(namespace) > 63 || !label.MatchString(namespace)) || limit < 0 || limit > 100 {
		return result, errors.New("invalid incident namespace or page size")
	}
	q := url.Values{}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	if cursor != "" {
		q.Set("continue", cursor)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	err := c.read(ctx, "/api/v1/operations/incidents?"+q.Encode(), &result)
	return result, err
}
