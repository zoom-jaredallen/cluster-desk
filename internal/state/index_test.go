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
			idx := PrefixIndex{Bucket: Meta, Prefix: "item/", Derived: "index/test", Change: func(tx Tx, key string, before, after []byte) error {
				builds.Add(1)
				if after == nil {
					return tx.Delete("index/test", key)
				}
				return tx.Put("index/test", key, after)
			}}
			db, err := idx.Wrap(store)
			if err != nil {
				t.Fatal(err)
			}
			read := func() {
				t.Helper()
				if err := db.View(func(tx Tx) error {
					value := string(tx.Get("index/test", key))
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
			if builds.Load() != 2 {
				t.Fatalf("unexpected index updates including aborted write %d times", builds.Load())
			}
			write(key, "after")
			var group sync.WaitGroup
			for range 12 {
				group.Go(read)
			}
			group.Wait()
			if builds.Load() != 3 {
				t.Fatal("reader updated the index", builds.Load())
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

// A failed batch must never publish a partial index, even after a restart.
func TestPrefixIndexInterruptedRebuild(t *testing.T) {
	path := t.TempDir() + "/desk"
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(tx Tx) error {
		for i := range 1025 {
			if err := tx.Put(Meta, "one/"+strconv.Itoa(i), []byte("present")); err != nil {
				return err
			}
		}
		return tx.Put(Meta, "other", []byte("ignored"))
	}); err != nil {
		t.Fatal(err)
	}
	n := 0
	stop := errors.New("interrupted")
	idx := PrefixIndex{Bucket: Meta, Prefix: "one/", Derived: "index/test"}
	idx.Change = func(tx Tx, key string, before, after []byte) error {
		n++
		if n == 513 {
			return stop
		}
		return tx.Put(idx.Derived, key, after)
	}
	if wrapped, err := idx.Wrap(store); err != stop || wrapped != nil {
		t.Fatal("published incomplete index", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Update(func(tx Tx) error { return tx.Delete(Meta, "one/0") }); err != nil {
		t.Fatal(err)
	}
	db, err := idx.Wrap(store)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	if err := db.View(func(tx Tx) error {
		return tx.Each(idx.Derived, func(key string, value []byte) error {
			count++
			if string(tx.Get(Meta, key)) != "present" || string(value) != "present" {
				t.Fatal("stale membership", key)
			}
			return nil
		})
	}); err != nil || count != 1024 {
		t.Fatal(count, err)
	}
}
