package state

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"time"
)

const MaxArchive = 12 << 20
const header = "CLUSTERDESK-BACKUP-1\n"

var ErrArchive = errors.New("invalid backup, schema or encryption key")

type Snapshot struct {
	Version string
	Created time.Time
	Rows    map[string]map[string]json.RawMessage
}

func aead(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, ErrArchive
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Export logical records in a single read transaction. Never open uploaded
// database pages with mmap. Internal migration and scheduler markers stay local.
func Seal(db Store, key []byte, now time.Time) ([]byte, error) {
	g, e := aead(key)
	if e != nil {
		return nil, e
	}
	var raw []byte
	n := 0
	e = db.View(func(t Tx) error {
		// Bolt values are valid until this read transaction returns. Encode
		// here so we never need a second owned copy of every stored record.
		snap := Snapshot{Schema, now.UTC(), map[string]map[string]json.RawMessage{}}
		for _, b := range archived {
			rows := map[string]json.RawMessage{}
			snap.Rows[b] = rows
			if err := t.Each(b, func(k string, v []byte) error {
				n += len(k) + len(v) + 8
				if n > MaxArchive {
					return errors.New("backup exceeds size limit")
				}
				rows[k] = v
				return nil
			}); err != nil {
				return err
			}
		}
		var err error
		raw, err = json.Marshal(snap)
		return err
	})
	if e != nil {
		return nil, e
	}
	defer clear(raw)
	if len(raw)+len(header)+g.Overhead() > MaxArchive {
		return nil, errors.New("backup exceeds size limit")
	}
	return g.Seal([]byte(header), nil, raw, []byte(header)), nil
}
func Unseal(data, key []byte) (Snapshot, error) {
	return unseal(data, key, nil)
}

// Consume decrypts a privately owned upload in place and clears the buffer
// before returning. Hash the ciphertext before calling, never afterwards.
func Consume(data, key []byte) (Snapshot, error) {
	defer clear(data)
	if len(data) < len(header) {
		return Snapshot{}, ErrArchive
	}
	return unseal(data, key, data[len(header):len(header)])
}

func unseal(data, key, dst []byte) (Snapshot, error) {
	var s Snapshot
	g, e := aead(key)
	if e != nil || len(data) > MaxArchive || !bytes.HasPrefix(data, []byte(header)) {
		return s, ErrArchive
	}
	raw, e := g.Open(dst, nil, data[len(header):], []byte(header))
	if e != nil {
		return s, ErrArchive
	}
	if json.Unmarshal(raw, &s) != nil || s.Created.IsZero() {
		return Snapshot{}, ErrArchive
	}
	want := archived
	switch s.Version {
	case Schema:
	case "1":
		want = legacy
	default:
		return Snapshot{}, ErrArchive
	}
	if len(s.Rows) != len(want) {
		return Snapshot{}, ErrArchive
	}
	for _, b := range want {
		if s.Rows[b] == nil {
			return Snapshot{}, ErrArchive
		}
	}
	// Present older archives in the current shape. They carry no accounts.
	for _, b := range archived {
		if s.Rows[b] == nil {
			s.Rows[b] = map[string]json.RawMessage{}
		}
	}
	return s, nil
}
