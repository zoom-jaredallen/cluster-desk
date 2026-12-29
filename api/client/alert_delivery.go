package client

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
)

const alertDeliveryRoot = "/api/v1/operations/alerts/"

func (c *Client) AlertDelivery(ctx context.Context) (AlertDelivery, error) {
	return requestExtensionJSON[AlertDelivery](ctx, c, http.MethodGet, alertDeliveryRoot+"delivery", nil)
}

func postAlert[T any](ctx context.Context, c *Client, step string, in any) (T, error) {
	body, err := json.Marshal(in)
	if err != nil {
		var zero T
		return zero, err
	}
	return requestExtensionJSON[T](ctx, c, http.MethodPost, alertDeliveryRoot+step, bytes.NewReader(body))
}

func (c *Client) PreviewAlertRule(ctx context.Context, in AlertRuleRequest) (AlertRulePreview, error) {
	return postAlert[AlertRulePreview](ctx, c, "rules/preview", in)
}

func (c *Client) ReviewAlertSilence(ctx context.Context, in SilenceRequest) (SilenceResult, error) {
	return postAlert[SilenceResult](ctx, c, "silences/review", in)
}

// ApplyAlertSilence uses the review ID as the idempotency key. When the result
// is uncertain, check the same receipt before requesting another review.
func (c *Client) ApplyAlertSilence(ctx context.Context, in SilenceApply) (SilenceResult, error) {
	return postAlert[SilenceResult](ctx, c, "silences/apply", in)
}

// CheckAlertSilence returns an existing receipt without submitting a silence.
// If the original apply did not arrive, this retires the unused review.
func (c *Client) CheckAlertSilence(ctx context.Context, in SilenceApply) (SilenceResult, error) {
	return postAlert[SilenceResult](ctx, c, "silences/receipt", in)
}
