package app

import (
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

func TestRetiredIndexChecksSource(t *testing.T) {
	desk, activity, err := OpenDesk("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	db := activity.db
	rec := newApplicationRecord(applicationScope{"home", "lab", "uid", "actor", "managed"}, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: "app"}, IdempotencyKey: deskID()})
	rec.Operation.State = "superseded"
	key := applicationPrefix + rec.Key
	save := func() {
		t.Helper()
		if err := db.Update(func(tx state.Tx) error { return putRecord(tx, state.Meta, key, rec) }); err != nil {
			t.Fatal(err)
		}
	}
	save()

	check := func(count int) {
		t.Helper()
		rows, err := currentApplications(db, rec.Scope, nil)
		if err != nil || len(rows) != count {
			t.Fatalf("got %d, want %d, err %v", len(rows), count, err)
		}
	}
	check(0)
	check(0)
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
	if _, err := currentApplications(db, rec.Scope, nil); err == nil {
		t.Fatal("corruption hidden")
	}
}

func TestApplicationLookupRejectsInvalidIdentity(t *testing.T) {
	scope := applicationScope{"home", "lab", "uid", "actor", "managed"}
	for _, kind := range []string{"namespace", "empty ID", "duplicate ID", "duplicate release", "wrong key"} {
		t.Run(kind, func(t *testing.T) {
			desk, activity, err := OpenDesk(t.TempDir()+"/desk", "", "")
			if err != nil {
				t.Fatal(err)
			}
			defer desk.Close()
			db := activity.db
			makeRec := func(name string) applicationRecord {
				return newApplicationRecord(scope, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: name}, IdempotencyKey: deskID()})
			}
			one := makeRec("app")
			if _, won, err := acceptApplication(db, one); err != nil || !won {
				t.Fatal(err)
			}
			if rows, err := readApplications(db, scope, "", one.Operation.Id); err != nil || len(rows) != 1 {
				t.Fatal(err)
			}
			two := makeRec("other")
			key := two.Key
			switch kind {
			case "namespace":
				two.Operation.Namespace = "private"
			case "empty ID":
				two.Operation.Id = ""
			case "duplicate ID":
				two.Operation.Id = one.Operation.Id
			case "duplicate release":
				two.Operation.Name = one.Operation.Name
			case "wrong key":
				two.Key = one.Key
			}
			if err := db.Update(func(tx state.Tx) error { return putRecord(tx, state.Meta, applicationPrefix+key, two) }); err != nil {
				t.Fatal(err)
			}
			if kind == "duplicate release" {
				calls := 0
				rows, err := currentApplications(db, scope, func(rec applicationRecord) bool {
					calls++
					return true
				})
				if err != nil || len(rows) != 2 || calls != 2 {
					t.Fatalf("conflict hidden from launcher: %d rows, %d calls, %v", len(rows), calls, err)
				}
				if _, err := readApplications(db, scope, "app", ""); err == nil {
					t.Fatal("ambiguous named release")
				}
			}
			if err := db.View(func(tx state.Tx) error {
				return validateScannedApplications(tx, []applicationRecord{one}, false)
			}); err == nil {
				t.Fatal("scan fallback missed invalid identity")
			}
			if rows, err := readApplications(db, scope, "", ""); err == nil || len(rows) > 0 {
				t.Fatalf("invalid identity accepted: %d rows, %v", len(rows), err)
			}
		})
	}
}

func TestApplicationLookupRecoveryAndReopen(t *testing.T) {
	path := t.TempDir() + "/desk"
	scope := applicationScope{"home", "lab", "uid", "actor", "managed"}
	input := client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: "app"}, IdempotencyKey: deskID()}
	first := newApplicationRecord(scope, input)
	// Write through the original unindexed store, then upgrade and recover.
	legacy, err := state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, won, err := acceptApplication(legacy, first); err != nil || !won {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	desk, activity, err := OpenDesk(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	db := activity.db
	check := func(scope applicationScope, name, id, want string) {
		t.Helper()
		rows, err := readApplications(db, scope, name, id)
		if err != nil || want == "" && len(rows) != 0 || want != "" && (len(rows) != 1 || rows[0].Operation.Id != want) {
			t.Fatalf("got %d rows for %q/%q, want %q, err %v", len(rows), name, id, want, err)
		}
	}
	check(scope, "app", "", first.Operation.Id)
	recovery := input
	recovery.IdempotencyKey = deskID()
	recovery.RecoverOperation = first.Operation.Id
	next := newApplicationRecord(scope, recovery)
	if _, won, err := acceptApplication(db, next); err != nil || !won {
		t.Fatal(err)
	}
	check(scope, "app", "", next.Operation.Id)
	check(scope, "", first.Operation.Id, first.Operation.Id)
	replaced := scope
	replaced.NamespaceUID = "new"
	check(replaced, "", first.Operation.Id, "")
	check(replaced, "app", "", "")
	if err := desk.Close(); err != nil {
		t.Fatal(err)
	}

	// A downgraded writer can still read the original idempotency key.
	db, err = state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, won, err := acceptApplication(db, newApplicationRecord(scope, input))
	if err != nil || won || got.Operation.Id != first.Operation.Id || got.Operation.State != "superseded" {
		t.Fatal("historical replay lost", err)
	}
	if err := db.Update(func(tx state.Tx) error { return tx.Delete(state.Meta, applicationPrefix+next.Key) }); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	desk, activity, err = OpenDesk(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	db = activity.db
	check(scope, "app", "", "")
	check(scope, "", next.Operation.Id, "")
	check(scope, "", first.Operation.Id, first.Operation.Id)
}

// The old in-memory index fell back to two complete journal scans at 16,385.
// Check allocations instead of wall time so this also runs on slow builders.
func TestApplicationHistoryBoundedAfterObservation(t *testing.T) {
	desk, activity, err := OpenDesk(t.TempDir()+"/desk", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	scope := applicationScope{"home", "lab", "uid", "actor", "managed"}
	rec := seedJournal(t, activity.db, scope, 16385)
	allocs := testing.AllocsPerRun(2, func() {
		next := rec
		next.Progress.Since++
		if err := saveApplicationObservation(activity.db, rec, next); err != nil {
			t.Fatal(err)
		}
		rows, err := readApplications(activity.db, scope, "", rec.Operation.Id)
		if err != nil || len(rows) != 1 || rows[0].Progress != next.Progress {
			t.Fatal("observation missing", err)
		}
		rec = next
	})
	if allocs > 5000 {
		t.Fatalf("observation and ID read allocated %.0f objects", allocs)
	}
}

func TestApplicationIndexConcurrentRewrite(t *testing.T) {
	desk, activity, err := OpenDesk(t.TempDir()+"/desk", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	db := activity.db
	scope := applicationScope{"home", "lab", "uid", "actor", "managed"}
	first := newApplicationRecord(scope, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: "before"}, IdempotencyKey: deskID()})
	second := first
	second.Operation.Name = "after"
	second.Operation.Id = deskID()
	key := applicationPrefix + first.Key
	save := func(rec applicationRecord) {
		t.Helper()
		if err := db.Update(func(tx state.Tx) error { return putRecord(tx, state.Meta, key, rec) }); err != nil {
			t.Fatal(err)
		}
	}
	save(first)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 50 {
				rows, err := readApplications(db, scope, "", "")
				if err != nil || len(rows) != 1 || (rows[0].Operation != first.Operation && rows[0].Operation != second.Operation) {
					t.Errorf("inconsistent release snapshot: %d rows, %v", len(rows), err)
					return
				}
			}
		})
	}
	for range 10 {
		save(second)
		save(first)
	}
	wg.Wait()
	for _, query := range []struct {
		name, id string
		want     int
	}{
		{"", first.Operation.Id, 1}, {"", second.Operation.Id, 0},
		{"before", "", 1}, {"after", "", 0},
	} {
		if rows, err := readApplications(db, scope, query.name, query.id); err != nil || len(rows) != query.want {
			t.Fatal("stale memberships", query, len(rows), err)
		}
	}
	other := newApplicationRecord(scope, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: "other"}, IdempotencyKey: deskID()})
	other.Operation.Id = first.Operation.Id
	other.Scope.Actor = "other"
	other.Operation.State = "superseded"
	if err := db.Update(func(tx state.Tx) error { return putRecord(tx, state.Meta, applicationPrefix+other.Key, other) }); err != nil {
		t.Fatal(err)
	}
	if _, err := readApplications(db, scope, "", first.Operation.Id); err == nil {
		t.Fatal("duplicate ID hidden by actor or supersession")
	}
	if err := db.Update(func(tx state.Tx) error { return tx.Delete(state.Meta, applicationPrefix+other.Key) }); err != nil {
		t.Fatal(err)
	}
	if _, err := readApplications(db, scope, "", first.Operation.Id); err != nil {
		t.Fatal("duplicate not cleared", err)
	}
	if err := db.Update(func(tx state.Tx) error { return tx.Put(state.Meta, key, nil) }); err != nil {
		t.Fatal(err)
	}
	if _, err := currentApplications(db, scope, nil); err == nil {
		t.Fatal("empty primary record hidden")
	}
	save(first)
	if rows, err := currentApplications(db, scope, nil); err != nil || len(rows) != 1 {
		t.Fatal("repair failed", err)
	}

	backupKey := make([]byte, 32)
	data, err := state.Seal(db, backupKey, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	snap, err := state.Unseal(data, backupKey)
	if err != nil || snap.Rows[state.Meta] != nil || snap.Rows[applicationLookup] != nil {
		t.Fatal("journal or index included in backup", err)
	}
}

func TestApplicationIndexRewriteByOlderWriter(t *testing.T) {
	path := t.TempDir() + "/desk"
	desk, activity, err := OpenDesk(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	scope := applicationScope{"home", "lab", "uid", "actor", "managed"}
	rec := seedJournal(t, activity.db, scope, 1)
	if err := desk.Close(); err != nil {
		t.Fatal(err)
	}

	// A schema 2 writer changes membership without changing ID or row count.
	legacy, err := state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	rec.Operation.State = "superseded"
	if err := legacy.Update(func(tx state.Tx) error {
		return putRecord(tx, state.Meta, applicationPrefix+rec.Key, rec)
	}); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	desk, activity, err = OpenDesk(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	if err := activity.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(applicationLookup, "current/", func(string, []byte) error {
			t.Fatal("stale current membership after downgrade")
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := readApplications(activity.db, scope, "", rec.Operation.Id)
	if err != nil || len(rows) != 1 || rows[0].Operation.State != "superseded" {
		t.Fatal("lost historical ID", err)
	}
}
