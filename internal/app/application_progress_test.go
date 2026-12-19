package app

import (
	"testing"
	"time"

	core "k8s.io/api/core/v1"
)

func TestApplicationBudgets(t *testing.T) {
	for _, n := range []int{-1, 1, 299, 3001, 99999} {
		if _, ok := helmBudget(n); ok {
			t.Fatal(n)
		}
	}
	for _, n := range []int{0, 300, 1200, 3000} {
		if _, ok := helmBudget(n); !ok {
			t.Fatal(n)
		}
	}
	current := time.Unix(30000, 0).UTC()
	rec := applicationRecord{}
	rec.Operation.State = "reconciling"
	rec.Operation.AcceptedAt = current.Format(time.RFC3339Nano)
	rec.updateProgress("image", current)
	rec.updateProgress("image", current.Add(21*time.Minute))
	if rec.Operation.State != "investigate" {
		t.Fatal("repeated reads reset stalled download")
	}
	rec.Operation.State = "reconciling"
	rec.updateProgress("storage", current.Add(22*time.Minute))
	if rec.Operation.State != "reconciling" {
		t.Fatal("real progress must allow a new stage")
	}
	rec.updateProgress("readiness", current.Add(53*time.Minute))
	if rec.Operation.State != "investigate" {
		t.Fatal("absolute deadline")
	}
}

func TestJellyfinPublicInfo(t *testing.T) {
	for _, bad := range []string{"Healthy", "{}", `{"ProductName":"other","Id":"abc","Version":"10.0"}`, `{"ProductName":"Jellyfin Server"}`} {
		if jellyfinReady([]byte(bad)) {
			t.Fatal("missing identity")
		}
	}
	if !jellyfinReady([]byte(`{"ProductName":"Jellyfin Server","Id":"abc","Version":"10.11.0","StartupWizardCompleted":false}`)) {
		t.Fatal("fresh server")
	}
}

func TestApplicationPodStages(t *testing.T) {
	p := &core.Pod{}
	expect := func(stage string) {
		t.Helper()
		if got := podStage(p); got != stage {
			t.Fatalf("expected %s got %s", stage, got)
		}
	}
	expect("readiness")
	p.Status.Conditions = []core.PodCondition{{Type: core.PodScheduled, Status: core.ConditionFalse}}
	expect("storage")
	p.Status.Conditions[0].Type = core.PodInitialized
	expect("init")
	p.Status.InitContainerStatuses = []core.ContainerStatus{{State: core.ContainerState{Waiting: &core.ContainerStateWaiting{Reason: "ImagePullBackOff"}}}}
	expect("image")
	p.Status = core.PodStatus{Phase: core.PodRunning}
	expect("migration")
}
