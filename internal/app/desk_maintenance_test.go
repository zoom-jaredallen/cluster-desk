package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	su "clusterdesk.local/clusterdesk/internal/selfupdate"
	"clusterdesk.local/clusterdesk/internal/state"
)

func TestUpgradeGuardsRunningInstaller(t *testing.T) {
	s := deskFixture(t)
	s.Installer = NewInstaller(t.Context(), "")
	s.Installer.last.State = "running"
	if _, err := s.upgradeBackup(su.Request{}); err == nil {
		t.Fatal("accepted update during asynchronous install")
	}
	s.Installer.last.State = "unknown"
	s.Installer.pending = &ActivityEntry{}
	if _, err := s.upgradeBackup(su.Request{}); err == nil {
		t.Fatal("accepted uncertain outcome")
	}
	s.Installer.pending = nil
	s.Installer.last.State = "ready"
	_, err := s.upgradeBackup(su.Request{})
	deskOK(t, err)
}

func TestScheduledRetrySurvivesRestart(t *testing.T) {
	t.Setenv("CLUSTERDESK_BACKUP_ENABLED", "true")
	t.Setenv("CLUSTERDESK_BACKUP_SCHEDULE", "0 2 * * *")
	d := deskFixture(t).Desk
	key := d.keyFile
	d.keyFile = ""
	due := time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC)
	if d.cycle(due, false) == nil {
		t.Fatal("missing key should fail")
	}
	deskOK(t, d.cycle(due.Add(20*time.Second), false))
	deskOK(t, d.Close())
	d, _, err := OpenDesk(d.path, "", key)
	deskOK(t, err)
	defer d.Close()
	deskOK(t, d.cycle(due.Add(5*time.Minute), false))
	files, err := d.files()
	deskOK(t, err)
	if len(files) != 1 || !d.validUpgradeBackup(files[0].Name) {
		t.Fatal("missed backup after key returned")
	}
	// Simulate the archive reaching disk before the scheduling transaction commits.
	deskOK(t, d.db.Update(func(tx state.Tx) error { return tx.Put(state.Meta, "next", []byte(due.Format(time.RFC3339))) }))
	deskOK(t, d.cycle(due.Add(6*time.Minute), false))
	again, err := d.files()
	deskOK(t, err)
	if len(again) != 1 || again[0] != files[0] {
		t.Fatal("duplicated completed occurrence")
	}
	// Both files exceed even the maximum retention. A newer, damaged
	// archive must not displace the only verified copy.
	cleanup := due.Add(time.Hour)
	old := cleanup.AddDate(0, 0, -120)
	damaged := filepath.Join(d.dir(), backupFilename(due.Add(time.Minute), deskID()))
	deskOK(t, os.WriteFile(damaged, []byte("truncated"), 0600))
	deskOK(t, os.Chtimes(damaged, old.Add(time.Minute), old.Add(time.Minute)))
	deskOK(t, os.Chtimes(filepath.Join(d.dir(), files[0].Name), old, old))
	deskOK(t, d.cycle(cleanup, true))
	if _, err := os.Stat(damaged); !os.IsNotExist(err) {
		t.Fatalf("cleanup did not remove expired sibling: %v", err)
	}
	if !d.validUpgradeBackup(files[0].Name) {
		t.Fatal("removed only recovery point")
	}
}

// Model a crash between the archive rename and acknowledging the write.
type rejectBackupAcknowledgement struct{ state.Store }

func (d rejectBackupAcknowledgement) Update(f func(state.Tx) error) error {
	return d.Store.Update(func(tx state.Tx) error {
		if err := f(tx); err != nil {
			return err
		}
		if tx.Get(state.Meta, "last") != nil {
			return errors.New("backup acknowledgement interrupted")
		}
		return nil
	})
}

func TestScheduledBackupPolicyEdits(t *testing.T) {
	t.Setenv("CLUSTERDESK_BACKUP_ENABLED", "true")
	t.Setenv("CLUSTERDESK_BACKUP_SCHEDULE", "0 2 * * *")
	due := time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC)
	for _, tc := range []string{"retention", "renamed", "reschedule", "disable"} {
		t.Run(tc, func(t *testing.T) {
			s := deskFixture(t)
			h, d := s.Handler(), s.Desk
			var cfg client.DeskStatus
			deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "settings", nil, 200), &cfg))
			p := cfg.Policy
			original := backupFilename(due, deskDigest([]byte(p.Revision))[:32])
			db, key := d.db, d.keyFile
			if tc == "renamed" {
				d.db = rejectBackupAcknowledgement{db}
			} else {
				d.keyFile = ""
			}
			if d.cycle(due, false) == nil {
				t.Fatal("expected failed backup")
			}
			d.db, d.keyFile = db, key
			var renamed os.FileInfo
			if tc == "renamed" {
				info, err := os.Stat(filepath.Join(d.dir(), original))
				deskOK(t, err)
				renamed = info
			}
			switch tc {
			case "reschedule":
				p.Schedule = "0 3 * * *"
			case "disable":
				p.Scheduled = false
			default:
				p.BackupDays = 8
			}
			var updated client.DeskPolicy
			deskOK(t, json.Unmarshal(deskCall(t, h, "PUT", "settings", p, 200), &updated))
			if p.Revision == updated.Revision {
				t.Fatal("policy revision not updated")
			}
			if tc == "renamed" {
				updated.TaskDays = 31
				deskCall(t, h, "PUT", "settings", updated, 200)
				deskOK(t, d.Close())
				reopened, _, err := OpenDesk(d.path, "", key)
				deskOK(t, err)
				defer reopened.Close()
				d = reopened
			}
			deskOK(t, d.cycle(due.Add(5*time.Minute), false))
			files, err := d.files()
			deskOK(t, err)
			var next, last string
			if renamed != nil {
				info, err := os.Stat(filepath.Join(d.dir(), original))
				deskOK(t, err)
				if !os.SameFile(info, renamed) {
					t.Fatal("replaced archive instead of acknowledging it")
				}
			}
			deskOK(t, d.db.View(func(tx state.Tx) error {
				if tx.Get(state.Meta, backupScheduleKey) != nil {
					return errors.New("kept previous occurrence identity")
				}
				next = string(tx.Get(state.Meta, "next"))
				last = string(tx.Get(state.Meta, "last"))
				return nil
			}))
			switch tc {
			case "disable":
				if len(files) != 0 || next != "" {
					t.Fatal("disabled schedule kept pending work")
				}
			case "reschedule":
				if len(files) != 0 || next != due.Add(time.Hour).Format(time.RFC3339) {
					t.Fatalf("incorrect replacement schedule: %s", next)
				}
				deskOK(t, d.cycle(due.Add(time.Hour), false))
				files, err = d.files()
				deskOK(t, err)
				if len(files) != 1 || !d.validUpgradeBackup(files[0].Name) {
					t.Fatal("replacement schedule did not run")
				}
			default:
				if len(files) != 1 || files[0].Name != original || !d.validUpgradeBackup(original) || last == "" || next != due.AddDate(0, 0, 1).Format(time.RFC3339) {
					t.Fatalf("expected one acknowledged archive for original occurrence, got %d files, last=%q next=%q", len(files), last, next)
				}
			}
		})
	}
}

func TestBackupRequiresRestorableRecords(t *testing.T) {
	d := deskFixture(t).Desk
	deskOK(t, d.db.Update(func(tx state.Tx) error { return tx.Put(state.Tasks, "wrong-id", []byte("{}")) }))
	if _, err := d.saveBackup(time.Now()); err == nil {
		t.Fatal("acknowledged invalid task archive")
	}
}

func TestImportedActivityCannotScheduleRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desk")
	desk, _, err := OpenDesk(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	entry := ActivityEntry{Time: now, Actor: "actor", Resource: "cert-manager", Namespace: "cert-manager", Action: marketplaceEvent("", "started"), RequestID: deskID(), Status: 202}
	err = desk.db.Update(func(tx state.Tx) error {
		snap := state.Snapshot{Version: state.Schema, Created: now, Rows: map[string]map[string]json.RawMessage{state.Settings: {"policy": tx.Get(state.Settings, "policy")}, state.Activity: {}}}
		raw, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		snap.Rows[state.Activity][activityKey(entry, deskID())] = raw
		if err := validateArchive(snap); err != nil {
			return err
		}
		rev, err := configDigest(tx, snap)
		if err != nil {
			return err
		}
		return mergeArchive(tx, snap, rev)
	})
	if err != nil {
		t.Fatal(err)
	}
	desk.Close()
	desk, act, err := OpenDesk(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	if p := act.interruptedInstallation(); p != nil {
		t.Fatal("imported job identified as local")
	}
}

func TestLocalInstallerMarkerSurvivesPruning(t *testing.T) {
	s := deskFixture(t)
	e := ActivityEntry{Time: time.Now().UTC(), Actor: "local", Namespace: "cert-manager", Resource: "cert-manager", Action: marketplaceEvent("", "started"), RequestID: deskID(), Status: 202}
	deskOK(t, s.Activity.record(e))
	deskOK(t, s.Desk.db.Update(func(tx state.Tx) error {
		// Reopen a legacy database with only an audit record.
		return tx.Delete(state.Meta, localInstallerKey)
	}))
	deskOK(t, s.Desk.Close())
	d, a, err := OpenDesk(s.Desk.path, "", "")
	deskOK(t, err)
	defer d.Close()
	deskOK(t, d.db.Update(func(tx state.Tx) error {
		p, err := deskPolicy(tx)
		if err != nil {
			return err
		}
		return prune(tx, p, e.Time.AddDate(2, 0, 0))
	}))
	if len(a.list("", true)) != 0 {
		t.Fatal("expected pruned history")
	}
	if pending := a.interruptedInstallation(); pending == nil || pending.RequestID != e.RequestID {
		t.Fatal("lost local operation")
	}
	e.Action = marketplaceEvent("", "ready")
	e.Status = 200
	deskOK(t, a.record(e))
	if a.interruptedInstallation() != nil {
		t.Fatal("terminal result ignored")
	}
}

func TestCorruptActivityCannotClearInstallerDuringMigration(t *testing.T) {
	s := deskFixture(t)
	err := s.Desk.db.Update(func(tx state.Tx) error {
		if err := tx.Delete(state.Meta, localInstallerKey); err != nil {
			return err
		}
		if err := tx.Put(state.Activity, "newest", []byte("{")); err != nil {
			return err
		}
		return migrateInstallerState(tx)
	})
	if err != state.ErrArchive {
		t.Fatalf("migration returned %v", err)
	}
}
