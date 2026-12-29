// Package state owns application records. Cluster resources remain in Kubernetes.
package state

import (
	"bytes"
	"errors"
	bolt "go.etcd.io/bbolt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	Schema   = "2"
	Meta     = "meta"
	Profiles = "profiles"
	Activity = "activity"
	Tasks    = "tasks"
	Settings = "settings"
	// Schema 2 adds built-in accounts. Sessions and setup tokens never leave
	// the local database.
	Accounts   = "accounts"
	Usernames  = "usernames"
	Identities = "identities"
	Roles      = "roles"
	Bindings   = "bindings"
	Sessions   = "sessions"
	Setup      = "setup"
)

var buckets = []string{Meta, Profiles, Activity, Tasks, Settings, Accounts, Usernames, Identities, Roles, Bindings, Sessions, Setup}

// archived lists the buckets carried by backups. legacy is the schema 1 set.
var archived = []string{Profiles, Activity, Tasks, Settings, Accounts, Usernames, Identities, Roles, Bindings}
var legacy = archived[:4]
var ErrSchema = errors.New("unsupported or incomplete Cluster Desk database schema")

// Values belong to the transaction. Copy them before retaining them.
type Tx interface {
	// Count observes the current transaction without copying keys or values.
	Count(bucket string) int
	Get(bucket, key string) []byte
	Each(bucket string, visit func(string, []byte) error) error
	EachPrefix(bucket, prefix string, visit func(string, []byte) error) error
	Newest(bucket string, visit func(string, []byte) bool)
	// NewestBefore visits keys in descending order, strictly below before.
	// An empty bound starts at the newest key.
	NewestBefore(bucket, before string, visit func(string, []byte) bool)
	Put(bucket, key string, value []byte) error
	Delete(bucket, key string) error
}
type Store interface {
	View(func(Tx) error) error
	Update(func(Tx) error) error
	Check() error
	Close() error
}
type disk struct{ db *bolt.DB }
type transaction struct{ tx *bolt.Tx }

func (t transaction) b(b string) *bolt.Bucket         { return t.tx.Bucket([]byte(b)) }
func (t transaction) Get(b, k string) []byte          { return t.b(b).Get([]byte(k)) }
func (t transaction) Put(b, k string, v []byte) error { return t.b(b).Put([]byte(k), v) }
func (t transaction) Delete(b, k string) error        { return t.b(b).Delete([]byte(k)) }
func (t transaction) Count(b string) int {
	cursor := t.b(b).Cursor()
	n := 0
	for k, _ := cursor.First(); k != nil; k, _ = cursor.Next() {
		n++
	}
	return n
}
func (t transaction) Each(b string, f func(string, []byte) error) error {
	return t.b(b).ForEach(func(k, v []byte) error { return f(string(k), v) })
}
func (t transaction) EachPrefix(b, prefix string, visit func(string, []byte) error) error {
	c := t.b(b).Cursor()
	p := []byte(prefix)
	for k, v := c.Seek(p); k != nil && bytes.HasPrefix(k, p); k, v = c.Next() {
		if err := visit(string(k), v); err != nil {
			return err
		}
	}
	return nil
}

func (t transaction) Newest(b string, visit func(string, []byte) bool) {
	t.NewestBefore(b, "", visit)
}

func (t transaction) NewestBefore(b, before string, visit func(string, []byte) bool) {
	c := t.b(b).Cursor()
	var k, v []byte
	if before != "" {
		k, _ = c.Seek([]byte(before))
	}
	if k == nil {
		k, v = c.Last()
	} else {
		k, v = c.Prev()
	}
	for ; k != nil; k, v = c.Prev() {
		if !visit(string(k), v) {
			return
		}
	}
}
func (t ramTx) Newest(b string, visit func(string, []byte) bool) {
	t.NewestBefore(b, "", visit)
}

func (t ramTx) NewestBefore(b, before string, visit func(string, []byte) bool) {
	var keys []string
	for k := range t.data[b] {
		if before == "" || k < before {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range slices.Backward(keys) {
		if !visit(k, t.Get(b, k)) {
			return
		}
	}
}
func (d disk) View(f func(Tx) error) error {
	return d.db.View(func(t *bolt.Tx) error { return f(transaction{t}) })
}
func (d disk) Update(f func(Tx) error) error {
	return d.db.Update(func(t *bolt.Tx) error { return f(transaction{t}) })
}
func (d disk) Close() error { return d.db.Close() }
func (d disk) Check() error {
	// Keep the freelist stable while bbolt checks page ownership.
	return d.db.Update(func(t *bolt.Tx) error {
		var err error
		for e := range t.Check() {
			if err == nil {
				err = e
			}
		}
		return err
	})
}

func Open(path string) (Store, error) {
	if path == "" {
		m := &memory{data: records{}}
		for _, b := range buckets {
			m.data[b] = map[string][]byte{}
		}
		m.data[Meta]["schema"] = []byte(Schema)
		return m, nil
	}
	if f, e := os.Lstat(path); e == nil {
		if !f.Mode().IsRegular() || f.Mode().Perm()&0007 != 0 {
			return nil, errors.New("database must be a private regular file")
		}
		// Kubelet can reapply group permissions when mounting an fsGroup volume.
		if f.Mode().Perm()&0070 != 0 {
			if e = os.Chmod(path, 0600); e != nil {
				return nil, e
			}
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	db, e := bolt.Open(path, 0600, &bolt.Options{Timeout: time.Second})
	if e != nil {
		return nil, e
	}
	e = db.Update(func(t *bolt.Tx) error {
		if k, _ := t.Cursor().First(); k == nil {
			for _, b := range buckets {
				if _, e := t.CreateBucket([]byte(b)); e != nil {
					return e
				}
			}
			return transaction{t}.Put(Meta, "schema", []byte(Schema))
		}
		for _, b := range buckets[:5] {
			if t.Bucket([]byte(b)) == nil {
				return ErrSchema
			}
		}
		switch string((transaction{t}).Get(Meta, "schema")) {
		case Schema:
		case "1":
			// Forward only. Older binaries refuse a schema 2 file.
			for _, b := range buckets[5:] {
				if _, e := t.CreateBucketIfNotExists([]byte(b)); e != nil {
					return e
				}
			}
			return transaction{t}.Put(Meta, "schema", []byte(Schema))
		default:
			return ErrSchema
		}
		for _, b := range buckets {
			if t.Bucket([]byte(b)) == nil {
				return ErrSchema
			}
		}
		return nil
	})
	if e != nil {
		db.Close()
		return nil, e
	}
	return disk{db}, nil
}

type records map[string]map[string][]byte
type memory struct {
	mu   sync.RWMutex
	data records
}
type ramTx struct {
	data  records
	write bool
}

func (t ramTx) Get(b, k string) []byte { return bytes.Clone(t.data[b][k]) }
func (t ramTx) Count(b string) int     { return len(t.data[b]) }
func (t ramTx) Each(b string, f func(string, []byte) error) error {
	return t.EachPrefix(b, "", f)
}
func (t ramTx) EachPrefix(b, prefix string, f func(string, []byte) error) error {
	var keys []string
	for k := range t.data[b] {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		if e := f(k, t.Get(b, k)); e != nil {
			return e
		}
	}
	return nil
}
func (t ramTx) Put(b, k string, v []byte) error {
	if !t.write {
		return os.ErrPermission
	}
	t.data[b][k] = bytes.Clone(v)
	return nil
}
func (t ramTx) Delete(b, k string) error {
	if !t.write {
		return os.ErrPermission
	}
	delete(t.data[b], k)
	return nil
}
func (m *memory) View(f func(Tx) error) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return f(ramTx{m.data, false})
}
func (m *memory) Update(f func(Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := records{}
	for k, v := range m.data {
		next[k] = maps.Clone(v)
	}
	if err := f(ramTx{next, true}); err != nil {
		return err
	}
	m.data = next
	return nil
}
func (m *memory) Check() error { return nil }
func (m *memory) Close() error { return nil }
