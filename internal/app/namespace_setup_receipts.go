package app

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"maps"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

type namespaceSetups struct {
	server   *Server
	db       state.Store
	applying sync.Mutex
}

// This local journal contains policy values and identity fingerprints only.
// Never archive it or restore it onto another cluster. It is written before
// the first mutation so a dropped HTTP response can be resolved by readback.
type setupReceipt struct {
	Scope, Profile      string
	Intent              client.NamespaceSetupRequest
	Previous            map[string]string
	Before              map[string]setupSnapshot
	Target              map[string]string
	Verified            map[string]setupSnapshot
	Created             int64
	Complete, Restoring bool
}

type setupSnapshot struct {
	UID, Revision, Spec, Marker string
}

func setupDigest(v any) string {
	raw, _ := json.Marshal(v)
	return deskDigest(raw)
}

const setupPrefix = "namespace-setup/"

func (s *namespaceSetups) load(id, scope string) (setupReceipt, error) {
	var rec setupReceipt
	missing := kube.E(404, "No setup record is available for this account and cluster. Inspect the namespace and compare the profile again.")
	if len(id) != 32 {
		return rec, missing
	}
	if _, err := hex.DecodeString(id); err != nil {
		return rec, missing
	}
	err := s.db.View(func(tx state.Tx) error {
		if json.Unmarshal(tx.Get(state.Meta, setupPrefix+id), &rec) != nil || rec.Scope != scope || rec.Intent.RequestId != id {
			return missing
		}
		return nil
	})
	if err != nil {
		return setupReceipt{}, storeError(err)
	}
	return rec, nil
}

func (s *namespaceSetups) save(rec *setupReceipt) error {
	key := setupPrefix + rec.Intent.RequestId
	err := s.db.Update(func(tx state.Tx) error {
		if tx.Get(state.Meta, key) == nil {
			count, oldest, remove := 0, time.Now().Unix()+1, ""
			if err := tx.EachPrefix(state.Meta, setupPrefix, func(k string, b []byte) error {
				count++
				var item struct {
					Complete bool
					Created  int64
				}
				if json.Unmarshal(b, &item) == nil && item.Complete && item.Created < oldest {
					oldest, remove = item.Created, k
				}
				return nil
			}); err != nil {
				return err
			}
			if count >= 128 {
				if remove == "" {
					return kube.E(409, "The setup journal is full. Finish a pending setup before starting another.")
				}
				if err := tx.Delete(state.Meta, remove); err != nil {
					return err
				}
			}
		}
		return putRecord(tx, state.Meta, key, rec)
	})
	if err != nil {
		return storeError(err)
	}
	return nil
}

func (rec setupReceipt) matches(in client.NamespaceSetupRequest) bool {
	old := rec.Intent
	return in.Namespace == old.Namespace && in.ProfileId == old.ProfileId && in.Version == old.Version &&
		(old.UID == "" || old.UID == in.UID) && (in.Overrides == nil || maps.Equal(in.Overrides, old.Overrides))
}

func (rec setupReceipt) canRollback() bool {
	return rec.Complete && !rec.Restoring && len(rec.Previous) > 0
}

// Reconcile a committed final write whose response was lost. The live check
// has already verified the target, full spec, UID and setup annotation.
// An apply may have progressed during those reads. Only replace the exact
// journal entry originally read, never resurrect an evicted entry.
func (q *setupSession) finishReadback() error {
	if q.rec.Complete || q.rec.Before == nil || q.out.State != "verified" && q.out.State != "restored" {
		return nil
	}
	old, err := json.Marshal(q.rec)
	if err != nil {
		return err
	}
	for _, op := range q.ops {
		q.rec.Verified[op.kind] = op.before
	}
	q.rec.Complete = true
	key := setupPrefix + q.in.RequestId
	err = q.db.Update(func(tx state.Tx) error {
		if !bytes.Equal(tx.Get(state.Meta, key), old) {
			return storageStaleReview
		}
		return putRecord(tx, state.Meta, key, q.rec)
	})
	if err != nil {
		return storeError(err)
	}
	q.out.CanRollback = q.rec.canRollback()
	return nil
}
