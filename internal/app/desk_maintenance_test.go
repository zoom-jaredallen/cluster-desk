package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
)

func TestUpgradeGuardsRunningInstaller(t *testing.T) {
	s := deskFixture(t)
	s.Installer = NewInstaller(t.Context(), "")
	s.Installer.last.State = "running"
	if _, err := s.upgradeBackup(); err == nil {
		t.Fatal("accepted update during asynchronous install")
	}
	s.Installer.last.State = "unknown"
	s.Installer.pending = &ActivityEntry{}
	if _, err := s.upgradeBackup(); err == nil {
		t.Fatal("accepted uncertain outcome")
	}
	s.Installer.pending = nil
	s.Installer.last.State = "ready"
	_, err := s.upgradeBackup()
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
	old := time.Now().AddDate(0, 0, -120)
	deskOK(t, os.Chtimes(filepath.Join(d.dir(), files[0].Name), old, old))
	deskOK(t, d.cycle(due.Add(time.Hour), true))
	if !d.validUpgradeBackup(files[0].Name) {
		t.Fatal("removed only recovery point")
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
