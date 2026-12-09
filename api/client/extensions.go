package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"
)

// Capabilities returns the enabled inventory modules and features.
func (c *Client) Capabilities(ctx context.Context) (Capabilities, error) {
	return requestExtensionJSON[Capabilities](ctx, c, http.MethodGet, "/api/v1/capabilities", nil)
}

// Extensions lists the external viewers and trust metadata visible to the caller.
func (c *Client) Extensions(ctx context.Context) (ExtensionInventory, error) {
	return requestExtensionJSON[ExtensionInventory](ctx, c, http.MethodGet, "/api/v1/extensions", nil)
}

// ReviewExtension submits a signed viewer change for review. The server checks
// the caller and inventory revision before returning the artifacts for Git.
func (c *Client) ReviewExtension(ctx context.Context, in ExtensionRequest) (ExtensionPlan, error) {
	if !utf8.ValidString(in.Manifest) {
		return ExtensionPlan{}, errors.New("extension manifest must contain valid UTF-8")
	}
	data, err := json.Marshal(in)
	if err != nil {
		return ExtensionPlan{}, errors.New("could not encode extension review")
	}
	return requestExtensionJSON[ExtensionPlan](ctx, c, http.MethodPost, "/api/v1/extensions/review", bytes.NewReader(data))
}

func requestExtensionJSON[T any](ctx context.Context, c *Client, method, path string, body io.Reader) (T, error) {
	var empty T
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return empty, errors.New("could not create Cluster Desk request")
	}
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-ClusterDesk-Request", "1")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, errors.New("could not contact Cluster Desk")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return empty, &HTTPError{Status: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, errors.New("could not read Cluster Desk response")
	}
	if len(data) > MaxResponseBytes {
		return empty, errors.New("Cluster Desk response exceeds 4 MiB limit")
	}
	var out *T
	if err := json.Unmarshal(data, &out); err != nil || out == nil {
		// A canceled handler can return a clean EOF with an incomplete body.
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		return empty, errors.New("invalid Cluster Desk JSON response")
	}
	return *out, nil
}
