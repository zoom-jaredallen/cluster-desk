package kube

import (
	"context"
	"net/http"

	authentication "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	authclient "k8s.io/client-go/kubernetes/typed/authentication/v1"
)

// VerifyCaller authenticates a bearer session before serving local metadata.
// No resource request would otherwise reach the API server on this path.
func VerifyCaller(ctx context.Context, caller *http.Client, base string) error {
	cfg, c := sdkWithLimit(base, caller, 1<<20)
	api, err := authclient.NewForConfigAndClient(cfg, c)
	if err != nil {
		return err
	}
	result, err := api.SelfSubjectReviews().Create(ctx, &authentication.SelfSubjectReview{}, metav1.CreateOptions{})
	if err != nil {
		return SDKError(err)
	}
	user := result.Status.UserInfo.Username
	if user == "" || user == "system:anonymous" {
		return E(401, "Kubernetes authentication required")
	}
	return nil
}
