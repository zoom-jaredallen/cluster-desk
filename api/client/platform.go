package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

var platformID = regexp.MustCompile(`^[a-zA-Z0-9_-]+([.][a-zA-Z0-9_-]+)*$`)

// CustomResourceTypes returns the session's allowed namespaced definitions.
func (c *Client) CustomResourceTypes(ctx context.Context, namespace string) (CustomResourceTypes, error) {
	if _, err := automationPath(namespace); err != nil {
		return CustomResourceTypes{}, err
	}
	return requestExtensionJSON[CustomResourceTypes](ctx, c, http.MethodGet, "/api/v1/operations/custom-resource-types?namespace="+namespace, nil)
}

func customResourcePath(namespace, id, version string) (string, error) {
	base, err := automationPath(namespace)
	if err != nil {
		return "", err
	}
	if len(id) > 4096 || !platformID.MatchString(id) || len(version) > 63 || !label.MatchString(version) {
		return "", errors.New("invalid resource type or version")
	}
	return base + "custom-resources/" + id, nil
}

// CustomResources reads one page using the opaque ID returned by CustomResourceTypes.
func (c *Client) CustomResources(ctx context.Context, namespace, id, version string, limit int, cursor string) (CustomResourceList, error) {
	base, err := customResourcePath(namespace, id, version)
	if err != nil {
		return CustomResourceList{}, err
	}
	if limit < 1 || limit > 100 {
		return CustomResourceList{}, errors.New("expected 1 to 100 instances per page")
	}
	q := url.Values{"version": {version}, "limit": {strconv.Itoa(limit)}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	return requestExtensionJSON[CustomResourceList](ctx, c, http.MethodGet, base+"?"+q.Encode(), nil)
}

func (c *Client) CustomResourceDetail(ctx context.Context, namespace, id, version, name, uid string) (CustomResourceDetail, error) {
	base, err := customResourcePath(namespace, id, version)
	if err != nil {
		return CustomResourceDetail{}, err
	}
	if _, err := deploymentPath(namespace, name); err != nil || uid == "" {
		return CustomResourceDetail{}, errors.New("expected a resource name and UID")
	}
	q := url.Values{"version": {version}, "uid": {uid}}
	return requestExtensionJSON[CustomResourceDetail](ctx, c, http.MethodGet, base+"/"+name+"?"+q.Encode(), nil)
}

func (c *Client) NamespaceProfiles(ctx context.Context) (NamespaceProfileList, error) {
	return requestExtensionJSON[NamespaceProfileList](ctx, c, http.MethodGet, "/api/v1/namespace-profiles", nil)
}
func (c *Client) ReviewNamespaceSetup(ctx context.Context, in NamespaceSetupRequest) (NamespaceSetupResult, error) {
	return imageChange[NamespaceSetupResult](ctx, c, "/api/v1/namespace-setups/review", in)
}
func (c *Client) ApplyNamespaceSetup(ctx context.Context, in NamespaceSetupRequest) (NamespaceSetupResult, error) {
	return imageChange[NamespaceSetupResult](ctx, c, "/api/v1/namespace-setups/apply", in)
}
func (c *Client) NamespaceSetup(ctx context.Context, id string) (NamespaceSetupResult, error) {
	if len(id) > 128 || !proposalID.MatchString(id) {
		return NamespaceSetupResult{}, errors.New("invalid setup request ID")
	}
	return requestExtensionJSON[NamespaceSetupResult](ctx, c, http.MethodGet, "/api/v1/namespace-setups/"+id, nil)
}
