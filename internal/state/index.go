package state

import (
	"bytes"
	"errors"
	"strings"
)

// PrefixIndex maintains a disposable, local-only bucket. Change must only
// write to Derived. Missing source values are nil. The primary record and
// every derived key share a transaction, including rollback and snapshot reads.
type PrefixIndex struct {
	Bucket, Prefix, Derived string
	Change                  func(Tx, string, []byte, []byte) error
}

type indexedStore struct {
	Store
	index *PrefixIndex
}

// Wrap is called once on the exclusive store before it is shared. Older
// binaries can update primary rows without maintaining this index, so never
// trust an old bucket, even if the schema or number of records is unchanged.
// Rebuild in bounded transactions. A crash leaves no usable partial index:
// the next open starts over, and unwrapped readers use primary rows only.
func (p *PrefixIndex) Wrap(db Store) (Store, error) {
	if !strings.HasPrefix(p.Derived, "index/") || p.Derived == p.Bucket {
		return nil, errors.New("invalid derived bucket")
	}
	var resume []byte
	for {
		err := db.Update(func(tx Tx) error {
			switch t := tx.(type) {
			case transaction:
				name := []byte(p.Derived)
				if resume == nil {
					if t.tx.Bucket(name) != nil {
						if err := t.tx.DeleteBucket(name); err != nil {
							return err
						}
					}
					if _, err := t.tx.CreateBucket(name); err != nil {
						return err
					}
					resume = []byte(p.Prefix)
				}
				c := t.b(p.Bucket).Cursor()
				prefix := []byte(p.Prefix)
				k, v := c.Seek(resume)
				resume = nil
				for n := 0; k != nil && bytes.HasPrefix(k, prefix); n++ {
					if n == 512 {
						resume = bytes.Clone(k)
						break
					}
					if err := p.Change(tx, string(k), nil, v); err != nil {
						return err
					}
					k, v = c.Next()
				}
				return nil
			case ramTx:
				t.data[p.Derived] = map[string][]byte{}
				return t.EachPrefix(p.Bucket, p.Prefix, func(key string, value []byte) error {
					return p.Change(tx, key, nil, value)
				})
			default:
				return errors.New("index requires the original state store")
			}
		})
		if err != nil {
			return nil, err
		}
		if resume == nil {
			return &indexedStore{db, p}, nil
		}
	}
}

func (p *PrefixIndex) Active(db Store) bool {
	s, ok := db.(*indexedStore)
	return ok && s.index == p
}

type indexedWrite struct {
	Tx
	index *PrefixIndex
}

func (w indexedWrite) Put(b, k string, v []byte) error {
	if b == w.index.Derived {
		return errors.New("cannot write derived index directly")
	}

	if p := w.index; b == p.Bucket && strings.HasPrefix(k, p.Prefix) {
		// A Put with an empty value still creates a key. Reserve nil for deletes.
		if v == nil {
			v = []byte{}
		}
		if err := p.Change(w.Tx, k, w.Get(b, k), v); err != nil {
			return err
		}
	}
	return w.Tx.Put(b, k, v)
}
func (w indexedWrite) Delete(b, k string) error {
	if b == w.index.Derived {
		return errors.New("cannot write derived index directly")
	}
	if p := w.index; b == p.Bucket && strings.HasPrefix(k, p.Prefix) {
		if err := p.Change(w.Tx, k, w.Get(b, k), nil); err != nil {
			return err
		}
	}
	return w.Tx.Delete(b, k)
}

func (s *indexedStore) Update(write func(Tx) error) error {
	return s.Store.Update(func(tx Tx) error {
		return write(indexedWrite{tx, s.index})
	})
}
