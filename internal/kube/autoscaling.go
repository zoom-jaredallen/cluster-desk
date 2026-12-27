package kube

import (
	"net/http"

	auto "k8s.io/api/autoscaling/v2"
	scaling "k8s.io/client-go/kubernetes/typed/autoscaling/v2"
)

var AutoscalerResource = auto.SchemeGroupVersion.WithResource("horizontalpodautoscalers")

func Autoscaling(base string, caller *http.Client) (*scaling.AutoscalingV2Client, error) {
	return scaling.NewForConfigAndClient(sdkWithLimit(base, caller, 8<<20))
}
