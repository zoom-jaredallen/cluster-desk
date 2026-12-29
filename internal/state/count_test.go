package state

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestCountTransaction(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "state.db")} {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		check := func(tx Tx, want int) {
			if got := tx.Count(Activity); got != want || tx.Count(Profiles) != 0 {
				t.Fatalf("count = %d, want %d", got, want)
			}
		}
		if err := db.Update(func(tx Tx) error {
			check(tx, 0)
			for _, k := range []string{"one", "two", "one"} {
				if err := tx.Put(Activity, k, []byte("value")); err != nil {
					return err
				}
			}
			check(tx, 2)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		rollback := errors.New("rollback")
		if err := db.Update(func(tx Tx) error {
			if err := tx.Delete(Activity, "one"); err != nil {
				return err
			}
			check(tx, 1)
			return rollback
		}); !errors.Is(err, rollback) {
			t.Fatal(err)
		}
		if err := db.View(func(tx Tx) error { check(tx, 2); return nil }); err != nil {
			t.Fatal(err)
		}
	}
}
