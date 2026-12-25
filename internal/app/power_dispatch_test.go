package app

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
)

func TestPowerCapacityPreservesRetries(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	b := client.PowerBatch{Id: deskID(), Action: "start"}
	for i := range 50 {
		b.Targets = append(b.Targets, client.PowerTarget{Namespace: "lab", Name: fmt.Sprintf("guest-%d", i), UID: fmt.Sprintf("guest-%d", i)})
	}
	deskCall(t, h, "POST", "tasks", b, 202)
	deskCall(t, h, "POST", "tasks", b, 202)
	b.Id = deskID()
	b.Targets = []client.PowerTarget{{Namespace: "lab", Name: "next", UID: "next"}}
	deskCall(t, h, "POST", "tasks", b, 429)
}
func TestPowerDispatchBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var rows []powerRecord
		for i := range 50 {
			rows = append(rows, powerRecord{Task: client.PowerTask{State: "Queued", Namespace: "lab", Name: fmt.Sprint(i)}})
		}
		rows = append(rows, rows[0])
		var running, count atomic.Int32
		start := time.Now()
		dispatchPower(t.Context(), rows, func(ctx context.Context, p powerRecord) {
			if running.Add(1) > 5 {
				t.Error("excess concurrency")
			}
			defer running.Add(-1)
			count.Add(1)
			<-ctx.Done()
		})
		if count.Load() != 50 || time.Since(start) != 250*time.Second {
			t.Fatalf("attempts %d duration %v", count.Load(), time.Since(start))
		}
		ctx, cancel := context.WithCancel(t.Context())
		dispatchPower(ctx, rows, func(context.Context, powerRecord) { count.Add(1); cancel() })
		if count.Load() > 55 || count.Load() == 50 {
			t.Fatalf("cancellation %d", count.Load())
		}
	})
}

func TestPowerDispatchReusesFreeSlots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rows := make([]powerRecord, powerCapacity)
		for i := range rows {
			rows[i].Task = client.PowerTask{Namespace: "test", Name: fmt.Sprint(i), State: "Queued"}
			if i%5 == 0 {
				rows[i].Task.Namespace = "slow"
			}
		}
		start := time.Now()
		dispatchPower(t.Context(), rows, func(ctx context.Context, p powerRecord) {
			// One slow guest in every five should occupy just its own slot.
			if p.Task.Namespace == "slow" {
				<-ctx.Done()
			}
		})
		if elapsed := time.Since(start); elapsed != 2*powerStepTimeout {
			t.Fatalf("ten slow guests with five workers took %v", elapsed)
		}
	})
}
