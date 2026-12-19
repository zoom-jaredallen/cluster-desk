package app

import (
	"crypto/sha256"
	"sync"

	"clusterdesk.local/clusterdesk/internal/state"
)

// Remember only validated superseded records, never active rows or permissions.
// Check the exact key and bytes on every read. A restart or a full index only
// costs additional decoding. Historical reads always bypass the index.
type retiredApplications struct {
	mu      sync.RWMutex
	records map[string][sha256.Size]byte
}

func (r *retiredApplications) unchanged(key string, raw []byte) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	digest, ok := r.records[key]
	r.mu.RUnlock()
	return ok && sha256.Sum256(raw) == digest
}
func (r *retiredApplications) remember(key string, raw []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.records == nil {
		r.records = make(map[string][sha256.Size]byte)
	}
	if len(r.records) < 1024 {
		r.records[key] = sha256.Sum256(raw)
	}
}

func (r *retiredApplications) current(db state.Store, match func(applicationRecord) bool) ([]applicationRecord, error) {
	return matchingApplications(db, r, match)
}
