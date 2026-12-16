package app

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

func TestApplicationJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desk.db")
	db, err := state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f := applicationFixture(t)
	scope := applicationScope{Cluster: "one", Namespace: "media", Actor: "local", Mode: "local", NamespaceUID: "ns"}
	input := client.ApplicationConfirmation{Intent: f.in, ConfirmationName: f.in.Name, PlanDigest: "digest", ReviewToken: deskID(), IdempotencyKey: deskID()}
	rec := newApplicationRecord(scope, input)
	var wg sync.WaitGroup
	var dispatches atomic.Int32
	for range 8 {
		wg.Go(func() {
			got, won, e := acceptApplication(db, rec)
			if e != nil || got.Operation.Id != rec.Operation.Id {
				t.Error(e)
			}
			if won {
				dispatches.Add(1)
			}
		})
	}
	wg.Wait()
	if dispatches.Load() != 1 {
		t.Fatal("duplicate dispatch")
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	replay := newApplicationRecord(scope, input)
	got, won, e := acceptApplication(db, replay)
	if e != nil || won || got.Operation.Id != rec.Operation.Id || got.Operation.State != "reserved" {
		t.Fatal("lost acceptance after restart", e)
	}
	input.Intent.Profile = "changed"
	if _, _, e = acceptApplication(db, newApplicationRecord(scope, input)); e == nil {
		t.Fatal("key reuse")
	}
	input.IdempotencyKey = deskID()
	if _, _, e = acceptApplication(db, newApplicationRecord(scope, input)); e == nil {
		t.Fatal("second approval of same release")
	}
	scope.Actor = "other"
	if rows, err := readApplications(db, scope, "", ""); err != nil || len(rows) != 0 {
		t.Fatal("leaked operation")
	}
	scope.Actor = "local"
	scope.NamespaceUID = "replaced"
	if rows, err := readApplications(db, scope, "", ""); err != nil || len(rows) != 0 {
		t.Fatal("replaced namespace")
	}
	if err = db.View(func(tx state.Tx) error {
		return tx.Each(state.Meta, func(_ string, b []byte) error {
			var obj any
			if json.Unmarshal(b, &obj) == nil && (bytes.Contains(b, []byte(input.ReviewToken)) || bytes.Contains(b, []byte("library"))) {
				t.Fatal("persisted token or answers")
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
}

func TestApplicationReviewExpiry(t *testing.T) {
	now := time.Now()
	var tickets applicationTickets
	token, err := tickets.issue("a", now)
	if err != nil || tickets.consume(token, "b", now) || !tickets.consume(token, "a", now.Add(time.Minute)) || tickets.consume(token, "a", now) {
		t.Fatal("one-use binding")
	}
	token, _ = tickets.issue("a", now)
	if tickets.consume(token, "a", now.Add(5*time.Minute)) {
		t.Fatal("expired")
	}
}
