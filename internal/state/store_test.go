package state

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStore(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "desk.db")} {
		s, e := Open(path)
		if e != nil {
			t.Fatal(e)
		}
		if path != "" {
			if db, e := Open(path); e == nil {
				db.Close()
				t.Fatal("second writer")
			}
		}
		if e = s.Update(func(tx Tx) error { return tx.Put(Profiles, "one", []byte(`{"name":"before"}`)) }); e != nil {
			t.Fatal(e)
		}
		if e = s.Update(func(tx Tx) error { tx.Put(Profiles, "one", []byte("changed")); return errors.New("rollback") }); e == nil {
			t.Fatal("missing rollback")
		}
		key := bytes.Repeat([]byte{3}, 32)
		data, e := Seal(s, key, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		if bytes.Contains(data, []byte("before")) {
			t.Fatal("plaintext")
		}
		snap, e := Unseal(data, key)
		if e != nil || string(snap.Rows[Profiles]["one"]) != `{"name":"before"}` {
			t.Fatalf("roundtrip %v", e)
		}
		data[len(data)-1] ^= 1
		if _, e = Unseal(data, key); e == nil {
			t.Fatal("tamper accepted")
		}
		if e = s.Check(); e != nil {
			t.Fatal(e)
		}
		s.Close()
		if path != "" {
			info, _ := os.Stat(path)
			if info.Mode().Perm() != 0600 {
				t.Fatal(info.Mode())
			}
			s, e = Open(path)
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			s.View(func(tx Tx) error {
				if tx.Get(Profiles, "one") == nil {
					t.Fatal("lost profile")
				}
				return nil
			})
		}
	}
}

func BenchmarkProfileCommit(b *testing.B) {
	db, e := Open(filepath.Join(b.TempDir(), "desk.db"))
	if e != nil {
		b.Fatal(e)
	}
	defer db.Close()
	data := []byte(`{"revision":"example","columns":["arch","node"],"favourites":[],"views":[]}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if e := db.Update(func(tx Tx) error { return tx.Put(Profiles, "user", data) }); e != nil {
			b.Fatal(e)
		}
	}
}

func TestRepeatedProfileCommits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desk.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for i := 0; i < 1000; i++ {
		name, value := fmt.Sprintf("user-%d", i%17), fmt.Sprintf("revision-%d", i)
		if err := db.Update(func(tx Tx) error {
			if string(tx.Get(Profiles, name)) != want[name] {
				return fmt.Errorf("unexpected previous revision for %s at commit %d", name, i)
			}
			return tx.Put(Profiles, name, []byte(value))
		}); err != nil {
			db.Close()
			t.Fatal(err)
		}
		want[name] = value
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Check(); err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(tx Tx) error {
		for name, value := range want {
			if string(tx.Get(Profiles, name)) != value {
				return fmt.Errorf("lost revision for %s", name)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRejectNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desk.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(tx Tx) error { return tx.Put(Meta, "schema", []byte("999")) }); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if db != nil {
		db.Close()
	}
	if !errors.Is(err, ErrSchema) {
		t.Fatalf("opening newer schema returned %v", err)
	}
}
