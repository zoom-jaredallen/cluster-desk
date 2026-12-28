package app

import (
	"encoding/hex"
	"encoding/json"
	"regexp"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	core "k8s.io/api/core/v1"
)

const evacuationRetention = 30 * 24 * time.Hour
const evacuationHistoryLimit = 128
const evacuationRequestLimit = 512

var evacuationRequestID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,80}$`)

type evacuationRecord struct {
	SourceRetired                bool
	Run                          client.EvacuationRun
	Scope                        string
	Version                      int
	Moves                        []evacuationMove
	Attempt                      *evacuationAttempt
	Requests                     map[string]string
	PendingCordon, PendingReturn bool
}

type evacuationAttempt struct {
	Index    int
	At       int64
	Before   []string
	Revision string
	Rejected bool
}

func (rec *evacuationRecord) nextPending() int {
	if rec.Attempt != nil {
		return -1
	}
	for i := range rec.Moves {
		if rec.Moves[i].Step.Status != "completed" {
			return i
		}
	}
	return -1
}

func (rec *evacuationRecord) ownsCordon(n *core.Node) bool {
	return !rec.Run.OriginallyCordoned && n.Name == rec.Run.Node && string(n.UID) == rec.Run.UID &&
		n.Spec.Unschedulable && n.Annotations[evacuationCordonAnnotation] == rec.Run.Id
}

func evacuationJournalMissing() error {
	return kube.E(404, "No evacuation run is available for this actor and cluster.")
}

func (s *Server) evacuationStore() state.Store {
	if s.Desk == nil || s.Desk.path == "" {
		return nil
	}
	return s.Desk.db
}

func (s *Server) evacuationPrefix() string { return "evacuation/" + setupDigest(s.Cluster.Base) + "/" }

func evacuationID(id string) bool {
	_, err := hex.DecodeString(id)
	return len(id) == 32 && err == nil
}

func (s *Server) evacuationLoad(id, actor string) (evacuationRecord, error) {
	var rec evacuationRecord
	db := s.evacuationStore()
	if db == nil || !evacuationID(id) {
		return rec, evacuationJournalMissing()
	}
	err := db.View(func(tx state.Tx) error {
		data := tx.Get(state.Meta, s.evacuationPrefix()+id)
		if len(data) == 0 {
			return evacuationJournalMissing()
		}
		if err := json.Unmarshal(data, &rec); err != nil {
			return err
		}
		if rec.Run.Owner != actor || rec.Run.Id != id || rec.Scope != s.evacuationPrefix() {
			return evacuationJournalMissing()
		}
		return nil
	})
	if err != nil {
		return evacuationRecord{}, storeError(err)
	}
	return rec, nil
}

func evacuationActive(rec evacuationRecord) bool {
	switch rec.Run.Status {
	case "returned":
		return false
	case "stopped", "ready-for-maintenance":
		return !rec.SourceRetired && (rec.Attempt != nil || rec.PendingCordon || rec.PendingReturn || rec.Run.CordonOwned)
	}
	return true
}

func (s *Server) evacuationActiveRun() (client.EvacuationRun, error) {
	var out client.EvacuationRun
	db := s.evacuationStore()
	if db == nil {
		return out, nil
	}
	err := db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, s.evacuationPrefix(), func(_ string, data []byte) error {
			var rec evacuationRecord
			if err := json.Unmarshal(data, &rec); err != nil {
				return err
			}
			if evacuationActive(rec) {
				if out.Id != "" {
					return kube.E(409, "Multiple operation records require inspection before maintenance can continue.")
				}
				out = rec.Run
			}
			return nil
		})
	})
	if err != nil {
		return out, storeError(err)
	}
	return out, nil
}

func (s *Server) evacuationReplay(actor, id, fingerprint string) (*evacuationRecord, error) {
	var found *evacuationRecord
	err := s.evacuationStore().View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, s.evacuationPrefix(), func(_ string, data []byte) error {
			var rec evacuationRecord
			if err := json.Unmarshal(data, &rec); err != nil {
				return err
			}
			if rec.Run.Owner != actor {
				return nil
			}
			if old, ok := rec.Requests[id]; ok {
				if old != fingerprint || found != nil {
					return kube.E(409, "This request ID already identifies a different review.")
				}
				found = &rec
			}
			return nil
		})
	})
	if err != nil {
		return nil, storeError(err)
	}
	return found, nil
}

func (s *Server) evacuationSave(rec *evacuationRecord, create bool) error {
	db := s.evacuationStore()
	if db == nil {
		return kube.E(503, "Evacuation requires durable application storage.")
	}
	prefix := s.evacuationPrefix()
	key := prefix + rec.Run.Id
	rec.Version++
	rec.Run.UpdatedAt = diagnosticStamp(time.Now())
	rec.Run.Steps = make([]client.EvacuationStep, len(rec.Moves))
	for i := range rec.Moves {
		rec.Run.Steps[i] = rec.Moves[i].Step
	}
	err := db.Update(func(tx state.Tx) error {
		if create {
			count := 0
			var expired []string
			err := tx.EachPrefix(state.Meta, prefix, func(k string, data []byte) error {
				var prior evacuationRecord
				if err := json.Unmarshal(data, &prior); err != nil {
					return err
				}
				if evacuationActive(prior) {
					return kube.E(409, "Another node maintenance run is active. Finish or recover it before starting another.")
				}
				at, err := time.Parse(time.RFC3339Nano, prior.Run.UpdatedAt)
				if err == nil && time.Since(at) > evacuationRetention && prior.Attempt == nil {
					expired = append(expired, k)
				} else {
					count++
				}
				return nil
			})
			if err != nil {
				return err
			}
			if count >= evacuationHistoryLimit {
				return kube.E(409, "Evacuation history is full. Wait until completed records reach the retention window.")
			}
			for _, old := range expired {
				if err := tx.Delete(state.Meta, old); err != nil {
					return err
				}
			}
		} else {
			var prior evacuationRecord
			if err := json.Unmarshal(tx.Get(state.Meta, key), &prior); err != nil {
				return err
			}
			if prior.Version != rec.Version-1 {
				return kube.E(409, "The run changed during review. Refresh its latest progress.")
			}
		}
		data, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		if len(data) > 512<<10 {
			return kube.E(409, "This run exceeds the permitted recovery record size.")
		}
		return tx.Put(state.Meta, key, data)
	})
	if err != nil {
		return storeError(err)
	}
	return nil
}

func evacuationActionRecord(rec *evacuationRecord, id, fingerprint string) error {
	if rec.Requests == nil {
		rec.Requests = map[string]string{}
	}
	if len(rec.Requests) >= evacuationRequestLimit {
		return kube.E(409, "The operation has reached the review history limit.")
	}
	rec.Requests[id] = fingerprint
	return nil
}
