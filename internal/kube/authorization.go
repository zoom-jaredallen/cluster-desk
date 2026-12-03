package kube

import (
	"context"
	"net/http"

	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Review uses the same HTTP identity as the requested operation. A failed
// review is inconclusive. Never substitute the server's service account.
func Review(ctx context.Context, c *http.Client, base string, a auth.ResourceAttributes) (bool, error) {
	return NewClients(base, c).Review(ctx, a)
}
func (c *Clients) Review(ctx context.Context, a auth.ResourceAttributes) (bool, error) {
	api, err := c.AuthorizationV1()
	if err != nil {
		return false, err
	}
	result, err := api.SelfSubjectAccessReviews().Create(ctx, &auth.SelfSubjectAccessReview{Spec: auth.SelfSubjectAccessReviewSpec{ResourceAttributes: &a}}, meta.CreateOptions{})
	if err != nil {
		return false, SDKError(err)
	}
	if result.Status.EvaluationError != "" {
		return false, E(503, "Kubernetes could not complete the access review")
	}
	return result.Status.Allowed && !result.Status.Denied, nil
}
