package app

import (
	"context"
	"crypto/sha256"
	"net/http"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/internal/inventory"
	"clusterdesk.local/clusterdesk/internal/kube"
)

// Tables are local to one Server.Handler (one cluster and module set).
// A managed actor is distinct even when the upstream service account is shared.
type readScope struct {
	principal
	credential         [32]byte
	namespace, section string
	generation         uint64
}

type inventoryScopeKey struct{}

func (s *Server) readKey(r *http.Request, token, section string) readScope {
	return readScope{principal: s.principal(r), credential: sha256.Sum256([]byte(token)), namespace: r.URL.Query().Get("namespace"), section: section}
}

type inventoryReads = activeReads[inventory.Snapshot]

// One full snapshot starts up to six concurrent Kubernetes lists. Limit
// leaders, not the number of tabs sharing each authorized snapshot.
func newInventoryReads() *inventoryReads {
	return &inventoryReads{slots: make(chan struct{}, 4)}
}

type activeReads[T any] struct {
	slots chan struct{}
	sync.Mutex
	active map[readScope]*readCall[T]
}
type readCall[T any] struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	result  T
	err     error
}

// No completed snapshot is cached. The final departing reader cancels all
// outstanding Kubernetes calls; one slow tab cannot hold another tab open.
func (g *activeReads[T]) load(ctx context.Context, key readScope, read func(context.Context) (T, error)) (T, error) {
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, err
	}
	g.Lock()
	if g.active == nil {
		g.active = make(map[readScope]*readCall[T])
		// Zero-value groups serve module or namespace reads. Give each a
		// separate budget so a busy module cannot stall authorization checks.
		if g.slots == nil {
			g.slots = make(chan struct{}, 8)
		}
	}
	call := g.active[key]
	if call == nil {
		if len(g.active) >= 32 {
			g.Unlock()
			var zero T
			return zero, inventoryBusy()
		}
		work, cancel := context.WithCancel(context.WithoutCancel(ctx))
		call = &readCall[T]{done: make(chan struct{}), cancel: cancel}
		g.active[key] = call
		go func() {
			defer cancel()
			call.result, call.err = g.run(work, read)
			g.Lock()
			if g.active[key] == call {
				delete(g.active, key)
			}
			close(call.done)
			g.Unlock()
		}()
	}
	call.waiters++
	g.Unlock()
	select {
	case <-call.done:
		return call.result, call.err
	case <-ctx.Done():
		g.Lock()
		call.waiters--
		if call.waiters == 0 && g.active[key] == call {
			delete(g.active, key)
			call.cancel()
		}
		g.Unlock()
		var zero T
		return zero, ctx.Err()
	}
}

func inventoryBusy() error {
	return kube.E(http.StatusTooManyRequests, "Inventory is busy. Retry in a few seconds.")
}

func (g *activeReads[T]) run(ctx context.Context, read func(context.Context) (T, error)) (T, error) {
	var zero T
	select {
	case g.slots <- struct{}{}:
		defer func() { <-g.slots }()
	case <-ctx.Done():
		return zero, ctx.Err()
	case <-time.After(2 * time.Second):
		return zero, inventoryBusy()
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return read(ctx)
}
