package app

import (
	"fmt"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
)

func TestStackLifecycleJournalCapacity(t *testing.T) {
	for _, test := range []struct {
		name  string
		count int
	}{
		{"new creates leave room for a lifecycle write", 448},
		{"a superseded receipt frees one slot at the hard limit", 512},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, err := state.Open("")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			now := time.Now().UTC()
			q := stackRequest{stackEngine: &stackEngine{db: db}, clusterKey: "fixture", prefix: stackJournal + "fixture/operator/"}
			old := stackRun{ID: "active", Phase: "pending", At: now, Draft: stackDraft{Name: "working"}}
			if err = db.Update(func(tx state.Tx) error {
				if err := putRecord(tx, state.Meta, q.prefix+old.ID, old); err != nil {
					return err
				}
				if err := tx.Put(state.Meta, q.head(old), []byte(q.prefix+old.ID)); err != nil {
					return err
				}
				for i := 1; i < test.count; i++ {
					row := stackRun{ID: fmt.Sprintf("historical-%d", i), Phase: "complete", At: now.Add(-time.Hour), Draft: old.Draft}
					if err := putRecord(tx, state.Meta, q.prefix+row.ID, row); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			q.run = stackRun{ID: "new", Phase: "pending", At: now, Draft: stackDraft{Name: "another"}}
			if err = q.reserve(); stackStatus(err) != 507 {
				t.Fatalf("new create used recovery space: %v", err)
			}
			q.before = old
			q.run = stackRun{ID: "resume", Phase: "pending", At: now, Draft: old.Draft}
			if err = q.reserve(); err != nil {
				t.Fatalf("active stack could not reserve recovery: %v", err)
			}
			if err = db.View(func(tx state.Tx) error {
				if string(tx.Get(state.Meta, q.head(old))) != q.prefix+q.run.ID || tx.Get(state.Meta, q.prefix+q.run.ID) == nil {
					t.Fatal("recovery lost the active head")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStackLifecycleJournalRetention(t *testing.T) {
	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	q := stackRequest{stackEngine: &stackEngine{db: db}, clusterKey: "fixture", prefix: stackJournal + "fixture/operator/"}
	rows := []stackRun{
		{ID: "old-retired", Phase: "retired", At: now.Add(-31 * 24 * time.Hour), Draft: stackDraft{Name: "old"}},
		{ID: "new-retired", Phase: "retired", At: now.Add(-29 * 24 * time.Hour), Draft: stackDraft{Name: "recent"}},
		{ID: "old-active", Phase: "failed", At: now.Add(-31 * 24 * time.Hour), Draft: stackDraft{Name: "keep"}},
	}
	if err = db.Update(func(tx state.Tx) error {
		for _, row := range rows {
			if err := putRecord(tx, state.Meta, q.prefix+row.ID, row); err != nil {
				return err
			}
			if err := tx.Put(state.Meta, q.head(row), []byte(q.prefix+row.ID)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	q.run = stackRun{ID: "new", Phase: "pending", At: now, Draft: stackDraft{Name: "unused"}}
	if err = q.reserve(); err != nil {
		t.Fatal(err)
	}
	if err = db.View(func(tx state.Tx) error {
		for i, row := range rows {
			want := i != 0
			receipt := tx.Get(state.Meta, q.prefix+row.ID) != nil
			head := tx.Get(state.Meta, q.head(row)) != nil
			if receipt != want || head != want {
				t.Fatalf("retention for %s: receipt=%v head=%v", row.ID, receipt, head)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
