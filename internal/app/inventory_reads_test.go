package app

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"clusterdesk.local/clusterdesk/internal/inventory"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

func TestSharedInventoryCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		group := newInventoryReads()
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

func TestInventoryBurst(t *testing.T) {
	testReadBurst(t, newInventoryReads, 4)
}

func TestModuleAndNamespaceBurst(t *testing.T) {
	t.Run("modules", func(t *testing.T) { testReadBurst[modules.Result](t, nil, 8) })
	t.Run("namespaces", func(t *testing.T) { testReadBurst[applicationScope](t, nil, 8) })
}

func testReadBurst[T any](t *testing.T, newGroup func() *activeReads[T], limit int32) {
	synctest.Test(t, func(t *testing.T) {
		g := new(activeReads[T])
		if newGroup != nil {
			g = newGroup()
		}
		var zero T
		var started, throttled atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		load := func(ctx context.Context) (T, error) {
			started.Add(1)
			<-ctx.Done()
			return zero, ctx.Err()
		}
		for i := range 40 {
			go func() {
				_, err := g.load(ctx, readScope{generation: uint64(i)}, load)
				if status, ok := err.(*kube.Error); ok && status.Code == 429 {
					throttled.Add(1)
				}
			}()
		}
		synctest.Wait()
		t.Logf("40 distinct scopes started %d reads", started.Load())
		if started.Load() != limit || throttled.Load() != 8 {
			t.Errorf("leaders %d throttled %d", started.Load(), throttled.Load())
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if throttled.Load() != 40-limit {
			t.Errorf("wait limit failed %d", throttled.Load())
		}
		cancel()
		synctest.Wait()
		if len(g.active) != 0 || started.Load() > limit {
			t.Fatal("orphaned work")
		}
	})
}

func TestInventoryQueueJoinsAndDrains(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newInventoryReads()
		release := make(chan struct{})
		var calls atomic.Int32
		read := func(ctx context.Context) (inventory.Snapshot, error) {
			calls.Add(1)
			<-release
			return inventory.Snapshot{}, nil
		}
		for i := range 4 {
			go g.load(t.Context(), readScope{generation: uint64(i)}, read)
		}
		synctest.Wait()
		queued, cancel := context.WithCancel(t.Context())
		go g.load(queued, readScope{generation: 4}, read)
		for range 2 {
			go g.load(t.Context(), readScope{generation: 5}, read)
		}
		synctest.Wait()
		cancel()
		synctest.Wait()
		if len(g.active) != 5 || calls.Load() != 4 {
			t.Fatal("cancelled work remained queued or extra work started")
		}
		close(release)
		synctest.Wait()
		if len(g.active) != 0 || calls.Load() != 5 {
			t.Fatalf("wanted exactly one queued read, got %d total", calls.Load())
		}
	})
}
