package state

import (
	"strings"
	"sync"
	"sync/atomic"
)

// PrefixIndex derives an immutable value from one key range. Build must copy
// any retained data and limit the size of its result. Wrap the store before
// sharing it so that every writer passes through the invalidation hooks.
type PrefixIndex[T any] struct {
	Bucket, Prefix string
	Build          func(Tx) (T, error)
}

type indexedStore[T any] struct {
	Store
	index   *PrefixIndex[T]
	current atomic.Pointer[generation[T]]
}

type generation[T any] struct {
	writing bool
	once    sync.Once
	value   T
	err     error
}

func (p *PrefixIndex[T]) Wrap(db Store) Store {
	s := &indexedStore[T]{Store: db, index: p}
	s.current.Store(new(generation[T]))
	return s
}

// View pins the generation across opening the read transaction. If a relevant
// write overlapped that boundary, build privately from this reader's snapshot.
func (p *PrefixIndex[T]) View(db Store, read func(Tx, T) error) error {
	var g *generation[T]
	s, ok := db.(*indexedStore[T])
	if ok && s.index == p {
		g = s.current.Load()
	}
	return db.View(func(tx Tx) error {
		if g == nil || g.writing || g != s.current.Load() {
			g = new(generation[T])
		}
		g.once.Do(func() { g.value, g.err = p.Build(tx) })
		if g.err != nil {
			return g.err
		}
		return read(tx, g.value)
	})
}

type indexedWrite struct {
	Tx
	bucket, prefix string
	changed        bool
}

func (w *indexedWrite) Put(b, k string, v []byte) error {
	if w.bucket == b && strings.HasPrefix(k, w.prefix) {
		w.changed = true
	}
	return w.Tx.Put(b, k, v)
}
func (w *indexedWrite) Delete(b, k string) error {
	if w.bucket == b && strings.HasPrefix(k, w.prefix) {
		w.changed = true
	}
	return w.Tx.Delete(b, k)
}

func (s *indexedStore[T]) Update(write func(Tx) error) error {
	var marker *generation[T]
	err := s.Store.Update(func(tx Tx) error {
		w := &indexedWrite{Tx: tx, bucket: s.index.Bucket, prefix: s.index.Prefix}
		if err := write(w); err != nil {
			return err
		}
		if w.changed {
			// Writers are serialized inside Update. Mark before commit so a
			// reader cannot pair the new records with an old index.
			marker = &generation[T]{writing: true}
			s.current.Store(marker)
		}
		return nil
	})
	if marker != nil {
		// Another writer may have started while Update was returning.
		s.current.CompareAndSwap(marker, new(generation[T]))
	}
	return err
}
