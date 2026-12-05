package kube

import (
	"net/http"

	policy "k8s.io/client-go/kubernetes/typed/policy/v1"
)

// Policy reuses the caller's bounded transport for disruption budget reads.
func Policy(base string, caller *http.Client) (*policy.PolicyV1Client, error) {
	return policy.NewForConfigAndClient(sdkWithLimit(base, caller, 8<<20))
}
