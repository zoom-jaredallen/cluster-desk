package app

import (
	"fmt"
	"path/filepath"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

// Keep ten active operations while the amount of retained history grows.
func BenchmarkApplicationJournal(b *testing.B) {
	for _, count := range []int{10, 100, 1000, 2000, 10000, 16384, 16385, 100000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			desk, activity, err := OpenDesk(filepath.Join(b.TempDir(), "desk"), "", "")
			if err != nil {
				b.Fatal(err)
			}
			defer desk.Close()
			scope := applicationScope{"home", "lab", "uid", "actor", "managed"}
			rec := seedJournal(b, activity.db, scope, count)
			id := rec.Operation.Id
			if _, err := currentApplications(activity.db, scope, nil); err != nil {
				b.Fatal(err)
			}
			b.Run("byID", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					rows, err := readApplications(activity.db, scope, "", id)
					if err != nil || len(rows) != 1 {
						b.Fatal(err, len(rows))
					}
				}
			})
			b.Run("observationID", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					next := rec
					next.Progress.Since++
					if err := saveApplicationObservation(activity.db, rec, next); err != nil {
						b.Fatal(err)
					}
					rows, err := readApplications(activity.db, scope, "", id)
					if err != nil || len(rows) != 1 || rows[0].Progress != next.Progress {
						b.Fatal(err, len(rows))
					}
					rec = next
				}
			})
			b.Run("current", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					rows, err := currentApplications(activity.db, scope, nil)
					if err != nil || len(rows) != 10 {
						b.Fatal(err, len(rows))
					}
				}
			})
		})
	}
}

func seedJournal(t testing.TB, db state.Store, scope applicationScope, count int) applicationRecord {
	t.Helper()
	var first applicationRecord
	for start := 0; start < count; start += 512 {
		err := db.Update(func(tx state.Tx) error {
			for i := start; i < min(start+512, count); i++ {
				rec := newApplicationRecord(scope, client.ApplicationConfirmation{
					Intent:         client.ApplicationIntent{Name: fmt.Sprintf("app-%d", i)},
					IdempotencyKey: deskID(),
				})
				if i == 0 {
					first = rec
				}
				if i >= 10 {
					rec.Operation.State = "superseded"
				}
				if err := putRecord(tx, state.Meta, applicationPrefix+rec.Key, rec); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return first
}

// Include full validation and rebuilding after a possible older writer.
// Keep this separate from warm reads and incremental writes.
func BenchmarkApplicationJournalReopen(b *testing.B) {
	path := filepath.Join(b.TempDir(), "desk")
	desk, activity, err := OpenDesk(path, "", "")
	if err != nil {
		b.Fatal(err)
	}
	scope := applicationScope{"home", "lab", "uid", "actor", "managed"}
	rec := seedJournal(b, activity.db, scope, 16385)
	if err := desk.Close(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		desk, activity, err := OpenDesk(path, "", "")
		if err != nil {
			b.Fatal(err)
		}
		rows, err := readApplications(activity.db, scope, "", rec.Operation.Id)
		if err != nil || len(rows) != 1 {
			b.Fatal(err, len(rows))
		}
		if err := desk.Close(); err != nil {
			b.Fatal(err)
		}
	}
}
