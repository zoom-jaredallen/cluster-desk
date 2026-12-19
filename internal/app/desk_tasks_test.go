package app

import (
	"fmt"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

// Reject a full bucket walk even when filtering would give the same results.
type taskScanTx struct {
	state.Tx
	prefix string
}

func (tx taskScanTx) Each(bucket string, _ func(string, []byte) error) error {
	return fmt.Errorf("unexpected full scan of %s", bucket)
}

func (tx taskScanTx) EachPrefix(bucket, prefix string, visit func(string, []byte) error) error {
	if bucket != state.Meta || prefix != tx.prefix {
		return fmt.Errorf("unexpected scan of %s with prefix %q, want meta with %q", bucket, prefix, tx.prefix)
	}
	return tx.Tx.EachPrefix(bucket, prefix, visit)
}

func TestTaskScanPrefixes(t *testing.T) {
	db, err := state.Open(t.TempDir() + "/desk.db")
	deskOK(t, err)
	defer db.Close()
	deskOK(t, db.Update(func(tx state.Tx) error {
		deskOK(t, storeTask(tx, powerRecord{Task: client.PowerTask{Id: "one", State: "Queued"}}))
		for _, task := range []lhTask{
			{Scope: "lab", ID: "a", State: "Submitting", At: time.Unix(1, 0)},
			{Scope: "lab", ID: "b", State: "Observed", At: time.Unix(2, 0)},
			{Scope: "labs", ID: "c", State: "Pending", At: time.Unix(3, 0)},
		} {
			deskOK(t, putRecord(tx, state.Meta, task.key(), task))
		}
		power, err := pendingTasks(taskScanTx{tx, "pending/"})
		if err != nil || len(power) != 1 || power[0].Task.Id != "one" {
			t.Errorf("pending power tasks = %v, err = %v", power, err)
		}
		history, err := lhRows(taskScanTx{tx, lhPrefix + "lab/"}, "lab/")
		if err != nil || len(history) != 2 || history[0].ID != "b" || history[1].ID != "a" {
			t.Errorf("scoped history = %v, err = %v", history, err)
		}
		active, err := lhActiveRows(taskScanTx{tx, lhPrefix})
		if err != nil || len(active) != 2 || active[0].ID != "a" || active[1].ID != "c" {
			t.Errorf("worker tasks = %v, err = %v", active, err)
		}
		return nil
	}))
}

func TestTaskScanInvalidKeys(t *testing.T) {
	db, err := state.Open("")
	deskOK(t, err)
	defer db.Close()
	deskOK(t, db.Update(func(tx state.Tx) error {
		deskOK(t, tx.Put(state.Meta, "pending/", []byte("1")))
		if _, err := pendingTasks(tx); err == nil {
			t.Error("ignored empty pending task ID")
		}
		done := lhTask{Scope: "lab", ID: "done", State: "Observed"}
		deskOK(t, putRecord(tx, state.Meta, lhPrefix+"lab/wrong", done))
		if _, err := lhRows(tx, "lab/"); err == nil {
			t.Error("history ignored invalid completed task key")
		}
		if _, err := lhActiveRows(tx); err == nil {
			t.Error("worker ignored invalid completed task key")
		}
		return nil
	}))
}

func BenchmarkIdleTaskScans(b *testing.B) {
	db, err := state.Open(b.TempDir() + "/desk.db")
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	if err := db.Update(func(tx state.Tx) error {
		for i := range 2000 {
			if err := tx.Put(state.Meta, fmt.Sprintf("journal/%06d", i), []byte("1")); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := db.View(func(tx state.Tx) error {
			_, err := pendingTasks(tx)
			return err
		}); err != nil {
			b.Fatal(err)
		}
		if err := db.View(func(tx state.Tx) error {
			_, err := lhActiveRows(tx)
			return err
		}); err != nil {
			b.Fatal(err)
		}
	}
}
