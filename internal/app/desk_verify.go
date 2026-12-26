package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"

	"clusterdesk.local/clusterdesk/internal/accounts"
	"clusterdesk.local/clusterdesk/internal/state"
)

// Use the same merge transaction as a reviewed restore. No Server, workers,
// network clients or live database handles enter this path.
func verifyRestore(path string, raw, key []byte) error {
	snap, e := state.Unseal(raw, key)
	if e != nil || validateArchive(snap) != nil {
		return state.ErrArchive
	}
	// A private workspace on the application volume also exercises its filesystem.
	dir, e := os.MkdirTemp(filepath.Dir(path), ".desk-verify-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	scratch := filepath.Join(dir, "restore.db")
	db, e := state.Open(scratch)
	if e != nil {
		return e
	}
	e = db.Update(func(tx state.Tx) error {
		if len(snap.Rows[state.Roles]) != 0 {
			if err := accounts.EnsureBuiltinRoles(tx); err != nil {
				return err
			}
		}
		rev, e := configDigest(tx, snap)
		if e != nil {
			return e
		}
		return mergeArchive(tx, snap, rev)
	})
	closed := db.Close()
	if e != nil {
		return e
	}
	if closed != nil {
		return closed
	}
	db, e = state.Open(scratch)
	if e != nil {
		return e
	}
	defer db.Close()
	if e = db.Check(); e != nil {
		return e
	}
	return db.View(func(tx state.Tx) error {
		for bucket, rows := range snap.Rows {
			count := 0
			err := tx.Each(bucket, func(name string, data []byte) error {
				count++
				if !restoredRecord(bucket, rows[name], data) {
					return errors.New("restored record mismatch")
				}
				return nil
			})
			if err != nil {
				return err
			}
			if count != len(rows) {
				return errors.New("restored record count mismatch")
			}
		}
		return nil
	})
}
func restoredRecord(bucket string, src, dst []byte) bool {
	switch bucket {
	case state.Activity:
		var event ActivityEntry
		if json.Unmarshal(src, &event) != nil {
			return false
		}
		if !installerTransition(event) {
			return bytes.Equal(src, dst)
		}
		// Only the import marker may change. Compare every other field,
		// including fields unknown to this version of ActivityEntry.
		original, err := installerFields(src)
		if err != nil {
			return false
		}
		restored, err := installerFields(dst)
		if err != nil || string(restored["importedInstaller"]) != "true" {
			return false
		}
		delete(original, "importedInstaller")
		delete(restored, "importedInstaller")
		return reflect.DeepEqual(original, restored)
	case state.Profiles, state.Settings:
		var a, b map[string]json.RawMessage
		if json.Unmarshal(src, &a) != nil || json.Unmarshal(dst, &b) != nil || len(b["revision"]) == 0 {
			return false
		}
		delete(a, "revision")
		delete(b, "revision")
		return reflect.DeepEqual(a, b)
	case state.Tasks:
		var a, b powerRecord
		if json.Unmarshal(src, &a) != nil || json.Unmarshal(dst, &b) != nil {
			return false
		}
		if pendingPower(a.Task.State) {
			if b.Task.State != "Unknown" || b.Task.Finished == nil || b.Task.Reason == "" {
				return false
			}
			a.Task.State = b.Task.State
			a.Task.Finished = b.Task.Finished
			a.Task.Reason = b.Task.Reason
		}
		return reflect.DeepEqual(a, b)
	default:
		return bytes.Equal(src, dst)
	}
}
