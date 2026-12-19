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
	for _, count := range []int{10, 100, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			desk, activity, err := OpenDesk(filepath.Join(b.TempDir(), "desk"), "", "")
			if err != nil {
				b.Fatal(err)
			}
			defer desk.Close()
			err = activity.db.Update(func(tx state.Tx) error {
				for i := 0; i < count; i++ {
					scope := applicationScope{"home", "lab", "uid", "actor", "managed"}
					rec := newApplicationRecord(scope, client.ApplicationConfirmation{
						Intent:         client.ApplicationIntent{Name: fmt.Sprintf("app-%d", i)},
						IdempotencyKey: deskID(),
					})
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
			var index retiredApplications
			if _, err := index.current(activity.db, func(applicationRecord) bool { return true }); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				rows, e := index.current(activity.db, func(applicationRecord) bool { return true })
				if e != nil || len(rows) != 10 {
					b.Fatal(e, len(rows))
				}
			}
			b.StopTimer()
		})
	}
}
