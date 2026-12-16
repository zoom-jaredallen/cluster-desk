package app

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
)

type applicationScope struct{ Cluster, Namespace, NamespaceUID, Actor, Mode string }
type applicationRecord struct {
	Scope                    applicationScope
	Operation                client.ApplicationOperation
	Key, Request, SpecDigest string
	Objects                  []string
}

const applicationPrefix = "installation/"

func newApplicationRecord(scope applicationScope, in client.ApplicationConfirmation) applicationRecord {
	return applicationRecord{Scope: scope, Key: a.Digest([]any{scope, in.IdempotencyKey}), Request: a.Digest(in),
		Operation: client.ApplicationOperation{Id: deskID(), Name: in.Intent.Name, Namespace: scope.Namespace, Package: in.Intent.Package, Profile: in.Intent.Profile, PlanDigest: in.PlanDigest, AcceptedAt: time.Now().UTC().Format(time.RFC3339Nano), State: "unknown", NextCheck: "Verify the controller object and operation marker before retrying."}}
}

// Keep dispatch fences in local database metadata. They outlive Activity
// pruning and cannot be installed by importing another desk's backup.
func applicationRetry(tx state.Tx, rec applicationRecord) (applicationRecord, bool, error) {
	var prior applicationRecord
	raw := tx.Get(state.Meta, applicationPrefix+rec.Key)
	if raw == nil {
		return prior, false, nil
	}
	if json.Unmarshal(raw, &prior) != nil || prior.Scope != rec.Scope || prior.Request != rec.Request || prior.Key != rec.Key {
		return prior, false, kube.E(409, "Confirmation key already used")
	}
	return prior, true, nil
}

func acceptApplication(db state.Store, rec applicationRecord) (applicationRecord, bool, error) {
	won := false
	err := db.Update(func(tx state.Tx) error {
		prior, ok, err := applicationRetry(tx, rec)
		if err != nil {
			return err
		}
		if ok {
			rec = prior
			return nil
		}
		target := "installation-target/" + a.Digest([]any{rec.Scope.Cluster, rec.Scope.NamespaceUID, rec.Operation.Name})
		if tx.Get(state.Meta, target) != nil {
			return kube.E(409, "An installation already owns this name. Inspect its operation before retrying.")
		}
		if err := tx.Put(state.Meta, target, []byte(rec.Operation.Id)); err != nil {
			return err
		}
		if err := putRecord(tx, state.Meta, applicationPrefix+rec.Key, rec); err != nil {
			return err
		}
		e := ActivityEntry{Time: time.Now(), Actor: rec.Scope.Actor, Namespace: rec.Scope.Namespace, Resource: rec.Operation.Name, Action: "Application installation accepted", RequestID: rec.Operation.Id, Status: 202}
		won = true
		return putRecord(tx, state.Activity, activityKey(e, rec.Operation.Id), e)
	})
	return rec, won && err == nil, err
}

func readApplications(db state.Store, scope applicationScope, name, id string) ([]applicationRecord, error) {
	rows := []applicationRecord{}
	err := db.View(func(tx state.Tx) error {
		return tx.Each(state.Meta, func(k string, v []byte) error {
			if !strings.HasPrefix(k, applicationPrefix) {
				return nil
			}
			var rec applicationRecord
			if json.Unmarshal(v, &rec) != nil || applicationPrefix+rec.Key != k {
				return kube.E(503, "Installation records unavailable")
			}
			if rec.Scope == scope && (name == "" || name == rec.Operation.Name) && (id == "" || id == rec.Operation.Id) {
				rows = append(rows, rec)
			}
			return nil
		})
	})
	return rows, err
}

// A late or racing observation must never rebind the operation to a replacement.
func saveApplicationObservation(db state.Store, before, after applicationRecord) error {
	return db.Update(func(tx state.Tx) error {
		current, ok, err := applicationRetry(tx, before)
		if err != nil {
			return err
		}
		if !ok || current.Operation != before.Operation || current.Operation.UID != "" && after.Operation.UID != current.Operation.UID {
			return kube.E(409, "Installation changed. Refresh the operation.")
		}
		current.Operation = after.Operation
		return putRecord(tx, state.Meta, applicationPrefix+current.Key, current)
	})
}

const applicationLifetime = 5 * time.Minute

type applicationTicket struct {
	binding string
	until   time.Time
}
type applicationTickets struct {
	mu      sync.Mutex
	entries map[string]applicationTicket
}

func (t *applicationTickets) issue(binding string, now time.Time) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entries == nil {
		t.entries = map[string]applicationTicket{}
	}
	for k, v := range t.entries {
		if !now.Before(v.until) {
			delete(t.entries, k)
		}
	}
	if len(t.entries) >= 512 {
		return "", kube.E(429, "Too many open application reviews")
	}
	token := deskID() + deskID()
	t.entries[deskDigest([]byte(token))] = applicationTicket{binding, now.Add(applicationLifetime)}
	return token, nil
}
func (t *applicationTickets) consume(token, binding string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := deskDigest([]byte(token))
	v, ok := t.entries[key]
	if !ok || v.binding != binding || !now.Before(v.until) {
		return false
	}
	delete(t.entries, key)
	return true
}
