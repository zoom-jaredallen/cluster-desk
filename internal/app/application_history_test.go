package app

import (
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

func TestRetiredIndexChecksSource(t *testing.T) {
	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rec := newApplicationRecord(applicationScope{Actor: "owner"}, client.ApplicationConfirmation{IdempotencyKey: deskID()})
	rec.Operation.State = "superseded"
	key := applicationPrefix + rec.Key
	save := func() {
		t.Helper()
		if err := db.Update(func(tx state.Tx) error { return putRecord(tx, state.Meta, key, rec) }); err != nil {
			t.Fatal(err)
		}
	}
	save()
	var index retiredApplications
	check := func(count int) {
		t.Helper()
		rows, err := index.current(db, func(applicationRecord) bool { return true })
		if err != nil || len(rows) != count {
			t.Fatalf("got %d, want %d, err %v", len(rows), count, err)
		}
	}
	check(0)
	check(0)
	if len(index.records) != 1 {
		t.Fatal("retired operation was not indexed")
	}
	rows, err := readApplications(db, rec.Scope, "", rec.Operation.Id)
	if err != nil || len(rows) != 1 {
		t.Fatal("lost access to historical operation", err)
	}
	rec.Operation.State = "reserved"
	save()
	check(1)
	if err := db.Update(func(tx state.Tx) error { return tx.Put(state.Meta, key, []byte("{")) }); err != nil {
		t.Fatal(err)
	}
	if _, err := index.current(db, func(applicationRecord) bool { return true }); err == nil {
		t.Fatal("corruption hidden")
	}
}
