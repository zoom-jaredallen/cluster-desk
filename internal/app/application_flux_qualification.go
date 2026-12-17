package app

import (
	"context"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const fluxQualificationFormat = "clusterdesk/flux-private-install-v1"

// The supported Flux distribution runs one ready replica of each upstream
// controller in flux-system. Bind running image IDs, not mutable image tags.
// Refuse mixed versions, stale replicas, sidecars and partial discovery.
func fluxControllers(ctx context.Context, k *kube.Clients) (string, string, error) {
	const ns = "flux-system"
	unavailable := kube.E(503, "Cannot verify the current Flux controller pair")
	api, err := k.AppsV1()
	if err != nil {
		return "", "", unavailable
	}
	core, err := k.CoreV1()
	if err != nil {
		return "", "", unavailable
	}
	var ids []string
	for _, name := range []string{"helm-controller", "source-controller"} {
		d, err := api.Deployments(ns).Get(ctx, name, meta.GetOptions{})
		if err != nil || d.DeletionTimestamp != nil || d.UID == "" || d.Generation < 1 || d.Generation != d.Status.ObservedGeneration || d.Status.Replicas != 1 || d.Status.UpdatedReplicas != 1 || d.Status.AvailableReplicas != 1 || d.Status.ReadyReplicas != 1 || len(d.Spec.Template.Spec.Containers) != 1 {
			return "", "", unavailable
		}
		pods, err := core.Pods(ns).List(ctx, meta.ListOptions{LabelSelector: "app=" + name, Limit: 2})
		if err != nil || pods.Continue != "" || len(pods.Items) != 1 {
			return "", "", unavailable
		}
		p := pods.Items[0]
		owner := meta.GetControllerOf(&p)
		if owner == nil || owner.Kind != "ReplicaSet" || p.DeletionTimestamp != nil || len(p.Spec.Containers) != 1 || p.Spec.Containers[0].Image != d.Spec.Template.Spec.Containers[0].Image || len(p.Status.ContainerStatuses) != 1 || !p.Status.ContainerStatuses[0].Ready || p.Status.ContainerStatuses[0].State.Running == nil {
			return "", "", unavailable
		}
		rs, err := api.ReplicaSets(ns).Get(ctx, owner.Name, meta.GetOptions{})
		if err != nil || rs.DeletionTimestamp != nil || rs.UID != owner.UID || !meta.IsControlledBy(rs, d) {
			return "", "", unavailable
		}
		id := p.Status.ContainerStatuses[0].ImageID
		prefix := "ghcr.io/fluxcd/" + name + "@"
		if !strings.HasPrefix(id, prefix) || !qualificationDigest.MatchString(strings.TrimPrefix(id, prefix)) {
			return "", "", unavailable
		}
		ids = append(ids, id, string(d.UID), a.Digest(d.Spec))
	}
	return ids[0], a.Digest(ids), nil
}

func (q installationQualification) validController() bool {
	g := q.Grant
	switch g.Reconciler {
	case "k3s":
		return q.Format == qualificationFormat && g.Flux == nil && g.InstallerRole == "cluster-admin" && q.Snapshot.FluxControllers == "" && pinnedInstaller.MatchString(q.Installer)
	case "flux":
		f := g.Flux
		const prefix = "ghcr.io/fluxcd/helm-controller@"
		return q.Format == fluxQualificationFormat && f != nil && !f.Git && g.InstallerRole == "" && f.Archive == q.Archive && qualificationDigest.MatchString(f.Manifest) && f.Account != "" && f.Account != "default" && f.AccountUID != "" && f.Source != "" && f.SourceUID != "" && strings.HasPrefix(f.URL, "oci://") && qualificationDigest.MatchString(q.Snapshot.FluxControllers) && strings.HasPrefix(q.Installer, prefix) && qualificationDigest.MatchString(strings.TrimPrefix(q.Installer, prefix))
	}
	return false
}
