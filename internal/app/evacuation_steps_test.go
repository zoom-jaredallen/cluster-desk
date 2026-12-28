package app

import (
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
)

func TestEvacuationBudget(t *testing.T) {
	t.Run("F14-B an in-flight move blocks the next eviction", func(t *testing.T) {
		rec := evacuationRecord{Moves: []evacuationMove{
			{Step: client.EvacuationStep{UID: "old", Status: "submitted"}},
			{Step: client.EvacuationStep{UID: "next", Status: "pending"}},
		}, Attempt: &evacuationAttempt{Index: 0, At: time.Now().Unix()}}
		if rec.nextPending() != -1 {
			t.Fatal("a second eviction can proceed while the first is unverified")
		}
		rec.Moves[0].Step.Status = "completed"
		rec.Attempt = nil
		if rec.nextPending() != 1 {
			t.Fatal("the next eviction did not become eligible")
		}
	})
}

func TestEvacuationRestart(t *testing.T) {
	t.Run("F14-C only the same node with the run's marker is eligible", func(t *testing.T) {
		node := evacuationTestNode("source", "arm64", "4")
		node.Spec.Unschedulable = true
		node.Annotations = map[string]string{evacuationCordonAnnotation: "this-run"}
		rec := evacuationRecord{Run: client.EvacuationRun{Id: "this-run", UID: string(node.UID), Node: node.Name}}
		if !rec.ownsCordon(&node) {
			t.Fatal("expected original reviewed cordon")
		}
		rec.Run.OriginallyCordoned = true
		if rec.ownsCordon(&node) {
			t.Fatal("adopted a previously cordoned node")
		}
		rec.Run.OriginallyCordoned = false
		node.UID = "other-uid"
		if rec.ownsCordon(&node) {
			t.Fatal("adopted a replacement node")
		}
	})
}
