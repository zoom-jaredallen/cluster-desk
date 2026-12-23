package app

import (
	"context"
	"encoding/json"
	"io"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
)

// Existing workloads only contribute scheduled demand and PVC conflicts.
// Keep the Kubernetes resource types and use PodRequests for accounting.
// Environment, annotations and managed fields can dwarf the scheduling data.
type demandContainer struct {
	Resources     core.ResourceRequirements    `json:"resources"`
	RestartPolicy *core.ContainerRestartPolicy `json:"restartPolicy"`
}

type scheduledPod struct {
	Metadata struct {
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Spec struct {
		NodeName       string                     `json:"nodeName"`
		Containers     []demandContainer          `json:"containers"`
		InitContainers []demandContainer          `json:"initContainers"`
		Resources      *core.ResourceRequirements `json:"resources"`
		Overhead       core.ResourceList          `json:"overhead"`
		Volumes        []core.Volume              `json:"volumes"`
	} `json:"spec"`
	Status struct {
		Phase core.PodPhase `json:"phase"`
	} `json:"status"`
}

func (p *scheduledPod) pod() core.Pod {
	containers := func(src []demandContainer) []core.Container {
		out := make([]core.Container, len(src))
		for i, c := range src {
			out[i].Resources = c.Resources
			out[i].RestartPolicy = c.RestartPolicy
		}
		return out
	}
	return core.Pod{
		ObjectMeta: meta.ObjectMeta{Namespace: p.Metadata.Namespace},
		Spec: core.PodSpec{NodeName: p.Spec.NodeName, Containers: containers(p.Spec.Containers),
			InitContainers: containers(p.Spec.InitContainers), Resources: p.Spec.Resources,
			Overhead: p.Spec.Overhead, Volumes: p.Spec.Volumes},
		Status: core.PodStatus{Phase: p.Status.Phase},
	}
}

// Hold compact projections until the page is validated. Expand each one
// only while accounting for its demand, never a whole page of core.Pod.
type placementPage struct {
	meta.TypeMeta
	meta.ListMeta
	Items []*scheduledPod
}

// Use the caller's bounded client-go transport. Decode one item at a time
// instead of buffering the whole response in both wire and typed form.
func placementPods(api typed.CoreV1Interface) func(context.Context, meta.ListOptions) (*placementPage, error) {
	return func(ctx context.Context, opts meta.ListOptions) (*placementPage, error) {
		client := api.RESTClient()
		if client == nil {
			return nil, errIncompleteEvidence
		}
		body, err := client.Get().Resource("pods").VersionedParams(&opts, scheme.ParameterCodec).Stream(ctx)
		if err != nil {
			return nil, err
		}
		defer body.Close()
		return decodePlacementPods(ctx, body)
	}
}

func decodePlacementPods(ctx context.Context, body io.Reader) (*placementPage, error) {
	d := json.NewDecoder(body)
	delim := func(want json.Delim) bool {
		t, err := d.Token()
		return err == nil && t == want
	}
	if !delim('{') {
		return nil, errIncompleteEvidence
	}
	var page placementPage
	var metadata, items bool
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, errIncompleteEvidence
		}
		switch key {
		case "metadata":
			var info *meta.ListMeta
			if metadata || d.Decode(&info) != nil || info == nil {
				return nil, errIncompleteEvidence
			}
			page.ListMeta = *info
			metadata = true
		case "items":
			if items || !delim('[') {
				return nil, errIncompleteEvidence
			}
			items = true
			for d.More() {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				var pod *scheduledPod
				if len(page.Items) >= evidencePageSize || d.Decode(&pod) != nil || pod == nil {
					return nil, errIncompleteEvidence
				}
				page.Items = append(page.Items, pod)
			}
			if !delim(']') {
				return nil, errIncompleteEvidence
			}
		case "kind":
			if d.Decode(&page.Kind) != nil || page.Kind != "PodList" {
				return nil, errIncompleteEvidence
			}
		default:
			var ignored json.RawMessage
			if d.Decode(&ignored) != nil {
				return nil, errIncompleteEvidence
			}
		}
	}
	if !items || !delim('}') {
		return nil, errIncompleteEvidence
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errIncompleteEvidence
	}
	return &page, nil
}
