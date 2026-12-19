package state

import (
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPrefixIndexSnapshot(t *testing.T) {
	for _, backend := range []string{"memory", "disk"} {
		t.Run(backend, func(t *testing.T) {
			path := ""
			if backend == "disk" {
				path = t.TempDir() + "/desk"
			}
			store, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			const key = "item/one"
			var builds atomic.Int64
			idx := PrefixIndex[string]{Bucket: Meta, Prefix: "item/", Build: func(tx Tx) (string, error) {
				builds.Add(1)
				return string(tx.Get(Meta, key)), nil
			}}
			db := idx.Wrap(store)
			read := func() {
				t.Helper()
				if err := idx.View(db, func(tx Tx, value string) error {
					if actual := string(tx.Get(Meta, key)); actual != value {
						t.Errorf("snapshot %q, index %q", actual, value)
					}
					return nil
				}); err != nil {
					t.Error(err)
				}
			}
			write := func(k, v string) {
				t.Helper()
				if err := db.Update(func(tx Tx) error { return tx.Put(Meta, k, []byte(v)) }); err != nil {
					t.Fatal(err)
				}
			}
			write(key, "before")
			read()
			write("unrelated", "next")
			abort := errors.New("rollback")
			if err := db.Update(func(tx Tx) error {
				if err := tx.Delete(Meta, key); err != nil {
					return err
				}
				return abort
			}); err != abort {
				t.Fatal(err)
			}
			read()
			if builds.Load() != 1 {
				t.Fatalf("unrelated write or rollback rebuilt index %d times", builds.Load())
			}
			write(key, "after")
			var group sync.WaitGroup
			for range 12 {
				group.Go(read)
			}
			group.Wait()
			if builds.Load() != 2 {
				t.Fatal("readers did not share the new generation", builds.Load())
			}
			for range 4 {
				group.Go(func() {
					for range 100 {
						read()
					}
				})
			}
			for i := range 20 {
				write(key, strconv.Itoa(i))
			}
			group.Wait()
			if err := db.Update(func(tx Tx) error { return tx.Delete(Meta, key) }); err != nil {
				t.Fatal(err)
			}
			read()
		})
	}
}
