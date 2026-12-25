package state

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestNewestBefore(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "seek.db")} {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := db.Update(func(tx Tx) error {
			for _, key := range []string{"a-1", "a-2", "b", "d"} {
				if err := tx.Put(Activity, key, []byte(key)); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.View(func(tx Tx) error {
			for _, tc := range []struct{ before, want string }{
				{"", "d,b"}, {"z", "d,b"}, {"d", "b,a-2"}, {"c", "b,a-2"},
				{"a.", "a-2,a-1"}, {"a-2", "a-1"}, {"a-1", ""}, {"0", ""},
			} {
				var keys []string
				tx.NewestBefore(Activity, tc.before, func(key string, raw []byte) bool {
					if string(raw) != key {
						t.Fatal("value did not match key")
					}
					keys = append(keys, key)
					return len(keys) < 2
				})
				if got := strings.Join(keys, ","); got != tc.want {
					t.Fatalf("before %q got %q, want %q", tc.before, got, tc.want)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
