package kube

import (
	"net/http"

	batch "k8s.io/client-go/kubernetes/typed/batch/v1"
)

func Batch(base string, c *http.Client) (*batch.BatchV1Client, error) {
	return batch.NewForConfigAndClient(sdkWithLimit(base, c, 8<<20))
}
