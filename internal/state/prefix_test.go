package state

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestEachPrefix(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "prefix.db")} {
		db, e := Open(path)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		if err := db.Update(func(tx Tx) error {
			for _, k := range []string{"a", "a-", "a/1", "a/2", "a/3", "a0", "z"} {
				if err := tx.Put(Meta, k, []byte(k)); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		stop := errors.New("stop")
		var got []string
		err := db.View(func(tx Tx) error {
			return tx.EachPrefix(Meta, "a/", func(k string, v []byte) error {
				if k != string(v) {
					t.Fatal(k)
				}
				got = append(got, k)
				if len(got) == 2 {
					return stop
				}
				return nil
			})
		})
		if !errors.Is(err, stop) || strings.Join(got, ",") != "a/1,a/2" {
			t.Fatal(got, err)
		}
	}
}
