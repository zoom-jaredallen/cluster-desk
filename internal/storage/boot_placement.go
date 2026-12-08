package storage

import (
	"cmp"
	"context"
	"net/http"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
)

type BootPlacement = client.BootPlacement
type BootHost = client.BootHost

func DiskPlacement(ctx context.Context, c *http.Client, base, ns, name string) (BootPlacement, error) {
	if !kube.Label(ns) || !kube.Name(name) {
		return BootPlacement{}, kube.E(400, "Invalid disk identity")
	}
	dv, err := get(ctx, c, base, ns, name)
	if err != nil {
		return BootPlacement{}, err
	}
	if dv.DeletionTimestamp != nil {
		return BootPlacement{}, kube.E(409, "Disk is being removed")
	}
	return topology(ctx, c, base, ns, cmp.Or(dv.Status.ClaimName, name), string(dv.UID)), nil
}

// Affinity is evidence about storage only. Never infer guest architecture or
// eligibility from the selected-node provisioning annotation. Discovery runs
// as the caller and may be unavailable to namespace-scoped operators.
func topology(ctx context.Context, c *http.Client, base, ns, claim, uid string) BootPlacement {
	result := BootPlacement{UID: uid, State: "unknown", Nodes: []BootHost{}}
	api, err := kube.NewClients(base, c).CoreV1()
	if err != nil {
		return result
	}
	pvc, err := api.PersistentVolumeClaims(ns).Get(ctx, claim, meta.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			result.State = "changed"
		}
		return result
	}
	if pvc.DeletionTimestamp != nil || pvc.Status.Phase == core.ClaimLost {
		result.State = "changed"
		return result
	}
	if pvc.Spec.VolumeName == "" || pvc.Status.Phase != core.ClaimBound {
		result.State = "pending"
		return result
	}
	pv, err := api.PersistentVolumes().Get(ctx, pvc.Spec.VolumeName, meta.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			result.State = "changed"
		}
		return result
	}
	ref := pv.Spec.ClaimRef
	if pv.DeletionTimestamp != nil || ref == nil || ref.Namespace != ns || ref.Name != claim || ref.UID == "" || ref.UID != pvc.UID {
		result.State = "changed"
		return result
	}
	affinity := pv.Spec.NodeAffinity
	if affinity == nil || affinity.Required == nil {
		result.State = "unrestricted"
		return result
	}
	selector := nodeaffinity.NewLazyErrorNodeSelector(affinity.Required)
	matches := []BootHost{}
	opts := meta.ListOptions{Limit: 250}
	for {
		page, err := api.Nodes().List(ctx, opts)
		if err != nil {
			return result
		}
		for i := range page.Items {
			n := &page.Items[i]
			ok, err := selector.Match(n)
			if err != nil {
				return result
			}
			if ok && n.DeletionTimestamp == nil {
				matches = append(matches, BootHost{Name: n.Name, Architecture: n.Labels[core.LabelArchStable]})
			}
		}
		if page.Continue == "" {
			break
		}
		opts.Continue = page.Continue
	}
	result.State = "restricted"
	result.Nodes = matches
	return result
}

// Both installer and writable target must be accessible from the same node.
func compatiblePlacement(arch, node string, volumes ...BootPlacement) bool {
	var candidates map[string]bool
	for _, p := range volumes {
		if p.State == "changed" {
			return false
		}
		if p.State != "restricted" {
			continue
		}
		next := map[string]bool{}
		for _, n := range p.Nodes {
			if (node == "" || node == n.Name) && (n.Architecture == "" || n.Architecture == arch) && (candidates == nil || candidates[n.Name]) {
				next[n.Name] = true
			}
		}
		candidates = next
	}
	return candidates == nil || len(candidates) > 0
}
