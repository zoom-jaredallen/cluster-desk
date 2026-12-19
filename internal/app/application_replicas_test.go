package app

import (
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"testing"
)

func TestApplicationReplicaPolicy(t *testing.T) {
	var p a.Profile
	p.Health.Workloads = []a.Workload{{Kind: "Deployment", Count: 1}}
	lo, hi := 1, 4
	p.Configuration.Inputs = []a.Input{{ID: "replicas", Type: "integer", ValuesPath: []string{"replicaCount"}, Minimum: &lo, Maximum: &hi, Required: true}}
	in := a.Intent{Answers: map[string]any{"replicas": int64(2)}}
	var pod core.Pod
	allow := func(n int) bool { return privateReplicaCount(p, in, "k3s", pod, n) }
	if !allow(2) || allow(1) || allow(0) || allow(3) || privateReplicaCount(p, in, "flux", pod, 2) {
		t.Fatal("render or controller mismatch")
	}
	in.Answers["replicas"] = int64(5)
	if allow(5) {
		t.Fatal("out of range")
	}
	in.Answers["replicas"] = int64(2)
	pod.Spec.Volumes = []core.Volume{{VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: "settings"}}}}
	if allow(2) {
		t.Fatal("shared PVC")
	}
	pod.Spec.Volumes = nil
	p.Health.Workloads[0].Kind = "StatefulSet"
	if allow(2) {
		t.Fatal("stateful scale")
	}
	p.Configuration.Inputs = nil
	if !allow(1) || allow(2) {
		t.Fatal("undeclared scale")
	}
}

func TestApprovedDeploymentProgress(t *testing.T) {
	var d apps.Deployment
	n := int32(2)
	d.Spec.Replicas = &n
	d.Status = apps.DeploymentStatus{Replicas: 2, UpdatedReplicas: 2, AvailableReplicas: 1}
	if deploymentConverged(&d) {
		t.Fatal("partial readiness")
	}
	d.Status.AvailableReplicas = 2
	if !deploymentConverged(&d) {
		t.Fatal("ready")
	}
	d.Generation++
	if deploymentConverged(&d) {
		t.Fatal("stale status")
	}
	d.Status.ObservedGeneration = d.Generation
	d.Status.UpdatedReplicas = 1
	if deploymentConverged(&d) {
		t.Fatal("partial rollout")
	}
}
