package app

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"clusterdesk.local/clusterdesk/internal/inventory"
)

func TestSharedInventoryCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var group inventoryReads
		var calls, exits atomic.Int32
		load := func(ctx context.Context) (inventory.Snapshot, error) {
			calls.Add(1)
			<-ctx.Done()
			exits.Add(1)
			return inventory.Snapshot{}, ctx.Err()
		}
		first, cancel := context.WithCancel(t.Context())
		others, stop := context.WithCancel(t.Context())
		go group.load(first, readScope{namespace: "lab"}, load)
		synctest.Wait()
		go group.load(others, readScope{namespace: "lab"}, load)
		go group.load(others, readScope{namespace: "other"}, load)
		go group.load(others, readScope{namespace: "lab", principal: principal{actor: "different"}}, load)
		synctest.Wait()
		cancel()
		synctest.Wait()
		if calls.Load() != 3 || exits.Load() != 0 {
			t.Fatal("incorrect sharing or premature cancellation")
		}
		stop()
		synctest.Wait()
		if exits.Load() != 3 || len(group.active) != 0 {
			t.Fatal("orphaned requests")
		}
	})
}
