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

func imageRegistryPage(ns string, limit int, next string) (url.Values, error) {
	if !label.MatchString(ns) || len(ns) > 63 || limit < 1 || limit > 100 || len(next) > 256 {
		return nil, errors.New("expected a namespace and valid image page")
	}
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if next != "" {
		q.Set("continue", next)
	}
	return q, nil
}
func (c *Client) ImageRegistries(ctx context.Context, ns string, limit int, next string) (ImageProfiles, error) {
	q, err := imageRegistryPage(ns, limit, next)
	if err != nil {
		return ImageProfiles{}, err
	}
	return requestExtensionJSON[ImageProfiles](ctx, c, http.MethodGet, "/api/v1/namespaces/"+ns+"/image-registries?"+q.Encode(), nil)
}
func (c *Client) ImageTags(ctx context.Context, ns, id, repository string, limit int, next string) (ImageTags, error) {
	q, err := imageRegistryPage(ns, limit, next)
	if err != nil {
		return ImageTags{}, err
	}
	if !label.MatchString(id) || len(id) > 63 || repository == "" {
		return ImageTags{}, errors.New("expected an image registry profile and repository")
	}
	q.Set("repository", repository)
	return requestExtensionJSON[ImageTags](ctx, c, http.MethodGet, "/api/v1/namespaces/"+ns+"/image-registries/"+id+"/tags?"+q.Encode(), nil)
}
func (c *Client) ResolveImage(ctx context.Context, ns string, in ImageSelection) (ImageResolution, error) {
	if !label.MatchString(ns) || len(ns) > 63 {
		return ImageResolution{}, errors.New("expected a namespace")
	}
	b, err := json.Marshal(in)
	if err != nil {
		return ImageResolution{}, err
	}
	return requestExtensionJSON[ImageResolution](ctx, c, http.MethodPost, "/api/v1/namespaces/"+ns+"/images/resolve", bytes.NewReader(b))
}
