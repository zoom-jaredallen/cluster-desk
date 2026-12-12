package app

import (
	"context"
	"crypto/sha256"
	"net/http"
	"sync"

	"clusterdesk.local/clusterdesk/internal/inventory"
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

type inventoryReads struct {
	sync.Mutex
	active map[readScope]*inventoryCall
}
type inventoryCall struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	result  inventory.Snapshot
	err     error
}

// No completed snapshot is cached. The final departing reader cancels all
// outstanding Kubernetes calls; one slow tab cannot hold another tab open.
func (g *inventoryReads) load(ctx context.Context, key readScope, read func(context.Context) (inventory.Snapshot, error)) (inventory.Snapshot, error) {
	g.Lock()
	if g.active == nil {
		g.active = make(map[readScope]*inventoryCall)
	}
	call := g.active[key]
	if call == nil {
		if len(g.active) >= 32 {
			g.Unlock()
			return read(ctx)
		}
		work, cancel := context.WithCancel(context.WithoutCancel(ctx))
		call = &inventoryCall{done: make(chan struct{}), cancel: cancel}
		g.active[key] = call
		go func() {
			defer cancel()
			call.result, call.err = read(work)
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
		return inventory.Snapshot{}, ctx.Err()
	}
}
