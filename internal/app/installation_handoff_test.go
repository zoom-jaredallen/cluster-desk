package app

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	su "clusterdesk.local/clusterdesk/internal/selfupdate"
	"clusterdesk.local/clusterdesk/internal/state"
)

type rejectInstallerWrite struct{ state.Store }

func (d rejectInstallerWrite) Update(write func(state.Tx) error) error {
	return d.Store.Update(func(tx state.Tx) error {
		if err := write(tx); err != nil {
			return err
		}
		return errors.New("fixture: commit failed")
	})
}

func handoffStart() ActivityEntry {
	return ActivityEntry{Time: time.Now().UTC(), Actor: "local", Namespace: "cert-manager", Resource: "cert-manager", Action: marketplaceEvent("", "started"), RequestID: deskID(), Status: http.StatusAccepted}
}

func reopenInstaller(t *testing.T, s *Server) {
	t.Helper()
	path, key := s.Desk.path, s.Desk.keyFile
	deskOK(t, s.Desk.Close())
	var err error
	s.Desk, s.Activity, err = OpenDesk(path, "", key)
	deskOK(t, err)
	d := s.Desk
	t.Cleanup(func() { d.Close() })
}

func TestInstallationRejectedStartNeverRetried(t *testing.T) {
	s, _, listener := installerFixture(t)
	fixture := deskFixture(t)
	s.Desk, s.Activity = fixture.Desk, fixture.Activity
	h := s.Handler()
	request := reviewedInstall(t, h)
	a := s.Activity
	a.db = rejectInstallerWrite{s.Desk.db}
	older := handoffStart()
	older.Action = marketplaceEvent("", "unknown")
	older.Status = 502
	if a.record(older) == nil {
		t.Fatal("injected failure did not trigger")
	}
	if w := installRequest(h, "POST", installPath, request); w.Code != 503 {
		t.Fatalf("status %d", w.Code)
	}
	if s.Installer.last.Id != "" {
		t.Fatal("rejected installation was accepted")
	}
	deskOK(t, listener.(*net.UnixListener).SetDeadline(time.Now().Add(30*time.Millisecond)))
	if conn, err := listener.Accept(); err == nil {
		conn.Close()
		t.Fatal("rejected installation reached worker")
	}
	a.db = s.Desk.db
	deskOK(t, a.record(ActivityEntry{Time: time.Now().UTC(), Actor: "local", Action: "unrelated"}))
	reopenInstaller(t, s)
	for _, event := range s.Activity.list("", true) {
		if installerTransition(event) && event.RequestID != older.RequestID {
			t.Fatal("rejected operation leaked into durable history")
		}
	}
	if pending := s.Activity.interruptedInstallation(); pending == nil || pending.RequestID != older.RequestID {
		t.Fatal("rejection replaced earlier retryable observation")
	}
}

func priorInstallerWrite(t *testing.T, s *Server, event ActivityEntry) {
	t.Helper()
	deskOK(t, s.Desk.db.Update(func(tx state.Tx) error { return putRecord(tx, state.Activity, activityKey(event, deskID()), event) }))
}

func TestInstallationOlderWriterHandoff(t *testing.T) {
	s := deskFixture(t)
	entry := handoffStart()
	priorInstallerWrite(t, s, entry)
	reopenInstaller(t, s)
	if p := s.Activity.interruptedInstallation(); p == nil || p.RequestID != entry.RequestID {
		t.Fatal("lost older writer start")
	}
	unrelated := entry
	unrelated.RequestID = deskID()
	unrelated.Time = time.Now().UTC()
	unrelated.Action = marketplaceEvent("", "ready")
	unrelated.Status = 200
	priorInstallerWrite(t, s, unrelated)
	invalid := unrelated
	invalid.RequestID = entry.RequestID
	invalid.Time = time.Now().UTC()
	invalid.Action = marketplaceEvent("", "unexpected")
	priorInstallerWrite(t, s, invalid)
	reopenInstaller(t, s)
	if p := s.Activity.interruptedInstallation(); p == nil || p.RequestID != entry.RequestID {
		t.Fatal("unrelated completion cleared local operation")
	}
	terminal := unrelated
	terminal.Time = time.Now().UTC()
	terminal.RequestID = entry.RequestID
	priorInstallerWrite(t, s, terminal)
	later := handoffStart()
	priorInstallerWrite(t, s, later)
	unrelated.RequestID = later.RequestID
	unrelated.Time = time.Now().UTC()
	priorInstallerWrite(t, s, unrelated)
	reopenInstaller(t, s)
	if s.Activity.interruptedInstallation() != nil {
		t.Fatal("missed older writer terminal")
	}
}

func TestInstallationRestoreDoesNotHideOlderWriter(t *testing.T) {
	s := deskFixture(t)
	local := handoffStart()
	deskOK(t, s.Activity.record(local))
	incoming := handoffStart()
	incoming.Time = local.Time.Add(time.Hour)
	deskOK(t, s.Desk.db.Update(func(tx state.Tx) error {
		var duplicate string
		tx.Newest(state.Activity, func(k string, _ []byte) bool { duplicate = k; return false })
		raw, err := json.Marshal(incoming)
		if err != nil {
			return err
		}
		snap := state.Snapshot{Version: state.Schema, Created: time.Now(), Rows: map[string]map[string]json.RawMessage{
			state.Settings: {"policy": tx.Get(state.Settings, "policy")},
			state.Activity: {duplicate: raw, activityKey(incoming, deskID()): raw},
		}}
		rev, err := configDigest(tx, snap)
		if err != nil {
			return err
		}
		return mergeArchive(tx, snap, rev)
	}))
	reopenInstaller(t, s)
	rows := s.Activity.list("", true)
	if len(rows) != 2 || rows[0].RequestID != incoming.RequestID || rows[1].RequestID != local.RequestID {
		t.Fatal("restore overwrote local evidence or dropped imported history")
	}
	if p := s.Activity.interruptedInstallation(); p == nil || p.RequestID != local.RequestID {
		t.Fatal("imported start took over")
	}
	terminal := local
	terminal.Time = time.Now().UTC()
	terminal.Action = marketplaceEvent("", "ready")
	terminal.Status = 200
	priorInstallerWrite(t, s, terminal)
	reopenInstaller(t, s)
	if s.Activity.interruptedInstallation() != nil {
		t.Fatal("future imported row hid older writer completion")
	}
}

func TestInstallationDowngradePreservesUpgradeBarrier(t *testing.T) {
	s := deskFixture(t)
	// RC92 persisted the local marker without a scan checkpoint.
	prior := handoffStart()
	prior.Action = marketplaceEvent("", "ready")
	prior.Status = 200
	deskOK(t, s.Activity.record(prior))
	newer := handoffStart()
	priorInstallerWrite(t, s, newer)
	reopenInstaller(t, s)
	if _, err := s.upgradeBackup(su.Request{}); err == nil {
		t.Fatal("upgrade allowed before recovery observer initialized")
	}
	// Losing Activity to retention cannot erase the job.
	deskOK(t, s.Desk.db.Update(func(tx state.Tx) error {
		p, err := deskPolicy(tx)
		if err != nil {
			return err
		}
		return prune(tx, p, newer.Time.AddDate(2, 0, 0))
	}))
	reopenInstaller(t, s)
	if pending := s.Activity.interruptedInstallation(); pending == nil || pending.RequestID != newer.RequestID {
		t.Fatal("downgrade handoff lost on pruning")
	}
	newer.Time = time.Now().UTC()
	newer.Action = marketplaceEvent("", "ready")
	newer.Status = http.StatusOK
	priorInstallerWrite(t, s, newer)
	reopenInstaller(t, s)
	_, err := s.upgradeBackup(su.Request{})
	deskOK(t, err)
}
