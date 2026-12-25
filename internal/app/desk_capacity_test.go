package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestMaintenanceRetriesSkippedCleanup(t *testing.T) {
	for _, busy := range []bool{true, false} {
		t.Run(fmt.Sprint("busy=", busy), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, _, err := OpenDesk("", "", "")
				deskOK(t, err)
				defer d.Close()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				expired := func() {
					deskOK(t, d.db.Update(func(tx state.Tx) error {
						return putRecord(tx, state.Activity, "expired", ActivityEntry{Time: time.Now().AddDate(-2, 0, 0)})
					}))
				}
				has := func(want bool) {
					t.Helper()
					var found bool
					deskOK(t, d.db.View(func(tx state.Tx) error {
						found = tx.Get(state.Activity, "expired") != nil
						return nil
					}))
					if found != want {
						t.Fatalf("expired row present = %t, want %t", found, want)
					}
				}
				if busy {
					expired()
					d.backupMu.Lock()
				} else {
					deskOK(t, d.db.Update(func(tx state.Tx) error { return tx.Put(state.Activity, "expired", []byte("{")) }))
				}
				go d.maintain(ctx)
				synctest.Wait()
				has(true)
				if busy {
					d.backupMu.Unlock()
				} else {
					expired()
				}
				time.Sleep(20 * time.Second)
				synctest.Wait()
				if !busy {
					has(true)
					time.Sleep(4*time.Minute + 40*time.Second)
					synctest.Wait()
				}
				has(false)
				// Success returns to the hourly cadence.
				expired()
				time.Sleep(20 * time.Second)
				synctest.Wait()
				has(true)
				cancel()
				synctest.Wait()
			})
		})
	}
}

// Use the production SDK paginator with fake storage. No external credentials.
func archivePages(t *testing.T, page func(io.Writer, string)) *s3ArchiveBucket {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Query().Get("prefix") != "lab/desk-" || r.URL.Query().Get("max-keys") != "1000" {
			t.Error("unexpected inventory scope")
		}
		w.Header().Set("Content-Type", "application/xml")
		io.WriteString(w, "<ListBucketResult>")
		page(w, r.URL.Query().Get("continuation-token"))
		io.WriteString(w, "</ListBucketResult>")
	}))
	t.Cleanup(server.Close)
	api := s3.New(s3.Options{Region: "us-east-1", BaseEndpoint: aws.String(server.URL), Credentials: aws.AnonymousCredentials{}, UsePathStyle: true, RetryMaxAttempts: 1})
	return &s3ArchiveBucket{api: api, bucket: "backup", prefix: "lab/"}
}

func archiveXML(w io.Writer, name, tag string) {
	fmt.Fprintf(w, "<Contents><Key>lab/%s</Key><Size>8</Size><ETag>%s</ETag><LastModified>2020-01-01T00:00:00Z</LastModified></Contents>", name, tag)
}

func TestRemoteS3BeyondTenThousand(t *testing.T) {
	b := archivePages(t, func(w io.Writer, token string) {
		var start int
		if token != "" {
			fmt.Sscan(token, &start)
		}
		end := min(start+1000, 10001)
		for i := start; i < end; i++ {
			archiveXML(w, fmt.Sprintf("desk-20200101T000000Z-%032x.cdesk", i), "tag")
		}
		if end < 10001 {
			fmt.Fprintf(w, "<IsTruncated>true</IsTruncated><NextContinuationToken>%d</NextContinuationToken>", end)
		} else {
			io.WriteString(w, "<IsTruncated>false</IsTruncated>")
		}
	})
	files, err := b.List(t.Context())
	if err != nil || len(files) != 10001 {
		t.Fatalf("objects = %d, err = %v", len(files), err)
	}
}

func TestRemoteS3RejectsIncompletePages(t *testing.T) {
	for _, tc := range []string{"missing marker", "repeated token", "duplicate object", "missing token"} {
		t.Run(tc, func(t *testing.T) {
			b := archivePages(t, func(w io.Writer, token string) {
				archiveXML(w, "desk-20200101T000000Z-00000000000000000000000000000001.cdesk", "tag")
				switch tc {
				case "missing marker":
				case "missing token":
					io.WriteString(w, "<IsTruncated>true</IsTruncated>")
				case "duplicate object", "repeated token":
					if token == "" || tc == "repeated token" {
						io.WriteString(w, "<IsTruncated>true</IsTruncated><NextContinuationToken>again</NextContinuationToken>")
					} else {
						io.WriteString(w, "<IsTruncated>false</IsTruncated>")
					}
				}
			})
			if _, err := b.List(t.Context()); err == nil {
				t.Fatal("incomplete inventory accepted")
			}
		})
	}
}

type clippedInventory struct {
	*testBucket
	listing *s3ArchiveBucket
}

func (c clippedInventory) List(ctx context.Context) ([]remoteObject, error) {
	return c.listing.List(ctx)
}

func TestRemoteS3OverflowStillUploads(t *testing.T) {
	s, b, now := remoteFixture(t)
	d := s.Desk
	previous, err := d.saveBackup(now)
	deskOK(t, err)
	proof := remoteRun(t, d, now, true, true)
	reads := b.reads
	later := now.AddDate(0, 0, 31)
	newest, err := d.saveBackup(later)
	deskOK(t, err)
	listing := archivePages(t, func(w io.Writer, token string) {
		var n int
		if token != "" {
			fmt.Sscan(token, &n)
		}
		if n > 100 {
			t.Error("inventory page bound lost")
			return
		}
		archiveXML(w, fmt.Sprintf("desk-20200101T000000Z-%032x.cdesk", n), "tag")
		fmt.Fprintf(w, "<IsTruncated>true</IsTruncated><NextContinuationToken>%d</NextContinuationToken>", n+1)
	})
	d.remote.bucket = clippedInventory{b, listing}
	status := remoteRun(t, d, later, true, false)
	if len(b.data[newest.Name]) == 0 || b.deletes != 0 || b.reads != reads || status.VerifiedFile != proof.VerifiedFile || status.Count != proof.Count || !strings.Contains(status.Error, "Retention") {
		t.Fatal("clipped inventory blocked upload, published partial evidence or permitted cleanup")
	}
	j, err := d.journal()
	deskOK(t, err)
	if j.Owned[previous.Name] == "" || j.Owned[newest.Name] == "" {
		t.Fatal("upload receipts lost")
	}
	d.remote.bucket = b
	recovered := remoteRun(t, d, later, true, true)
	if recovered.VerifiedFile != newest.Name || b.deletes != 1 {
		t.Fatal("complete inventory did not resume safe retention")
	}
}

// Simulate a crash after the final uploaded file, before publishing the new
// status. The legacy ownership map must remain unchanged until that commit.
type failJournalCommit struct {
	state.Store
	id      string
	commits int
}

func (f *failJournalCommit) Update(run func(state.Tx) error) error {
	return f.Store.Update(func(tx state.Tx) error {
		original := string(tx.Get(state.Meta, f.id))
		if e := run(tx); e != nil {
			return e
		}
		if original != string(tx.Get(state.Meta, f.id)) {
			f.commits++
			return fmt.Errorf("simulated interruption")
		}
		return nil
	})
}

func TestRemoteIncrementalReceiptsSurviveInterruption(t *testing.T) {
	s, b, now := remoteFixture(t)
	d := s.Desk
	first, err := d.saveBackup(now)
	deskOK(t, err)
	remoteRun(t, d, now, true, true)
	for n := 1; n <= 3; n++ {
		_, err = d.saveBackup(now.Add(time.Duration(n) * time.Minute))
		deskOK(t, err)
	}
	writes := &failJournalCommit{Store: d.db, id: d.remote.id}
	d.db = writes
	if d.syncRemote(t.Context(), now.Add(time.Hour), true) == nil || len(b.data) != 4 || writes.commits != 1 {
		t.Fatalf("uploads = %d, full journal updates = %d, want 4 and 1", len(b.data), writes.commits)
	}
	d.db = writes.Store
	key, err := d.key()
	deskOK(t, err)
	raw, err := state.Seal(d.db, key, now)
	deskOK(t, err)
	snap, err := state.Unseal(raw, key)
	deskOK(t, err)
	if len(snap.Rows[state.Meta]) != 0 {
		t.Fatal("portable backup includes remote receipts")
	}
	fresh := deskFixture(t).Desk
	deskOK(t, fresh.enableRemote(b, d.remote.destination, 30, 7))
	deskOK(t, fresh.db.Update(func(tx state.Tx) error {
		rev, e := configDigest(tx, snap)
		if e != nil {
			return e
		}
		return mergeArchive(tx, snap, rev)
	}))
	j, err := fresh.journal()
	deskOK(t, err)
	if len(j.Owned) != 0 {
		t.Fatal("portable restore imported ownership")
	}
	deskOK(t, d.Close())
	reopened, _, err := OpenDesk(d.path, "", d.keyFile)
	deskOK(t, err)
	defer reopened.Close()
	deskOK(t, reopened.enableRemote(b, d.remote.destination, 30, 7))
	j, err = reopened.journal()
	deskOK(t, err)
	if len(j.Owned) != 4 || j.Owned[first.Name] == "" {
		t.Fatal("missing legacy or interrupted receipts")
	}
	for name := range b.data {
		if name != first.Name {
			b.data[name] = []byte("changed")
			break
		}
	}
	later := now.AddDate(0, 0, 32)
	_, err = reopened.saveBackup(later)
	deskOK(t, err)
	remoteRun(t, reopened, later, true, true)
	if b.deletes != 3 {
		t.Fatalf("deleted %d old objects, want exactly three matching receipts", b.deletes)
	}
	deskOK(t, reopened.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, reopened.remote.id+"/", func(string, []byte) error {
			return fmt.Errorf("unfolded receipt still present")
		})
	}))
}

type occupiedPrefix struct {
	*testBucket
	attempts int
}

func (b *occupiedPrefix) List(context.Context) ([]remoteObject, error) {
	return nil, errRemoteInventoryLimit
}
func (b *occupiedPrefix) Put(ctx context.Context, name string, data []byte) (string, error) {
	b.attempts++
	if b.data[name] != nil {
		return "", errRemoteExists
	}
	return b.testBucket.Put(ctx, name, data)
}
func TestRemoteS3OverflowBackfillProgress(t *testing.T) {
	s, b, now := remoteFixture(t)
	d := s.Desk
	local, err := d.saveBackup(now)
	deskOK(t, err)
	raw, err := os.ReadFile(filepath.Join(d.dir(), local.Name))
	deskOK(t, err)
	for i := 1; i <= remoteBatch; i++ {
		name := backupFilename(now.Add(time.Duration(i)*time.Second), deskID())
		deskOK(t, os.WriteFile(filepath.Join(d.dir(), name), raw, 0600))
		b.data[name] = []byte("other writer")
	}
	prefix := &occupiedPrefix{testBucket: b}
	d.remote.bucket = prefix
	for range 2 {
		prefix.attempts = 0
		remoteRun(t, d, now.Add(time.Hour), false, false)
		if prefix.attempts > remoteBatch {
			t.Fatalf("unbounded upload attempts: %d", prefix.attempts)
		}
	}
	j, err := d.journal()
	deskOK(t, err)
	if len(j.Owned) != 1 || j.Owned[local.Name] == "" || b.deletes != 0 {
		t.Fatal("conflicting names prevented older uploads or granted ownership")
	}
}
