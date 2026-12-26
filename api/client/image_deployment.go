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

func imageChange[T any](ctx context.Context, c *Client, endpoint string, input any) (T, error) {
	var zero T
	b, e := json.Marshal(input)
	if e != nil {
		return zero, e
	}
	return requestExtensionJSON[T](ctx, c, http.MethodPost, endpoint, bytes.NewReader(b))
}
func (c *Client) ReviewImageDeployment(ctx context.Context, ns string, in ImageDeploymentInput) (ImageDeploymentResult, error) {
	return c.imageDeployment(ctx, ns, "review", in)
}
func (c *Client) ApplyImageDeployment(ctx context.Context, ns string, in ImageDeploymentInput) (ImageDeploymentResult, error) {
	return c.imageDeployment(ctx, ns, "apply", in)
}
func (c *Client) imageDeployment(ctx context.Context, ns, action string, in ImageDeploymentInput) (ImageDeploymentResult, error) {
	if !label.MatchString(ns) || len(ns) > 63 || ns != in.Draft.Namespace {
		return ImageDeploymentResult{}, errors.New("expected matching namespace")
	}
	return imageChange[ImageDeploymentResult](ctx, c, "/api/v1/namespaces/"+ns+"/image-deployments/"+action, in)
}
func (c *Client) ImageDeploymentProgress(ctx context.Context, ns, id string) (ImageDeploymentResult, error) {
	if !label.MatchString(ns) || len(ns) > 63 || !label.MatchString(id) || len(id) > 63 {
		return ImageDeploymentResult{}, errors.New("expected namespace and deployment ID")
	}
	return requestExtensionJSON[ImageDeploymentResult](ctx, c, http.MethodGet, "/api/v1/namespaces/"+ns+"/image-deployments/"+id, nil)
}
func (c *Client) PrivateTemplates(ctx context.Context, limit int, next string) (PrivateTemplateList, error) {
	if limit < 1 || limit > 100 {
		return PrivateTemplateList{}, errors.New("choose 1 to 100 templates")
	}
	q := url.Values{"limit": {strconv.Itoa(limit)}, "continue": {next}}
	return requestExtensionJSON[PrivateTemplateList](ctx, c, http.MethodGet, "/api/v1/private-templates?"+q.Encode(), nil)
}
func (c *Client) PrivateTemplateVersion(ctx context.Context, id string, rev int) (PrivateTemplateV1, error) {
	if !label.MatchString(id) || len(id) > 63 || rev < 1 {
		return PrivateTemplateV1{}, errors.New("expected template name and revision")
	}
	return requestExtensionJSON[PrivateTemplateV1](ctx, c, http.MethodGet, "/api/v1/private-templates/"+id+"/versions/"+strconv.Itoa(rev), nil)
}
func (c *Client) ReviewPrivateTemplate(ctx context.Context, in PrivateTemplateInput) (PrivateTemplateResult, error) {
	return imageChange[PrivateTemplateResult](ctx, c, "/api/v1/private-templates/review", in)
}
func (c *Client) ApplyPrivateTemplate(ctx context.Context, in PrivateTemplateInput) (PrivateTemplateResult, error) {
	return imageChange[PrivateTemplateResult](ctx, c, "/api/v1/private-templates/apply", in)
}
