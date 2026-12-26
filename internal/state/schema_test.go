package state

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

// A schema 1 database gains the account buckets without losing records.
func TestOpenMigratesSchemaOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desk.db")
	db, e := bolt.Open(path, 0600, nil)
	if e != nil {
		t.Fatal(e)
	}
	e = db.Update(func(t *bolt.Tx) error {
		for _, b := range []string{Meta, Profiles, Activity, Tasks, Settings} {
			if _, e := t.CreateBucket([]byte(b)); e != nil {
				return e
			}
		}
		t.Bucket([]byte(Profiles)).Put([]byte("one"), []byte(`{"name":"kept"}`))
		return t.Bucket([]byte(Meta)).Put([]byte("schema"), []byte("1"))
	})
	db.Close()
	if e != nil {
		t.Fatal(e)
	}
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	e = s.View(func(tx Tx) error {
		if string(tx.Get(Meta, "schema")) != Schema || string(tx.Get(Profiles, "one")) != `{"name":"kept"}` {
			t.Fatal("migration lost data or schema")
		}
		for _, b := range []string{Accounts, Usernames, Identities, Roles, Bindings, Sessions, Setup} {
			if tx.Each(b, func(string, []byte) error { return nil }) != nil {
				t.Fatal("missing bucket", b)
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}

// Sessions and setup tokens stay local. Older archives still restore.
func TestArchiveScopeAndLegacyVersion(t *testing.T) {
	s, _ := Open("")
	key := bytes.Repeat([]byte{7}, 32)
	s.Update(func(tx Tx) error {
		tx.Put(Accounts, "a", []byte(`{"passwordHash":"synthetic"}`))
		tx.Put(Bindings, "a", []byte(`[{"role":"viewer"}]`))
		tx.Put(Sessions, "secret-session", []byte(`{}`))
		return tx.Put(Setup, "token", []byte(`{}`))
	})
	data, e := Seal(s, key, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	snap, e := Unseal(data, key)
	if e != nil || string(snap.Rows[Accounts]["a"]) != `{"passwordHash":"synthetic"}` ||
		string(snap.Rows[Bindings]["a"]) != `[{"role":"viewer"}]` || snap.Rows[Sessions] != nil || snap.Rows[Setup] != nil {
		t.Fatalf("archive scope %v", e)
	}
	g, _ := aead(key)
	raw, _ := json.Marshal(map[string]any{"Version": "1", "Created": time.Now(), "Rows": map[string]any{Profiles: map[string]any{}, Activity: map[string]any{}, Tasks: map[string]any{}, Settings: map[string]any{}}})
	legacy, e := Unseal(g.Seal([]byte(header), nil, raw, []byte(header)), key)
	if e != nil || legacy.Rows[Accounts] == nil || len(legacy.Rows[Accounts]) != 0 {
		t.Fatalf("legacy archive %v", e)
	}
}
