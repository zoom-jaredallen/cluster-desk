package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

// Capacity lists one page of nodes and the totals for all observed architectures.
func (c *Client) Capacity(ctx context.Context, limit int, next string, metrics bool) (CapacityReport, error) {
	if limit < 1 || limit > 100 {
		return CapacityReport{}, errors.New("expected 1 to 100 nodes per page")
	}
	q := url.Values{"limit": {strconv.Itoa(limit)}, "metrics": {strconv.FormatBool(metrics)}}
	if next != "" {
		q.Set("continue", next)
	}
	return requestExtensionJSON[CapacityReport](ctx, c, http.MethodGet, "/api/v1/operations/capacity?"+q.Encode(), nil)
}

// PreviewCapacity estimates placement without changing or reserving resources.
func (c *Client) PreviewCapacity(ctx context.Context, namespace string, draft CapacityDraft) (CapacityReport, error) {
	if len(namespace) > 63 || !label.MatchString(namespace) {
		return CapacityReport{}, errors.New("expected a single valid namespace")
	}
	body, err := json.Marshal(draft)
	if err != nil {
		return CapacityReport{}, err
	}
	return requestExtensionJSON[CapacityReport](ctx, c, http.MethodPost, "/api/v1/namespaces/"+namespace+"/operations/capacity/preview", bytes.NewReader(body))
}
