package app

import (
	"context"
	"errors"
	"net/http"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// A canceled request must retain its cause. Otherwise expose the upstream
// status and a caller-supplied safe message, never the upstream error body.
func operationError(err error, message string) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var upstream *kube.Error
	if errors.As(kube.SDKError(err), &upstream) {
		return kube.E(upstream.Code, message)
	}
	return kube.E(http.StatusBadGateway, message)
}
