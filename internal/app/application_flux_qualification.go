package app

import (
	"context"
	core "k8s.io/api/core/v1"
	"reflect"
	"slices"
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
		if err != nil || d.DeletionTimestamp != nil || d.UID == "" || d.Generation < 1 || d.Generation != d.Status.ObservedGeneration || d.Spec.Replicas == nil || *d.Spec.Replicas != 1 || d.Status.Replicas != 1 || d.Status.UpdatedReplicas != 1 || d.Status.AvailableReplicas != 1 || d.Status.ReadyReplicas != 1 || len(d.Spec.Template.Spec.Containers) != 1 {
			return "", "", unavailable
		}
		pods, err := core.Pods(ns).List(ctx, meta.ListOptions{LabelSelector: "app=" + name, Limit: 2})
		if err != nil || pods.Continue != "" || len(pods.Items) != 1 {
			return "", "", unavailable
		}
		p := pods.Items[0]
		owner := meta.GetControllerOf(&p)
		if owner == nil || owner.APIVersion != "apps/v1" || owner.Kind != "ReplicaSet" || owner.UID == "" || owner.Name == "" || p.UID == "" || p.DeletionTimestamp != nil || !controllerPodReady(p.Status) || !sameController(d.Spec.Template.Spec, p.Spec) || p.Status.ContainerStatuses[0].Name != p.Spec.Containers[0].Name {
			return "", "", unavailable
		}
		rs, err := api.ReplicaSets(ns).Get(ctx, owner.Name, meta.GetOptions{})
		if err != nil || rs.DeletionTimestamp != nil || rs.UID != owner.UID || rs.Name != owner.Name || !sameController(d.Spec.Template.Spec, rs.Spec.Template.Spec) {
			return "", "", unavailable
		}
		parent := meta.GetControllerOf(rs)
		if parent == nil || parent.APIVersion != "apps/v1" || parent.Kind != "Deployment" || parent.Name != d.Name || parent.UID != d.UID {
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

// Compare controller execution settings individually. Scheduling fields and
// projected volume mounts can legitimately differ after Pod admission.
func sameController(want, got core.PodSpec) bool {
	if len(want.Containers) != 1 || len(got.Containers) != 1 || len(got.InitContainers)+len(got.EphemeralContainers) != 0 || len(want.InitContainers) != 0 || want.ServiceAccountName == "" || want.ServiceAccountName == "default" || want.ServiceAccountName != got.ServiceAccountName {
		return false
	}
	a, b := want.Containers[0], got.Containers[0]
	return a.Name == b.Name && a.Image == b.Image && slices.Equal(a.Command, b.Command) && slices.Equal(a.Args, b.Args) && a.WorkingDir == b.WorkingDir && reflect.DeepEqual(a.Env, b.Env) && reflect.DeepEqual(a.EnvFrom, b.EnvFrom)
}

func controllerPodReady(s core.PodStatus) bool {
	if s.Phase != core.PodRunning || len(s.ContainerStatuses) != 1 || len(s.InitContainerStatuses)+len(s.EphemeralContainerStatuses) != 0 {
		return false
	}
	c := s.ContainerStatuses[0]
	return c.Ready && c.State.Running != nil && slices.ContainsFunc(s.Conditions, func(p core.PodCondition) bool { return p.Type == core.PodReady && p.Status == core.ConditionTrue })
}
