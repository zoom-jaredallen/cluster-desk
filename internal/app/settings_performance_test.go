package app

import (
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

func statusFixture(t testing.TB, n int) *Desk {
	t.Helper()
	d := deskFixture(t).Desk
	deskOK(t, d.enableRemote(&testBucket{}, "https://example.org/test", 30, 7))
	j, err := d.journal()
	deskOK(t, err)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("desk-20260101T000000Z-%032x.cdesk", i)
		j.Owned[name] = "tag"
		if i < 100 {
			j.Status.Backups = append(j.Status.Backups, client.DeskBackup{Name: name, Bytes: i})
		}
	}
	j.Status.Count = n
	deskOK(t, d.writeJournal(j))
	return d
}

func settingsFixture(t testing.TB, n int) func() {
	t.Helper()
	s := deskFixture(t)
	deskOK(t, s.Desk.db.Update(func(tx state.Tx) error {
		for i := 0; i < n; i++ {
			if err := tx.Put(state.Activity, fmt.Sprintf("%064d", i), []byte("{}")); err != nil {
				return err
			}
		}
		return nil
	}))
	r := httptest.NewRequest("GET", "/api/v1/desk/settings", nil)
	return func() {
		w := httptest.NewRecorder()
		if err := s.deskSettings(w, r, nil); err != nil || w.Code != 200 {
			t.Fatal(err, w.Code)
		}
	}
}

func TestSettingsPollAllocations(t *testing.T) {
	for _, tc := range []struct {
		name string
		read func(int) func()
	}{
		{"settings", func(n int) func() { return settingsFixture(t, n) }},
		{"remote", func(n int) func() {
			d := statusFixture(t, n)
			return func() {
				status, err := d.remoteStatus()
				if err != nil || status.Count != n || len(status.Backups) != 100 {
					t.Fatal(err)
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			small := testing.AllocsPerRun(5, tc.read(100))
			large := testing.AllocsPerRun(5, tc.read(10001))
			if large > small+32 {
				t.Fatalf("allocations scaled with retained records: %.0f -> %.0f", small, large)
			}
		})
	}
}

func BenchmarkSettingsPoll(b *testing.B) {
	for _, n := range []int{100, 10001, 87600} {
		b.Run(fmt.Sprintf("remote-%d", n), func(b *testing.B) {
			d := statusFixture(b, n)
			_, err := d.remoteStatus()
			deskOK(b, err)
			b.ReportAllocs()
			for b.Loop() {
				s, e := d.remoteStatus()
				if e != nil || s.Count != n {
					b.Fatal(e)
				}
			}
		})
	}
	b.Run("activity-10000", func(b *testing.B) {
		read := settingsFixture(b, 10000)
		b.ReportAllocs()
		for b.Loop() {
			read()
		}
	})
}

func TestRemoteStatusTracksCommittedJournal(t *testing.T) {
	d := statusFixture(t, 100)
	first, err := d.remoteStatus()
	deskOK(t, err)
	first.Backups[0].Name = "mutated"
	j, err := d.journal()
	deskOK(t, err)
	j.Status.Error = "failed verification"
	j.Status.VerifiedFile = "previous"
	original := d.db
	d.db = &failJournalCommit{Store: original, id: d.remote.id}
	if d.writeJournal(j) == nil {
		t.Fatal("expected rollback")
	}
	d.db = original
	prior, err := d.remoteStatus()
	deskOK(t, err)
	if prior.Error != "" || prior.Backups[0].Name == "mutated" {
		t.Fatal("uncommitted status exposed")
	}
	deskOK(t, d.writeJournal(j))
	d.remote.active.Store(true)
	current, err := d.remoteStatus()
	deskOK(t, err)
	if current.Error != j.Status.Error || current.VerifiedFile != "previous" || !current.Busy {
		t.Fatal("stale status")
	}
	d.remote.active.Store(false)
	deskOK(t, d.db.Update(func(tx state.Tx) error { return tx.Put(state.Meta, d.remote.id, []byte("{}")) }))
	if _, err := d.remoteStatus(); err == nil {
		t.Fatal("corrupt journal hidden by status cache")
	}
}

func TestRemoteStatusConcurrentReadersAndReceipts(t *testing.T) {
	d := statusFixture(t, 100)
	j, err := d.journal()
	deskOK(t, err)
	const file = "desk-20260101T000000Z-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.cdesk"
	deskOK(t, d.recordUpload(&j, file, "uploaded"))
	var readers sync.WaitGroup
	for range 4 {
		readers.Go(func() {
			for range 20 {
				s, err := d.remoteStatus()
				if err != nil || s.Count != 100 || len(s.Backups) != 100 || s.Backups[0].Name == "" || s.Error != s.VerifiedFile {
					t.Errorf("inconsistent committed status: %v", err)
					return
				}
				s.Backups[0].Name = ""
			}
		})
	}
	for i := range 5 {
		// All readers must see the same revision for both fields, even while
		// the interrupted upload is being folded into the journal.
		j, err = d.journal()
		deskOK(t, err)
		if j.Owned[file] != "uploaded" {
			t.Fatal("receipt lost")
		}
		j.Status.Error = fmt.Sprint(i)
		j.Status.VerifiedFile = j.Status.Error
		deskOK(t, d.writeJournal(j))
	}
	readers.Wait()
	s, err := d.remoteStatus()
	deskOK(t, err)
	if s.Error != "4" {
		t.Fatal("stale revision after concurrent reads")
	}
	deskOK(t, d.db.Update(func(tx state.Tx) error { return tx.Put(state.Meta, d.remote.id+"/receipt/invalid", []byte("tag")) }))
	if _, err := d.remoteStatus(); err == nil {
		t.Fatal("status ignored malformed receipt")
	}
	if _, err := d.journal(); err == nil {
		t.Fatal("journal ignored malformed receipt")
	}
}
