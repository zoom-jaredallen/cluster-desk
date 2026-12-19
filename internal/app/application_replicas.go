package app

import (
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
)

// Scaling is opt-in for a signed, storage-free Deployment. Count in the
// workload inventory describes objects, not pods. Match the rendered
// replicas against the typed input in the independently approved intent.
func privateReplicaCount(p a.Profile, in a.Intent, reconciler string, pod core.Pod, count int) bool {
	for _, f := range p.Configuration.Inputs {
		if f.ID != "replicas" {
			continue
		}
		n, ok := in.Answers[f.ID].(int64)
		if !ok || n != int64(count) || f.Type != "integer" || !f.Required || f.When != nil || f.Minimum == nil || f.Maximum == nil || count < *f.Minimum || count > *f.Maximum || count < 1 || count > 8 {
			return false
		}
		if count == 1 {
			return true
		}
		if reconciler != "k3s" || len(p.Health.Workloads) != 1 || p.Health.Workloads[0].Kind != "Deployment" || len(p.Storage) != 0 {
			return false
		}
		for _, v := range pod.Spec.Volumes {
			if v.PersistentVolumeClaim != nil || v.Ephemeral != nil {
				return false
			}
		}
		return true
	}
	return count == 1
}

func desiredPrivateReplicas(d *apps.Deployment) int32 {
	if d.Spec.Replicas == nil {
		return 1
	}
	return *d.Spec.Replicas
}

func deploymentConverged(d *apps.Deployment) bool {
	n := desiredPrivateReplicas(d)
	return n >= 1 && n <= 8 && d.Status.ObservedGeneration >= d.Generation && d.Status.AvailableReplicas == n && d.Status.UpdatedReplicas == n && d.Status.Replicas == n
}
