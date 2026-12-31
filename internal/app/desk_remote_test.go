package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

type testBucket struct {
	data           map[string][]byte
	when           time.Time
	offline        bool
	reads, deletes int
}

func (b *testBucket) List(context.Context, int) (remoteInventory, error) {
	if b.offline {
		return nil, errors.New("sensitive endpoint error")
	}
	out := make(remoteInventory, len(b.data))
	for name, data := range b.data {
		out[name] = remoteObject{Tag: deskDigest(data), Modified: b.when, Size: int64(len(data))}
	}
	return out, nil
}
func (b *testBucket) Put(_ context.Context, name string, data []byte) (string, error) {
	if _, ok := b.data[name]; ok {
		return "", errors.New("overwrite")
	}
	b.data[name] = bytes.Clone(data)
	return deskDigest(data), nil
}
func (b *testBucket) Get(_ context.Context, name, tag string) ([]byte, error) {
	b.reads++
	if deskDigest(b.data[name]) != tag {
		return nil, errors.New("changed")
	}
	return bytes.Clone(b.data[name]), nil
}
func (b *testBucket) Delete(_ context.Context, name, tag string) error {
	if deskDigest(b.data[name]) != tag {
		return errors.New("changed")
	}
	b.deletes++
	delete(b.data, name)
	return nil
}
func remoteFixture(t *testing.T) (*Server, *testBucket, time.Time) {
	s := deskFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	b := &testBucket{data: map[string][]byte{}, when: now}
	deskOK(t, s.Desk.enableRemote(b, "https://example.org/bucket/lab/", 30, 7))
	return s, b, now
}
func remoteRun(t *testing.T, d *Desk, now time.Time, force bool, success bool) client.RemoteStatus {
	t.Helper()
	err := d.syncRemote(context.Background(), now, force)
	if (err == nil) != success {
		t.Fatalf("unexpected sync result %v", err)
	}
	status, e := d.remoteStatus()
	deskOK(t, e)
	if (status.Error == "") != success {
		t.Fatalf("unexpected remote status %q", status.Error)
	}
	return *status
}
func TestRemoteRecoveryRetention(t *testing.T) {
	s, b, now := remoteFixture(t)
	priorInstallerWrite(t, s, handoffStart())
	d := s.Desk
	deskOK(t, d.db.Update(func(tx state.Tx) error {
		return putRecord(tx, state.Tasks, "queued", powerRecord{Task: client.PowerTask{Id: "queued", State: "Queued"}})
	}))
	first, e := d.saveBackup(now)
	deskOK(t, e)
	b.offline = true
	st := remoteRun(t, d, now, false, false)
	if bytes.Contains([]byte(st.Error), []byte("sensitive")) {
		t.Fatal("provider detail exposed")
	}
	b.offline = false
	st = remoteRun(t, d, now, false, true)
	if len(b.data) != 1 || st.VerifiedFile != first.Name || st.VerifiedAt == "" {
		t.Fatal("missing verified upload")
	}
	reads := b.reads
	remoteRun(t, d, now.Add(time.Hour), false, true)
	if b.reads != reads {
		t.Fatal("unnecessary download")
	}
	remoteRun(t, d, now.Add(7*24*time.Hour), false, true)
	if b.reads <= reads {
		t.Fatal("periodic verification skipped")
	}
	deskOK(t, d.db.View(func(tx state.Tx) error {
		tasks, e := readTasks(tx)
		if len(tasks) != 1 || tasks[0].Task.State != "Queued" {
			t.Fatal("verification modified live queue")
		}
		return e
	}))
	dirs, e := os.ReadDir(filepath.Dir(d.path))
	deskOK(t, e)
	for _, x := range dirs {
		if x.IsDir() && x.Name() != "backups" {
			t.Fatal("scratch database left behind")
		}
	}
	foreign := "desk-20200101T000000Z-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.cdesk"
	b.data[foreign] = []byte("unowned")
	later := now.Add(31 * 24 * time.Hour)
	second, e := d.saveBackup(later)
	deskOK(t, e)
	// Only a successful verification may unlock retention.
	original, e := os.ReadFile(filepath.Join(d.dir(), second.Name))
	deskOK(t, e)
	b.data[second.Name] = []byte("corrupt")
	remoteRun(t, d, later, true, false)
	if b.deletes != 0 {
		t.Fatal("pruned after failure")
	}
	delete(b.data, second.Name)
	st = remoteRun(t, d, later, true, true)
	if st.VerifiedFile != second.Name || b.deletes != 1 || b.data[foreign] == nil || !bytes.Equal(b.data[second.Name], original) {
		t.Fatal("unsafe retention")
	}
	remoteRun(t, d, later.Add(time.Hour), false, true)
	if b.data[first.Name] != nil {
		t.Fatal("expired upload recreated")
	}
}
func TestRemoteAdmin(t *testing.T) {
	s, b, now := remoteFixture(t)
	h := s.Handler()
	f, e := s.Desk.saveBackup(now)
	deskOK(t, e)
	st := remoteRun(t, s.Desk, now, false, true)
	p := st.Policy
	p.RetentionDays = 0
	deskCall(t, h, "PUT", "remote", p, 400)
	p.RetentionDays = 15
	deskCall(t, h, "PUT", "remote", p, 200)
	deskCall(t, h, "PUT", "remote", p, 409)
	deskCall(t, h, "POST", "remote/verify", nil, 202)
	body := deskCall(t, h, "GET", "remote/"+f.Name, nil, 200)
	if !bytes.Equal(body, b.data[f.Name]) {
		t.Fatal("download")
	}
	var status client.DeskStatus
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "settings", nil, 200), &status))
	if status.Remote == nil || status.Remote.Policy.RetentionDays != 15 {
		t.Fatal("status")
	}
	deskCall(t, h, "GET", "remote/other", nil, 404)
	s.Writes = false
	for method, path := range map[string]string{http.MethodGet: "remote/" + f.Name, http.MethodPost: "remote/verify", http.MethodPut: "remote"} {
		deskCall(t, h, method, path, nil, 403)
	}
}

func TestRemoteSafety(t *testing.T) {
	s, b, now := remoteFixture(t)
	d := s.Desk
	f, e := d.saveBackup(now)
	deskOK(t, e)
	path := filepath.Join(d.dir(), f.Name)
	raw, e := os.ReadFile(path)
	deskOK(t, e)
	deskOK(t, os.WriteFile(path, []byte("not an encrypted archive"), 0600))
	remoteRun(t, d, now, false, false)
	if len(b.data) != 0 {
		t.Fatal("uploaded plaintext")
	}
	deskOK(t, os.WriteFile(path, raw, 0600))
	sentinel := d.path + ".restore-check"
	deskOK(t, os.WriteFile(sentinel, []byte("unrelated"), 0600))
	remoteRun(t, d, now, true, true)
	got, e := os.ReadFile(sentinel)
	deskOK(t, e)
	if string(got) != "unrelated" {
		t.Fatal("overwrote unrelated file")
	}
	// A failed manual test must be retried before the next scheduled date.
	newer, e := d.saveBackup(now.Add(time.Hour))
	deskOK(t, e)
	b.data[newer.Name] = []byte("damaged")
	remoteRun(t, d, now.Add(time.Hour), true, false)
	remoteRun(t, d, now.Add(2*time.Hour), false, false)
	delete(b.data, newer.Name)
	st := remoteRun(t, d, now.Add(3*time.Hour), false, true)
	if st.VerifiedFile != newer.Name {
		t.Fatal("failed verification did not retry")
	}
}
func TestRemoteRestartAndScope(t *testing.T) {
	s, b, now := remoteFixture(t)
	d := s.Desk
	f, e := d.saveBackup(now)
	deskOK(t, e)
	remoteRun(t, d, now, false, true)
	h := s.Handler()
	deskCall(t, h, "POST", "remote/verify", nil, 202)
	deskOK(t, d.Close())
	reopened, _, e := OpenDesk(d.path, "", d.keyFile)
	deskOK(t, e)
	defer reopened.Close()
	deskOK(t, reopened.enableRemote(b, d.remote.destination, 60, 20))
	st, e := reopened.remoteStatus()
	deskOK(t, e)
	if !st.Busy || st.Policy.RetentionDays != 30 {
		t.Fatal("lost queued verification or persisted policy")
	}
	reads := b.reads
	remoteRun(t, reopened, now.Add(time.Hour), false, true)
	if b.reads <= reads {
		t.Fatal("queued verification not run")
	}
	deskOK(t, reopened.enableRemote(b, "https://example.org/bucket/other/", 1, 1))
	other, e := reopened.journal()
	deskOK(t, e)
	if len(other.Owned) != 0 || other.Status.VerifiedAt != "" {
		t.Fatal("authority crossed destinations")
	}
	if _, ok := b.data[f.Name]; !ok {
		t.Fatal("lost archive")
	}
}

func TestScheduledLocalBackupWakesRemoteWorker(t *testing.T) {
	s, _, now := remoteFixture(t)
	d := s.Desk
	deskOK(t, d.db.Update(func(tx state.Tx) error {
		p, e := deskPolicy(tx)
		if e != nil {
			return e
		}
		p.Scheduled = true
		p.Schedule = now.Format("04 15") + " * * *"
		return putRecord(tx, state.Settings, "policy", p)
	}))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); d.runRemote(ctx) }()
	defer func() { cancel(); <-done }()
	wait := func(ok func(client.RemoteStatus) bool) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			status, e := d.remoteStatus()
			deskOK(t, e)
			if !status.Busy && ok(*status) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("remote worker did not reach expected state")
	}
	wait(func(s client.RemoteStatus) bool { return s.CheckedAt != "" && s.Count == 0 })
	deskOK(t, d.cycle(now, false))
	wait(func(s client.RemoteStatus) bool {
		return s.Count == 1 && s.VerifiedFile == s.Backups[0].Name && s.Error == ""
	})
}
func TestRemoteReplacementLosesDeleteAuthority(t *testing.T) {
	s, b, now := remoteFixture(t)
	d := s.Desk
	first, e := d.saveBackup(now)
	deskOK(t, e)
	remoteRun(t, d, now, true, true)
	b.data[first.Name] = []byte("replacement")
	later := now.Add(32 * 24 * time.Hour)
	_, e = d.saveBackup(later)
	deskOK(t, e)
	remoteRun(t, d, later, true, true)
	if b.deletes != 0 || string(b.data[first.Name]) != "replacement" {
		t.Fatal("removed a replaced object")
	}
}

func TestDamagedLocalFileDoesNotBlockNewRestoreProof(t *testing.T) {
	s, _, now := remoteFixture(t)
	d := s.Desk
	bad, e := d.saveBackup(now)
	deskOK(t, e)
	deskOK(t, os.WriteFile(filepath.Join(d.dir(), bad.Name), []byte("damaged"), 0600))
	next := now.Add(time.Hour)
	good, e := d.saveBackup(next)
	deskOK(t, e)
	status := remoteRun(t, d, next, true, false)
	if status.VerifiedFile != good.Name || status.Count != 1 {
		t.Fatal("a damaged older file blocked verification of the newest remote archive")
	}
}
