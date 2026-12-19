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
	for _, count := range []int{10, 100, 1000, 2000, 10000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			desk, activity, err := OpenDesk(filepath.Join(b.TempDir(), "desk"), "", "")
			if err != nil {
				b.Fatal(err)
			}
			defer desk.Close()
			scope := applicationScope{"home", "lab", "uid", "actor", "managed"}
			var id string
			err = activity.db.Update(func(tx state.Tx) error {
				for i := 0; i < count; i++ {
					rec := newApplicationRecord(scope, client.ApplicationConfirmation{
						Intent:         client.ApplicationIntent{Name: fmt.Sprintf("app-%d", i)},
						IdempotencyKey: deskID(),
					})
					if i == 0 {
						id = rec.Operation.Id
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
				b.Fatal(err)
			}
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
