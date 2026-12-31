package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Most maintenance fixtures require both jobs to succeed.
func (d *Desk) cycle(now time.Time, clean bool) error {
	return errors.Join(d.maintenanceCycle(now, clean))
}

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
	files, err := b.List(t.Context(), 0)
	if err != nil || len(files) != 10001 {
		t.Fatalf("objects = %d, err = %v", len(files), err)
	}
}

func TestRemoteS3RejectsIncompletePages(t *testing.T) {
	for _, tc := range []string{"missing marker", "repeated token", "duplicate object", "missing token"} {
		t.Run(tc, func(t *testing.T) {
			var calls atomic.Int32
			b := archivePages(t, func(w io.Writer, token string) {
				n := calls.Add(1)
				if tc != "repeated token" {
					n = 1
				}
				archiveXML(w, fmt.Sprintf("desk-20200101T000000Z-%032x.cdesk", n), "tag")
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
			if partial, err := b.List(t.Context(), 0); partial != nil || err == nil || errors.Is(err, errRemoteInventoryLimit) {
				t.Fatal("incomplete inventory accepted or reached the page limit")
			}
			if tc == "repeated token" && calls.Load() != 2 {
				t.Fatalf("repeated token took %d requests, want 2", calls.Load())
			}
		})
	}
}

type clippedInventory struct {
	*testBucket
	listing *s3ArchiveBucket
}

func (c clippedInventory) List(ctx context.Context, owned int) (remoteInventory, error) {
	return c.listing.List(ctx, owned)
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

func (b *occupiedPrefix) List(context.Context, int) (remoteInventory, error) {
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

func TestRemoteMissedScheduleAfterRestart(t *testing.T) {
	t.Setenv("CLUSTERDESK_BACKUP_ENABLED", "true")
	t.Setenv("CLUSTERDESK_BACKUP_SCHEDULE", "0 2 * * *")
	d := deskFixture(t).Desk
	now := time.Date(2026, 1, 4, 2, 0, 0, 0, time.UTC)
	due := now.Add(-48 * time.Hour)
	key := d.keyFile
	d.keyFile = ""
	if err := d.cycle(due, false); err == nil {
		t.Fatal("expected missing key to keep the backup due")
	}
	d.keyFile = key
	deskOK(t, d.cycle(now, false))
	files, err := d.files()
	deskOK(t, err)
	if len(files) != 1 || !archiveTime(files[0].Name).Equal(due) {
		t.Fatal("catch-up changed the local occurrence identity")
	}
	// Use the same clock for the filesystem as for the scheduler.
	path := filepath.Join(d.dir(), files[0].Name)
	deskOK(t, os.Chtimes(path, now, now))
	deskOK(t, d.Close())
	reopened, _, err := OpenDesk(d.path, "", key)
	deskOK(t, err)
	defer reopened.Close()
	b := &testBucket{data: map[string][]byte{}, when: now}
	deskOK(t, reopened.enableRemote(b, "test", 1, 7))
	status := remoteRun(t, reopened, now, false, true)
	if status.Count != 1 || status.VerifiedFile != files[0].Name || len(b.data[status.VerifiedFile]) == 0 {
		t.Fatal("fresh catch-up omitted from remote protection")
	}
	// A newer copy may be verified immediately. The catch-up still needs
	// its full retention window measured from the actual remote write.
	next := now.Add(time.Hour)
	newer, err := reopened.saveBackup(next)
	deskOK(t, err)
	status = remoteRun(t, reopened, next, true, true)
	if status.VerifiedFile != newer.Name || status.Count != 2 || b.deletes != 0 {
		t.Fatal("catch-up retired by occurrence date alone")
	}
	status = remoteRun(t, reopened, next.AddDate(0, 0, 1), false, true)
	if status.Count != 1 || b.deletes != 1 || len(b.data[newer.Name]) == 0 {
		t.Fatal("catch-up did not age out after both timestamps expired")
	}
}

func TestRemoteBackfillScreensExpiredArchives(t *testing.T) {
	s, b, now := remoteFixture(t)
	d := s.Desk
	expired := now.AddDate(0, 0, -31)
	touched, err := d.saveBackup(expired)
	deskOK(t, err)
	deskOK(t, os.Chtimes(filepath.Join(d.dir(), touched.Name), now, now))
	// Genuine old files should never be opened or use the backfill budget.
	for i := range remoteBatch + 1 {
		name := backupFilename(expired.Add(-time.Duration(i)*time.Second), deskID())
		path := filepath.Join(d.dir(), name)
		deskOK(t, os.WriteFile(path, []byte("expired under an old key"), 0600))
		deskOK(t, os.Chtimes(path, expired, expired))
	}
	// Neither a new mtime nor a new filename makes an old snapshot eligible.
	old, err := os.ReadFile(filepath.Join(d.dir(), touched.Name))
	deskOK(t, err)
	deskOK(t, os.WriteFile(filepath.Join(d.dir(), backupFilename(now, deskID())), old, 0600))
	status := remoteRun(t, d, now, false, true)
	if status.Count != 0 || len(b.data) != 0 {
		t.Fatal("expired snapshot was uploaded")
	}
}

func TestRemoteBackfillRejectsInvalidOccurrence(t *testing.T) {
	s, b, now := remoteFixture(t)
	d := s.Desk
	file, err := d.saveBackup(now)
	deskOK(t, err)
	bad := "desk-20260231T000000Z-" + deskID() + ".cdesk"
	deskOK(t, os.Rename(filepath.Join(d.dir(), file.Name), filepath.Join(d.dir(), bad)))
	remoteRun(t, d, now, false, true)
	if len(b.data) != 0 {
		t.Fatal("uploaded a name that cannot be indexed on the next pass")
	}
}

func TestRemoteIndexKeepsNewestTags(t *testing.T) {
	objects := make(remoteInventory)
	var j remoteJournal
	now := time.Date(2026, 1, 4, 2, 0, 0, 0, time.UTC)
	for i := range 10001 {
		name := backupFilename(now.Add(-time.Duration(i)*time.Hour), fmt.Sprintf("%032x", i))
		objects[name] = remoteObject{Tag: fmt.Sprint(i), Size: int64(i + 1)}
	}
	indexRemote(&j, objects)
	if j.Status.Count != len(objects) || len(j.Status.Backups) != 100 || len(j.Tags) != 100 {
		t.Fatal("incorrect inventory or download index size")
	}
	for i, file := range j.Status.Backups {
		at := now.Add(-time.Duration(i) * time.Hour)
		if file.Created != at.Format(time.RFC3339) || file.Bytes != i+1 || j.Tags[file.Name] != fmt.Sprint(i) {
			t.Fatalf("wrong index entry %d: %+v", i, file)
		}
	}
}

type fixedRemoteListing struct {
	*testBucket
	objects remoteInventory
}

func (b fixedRemoteListing) List(context.Context, int) (remoteInventory, error) {
	return maps.Clone(b.objects), nil
}

// Measure an unchanged inventory between scheduled verifications, excluding
// the S3 transport, database commits and fixture generation.
func BenchmarkRemoteReconcile(b *testing.B) {
	for _, count := range []int{10001, 87600} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			now := time.Date(2026, 1, 4, 2, 0, 0, 0, time.UTC)
			d := &Desk{path: filepath.Join(b.TempDir(), "desk.db"), keyFile: filepath.Join(b.TempDir(), "key")}
			if err := os.WriteFile(d.keyFile, []byte(strings.Repeat("A", 43)+"="), 0600); err != nil {
				b.Fatal(err)
			}
			listing := fixedRemoteListing{objects: make(remoteInventory, count)}
			j := remoteJournal{Owned: make(map[string]string, count), VerifiedTag: "etag"}
			for i := range count {
				at := now.Add(-time.Duration(i) * time.Hour)
				name := backupFilename(at, fmt.Sprintf("%032x", i))
				listing.objects[name] = remoteObject{Tag: "etag", Modified: at, Size: 512}
				j.Owned[name] = "etag"
			}
			d.remote = &remoteStore{bucket: listing}
			j.Status.Policy.RetentionDays = 3650
			j.Status.Policy.VerifyDays = 7
			j.Status.VerifiedFile = backupFilename(now, fmt.Sprintf("%032x", 0))
			j.Status.VerifiedAt = now.Format(time.RFC3339)
			j.Status.NextVerification = now.AddDate(0, 0, 7).Format(time.RFC3339)
			b.ReportAllocs()
			for b.Loop() {
				if err := d.reconcileRemote(b.Context(), &j, now, false); err != nil {
					b.Fatal(err)
				}
				if j.Status.Count != count || len(j.Status.Backups) != 100 || j.Status.Backups[0].Name != j.Status.VerifiedFile {
					b.Fatal("incomplete or unsorted inventory")
				}
			}
		})
	}
}

func TestMaintenancePrunesDuringBackupFailure(t *testing.T) {
	t.Setenv("CLUSTERDESK_BACKUP_ENABLED", "true")
	t.Setenv("CLUSTERDESK_BACKUP_SCHEDULE", "0 * * * *")
	synctest.Test(t, func(t *testing.T) {
		d := deskFixture(t).Desk
		old := time.Now().AddDate(-2, 0, 0)
		previous, err := d.saveBackup(old)
		deskOK(t, err)
		path := filepath.Join(d.dir(), previous.Name)
		deskOK(t, os.Chtimes(path, old, old))
		d.keyFile = ""
		deskOK(t, d.db.Update(func(tx state.Tx) error {
			return putRecord(tx, state.Activity, "expired", ActivityEntry{Time: old})
		}))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go d.maintain(ctx)
		synctest.Wait()
		time.Sleep(10 * time.Minute)
		cancel()
		synctest.Wait()
		deskOK(t, d.db.View(func(tx state.Tx) error {
			if tx.Get(state.Meta, "error") == nil || tx.Get(state.Meta, "next") == nil {
				t.Fatal("lost failed schedule or retry")
			}
			if tx.Get(state.Activity, "expired") != nil {
				t.Error("failed schedule prevented history cleanup across retries")
			}
			return nil
		}))
		if _, err := os.Stat(path); err != nil {
			t.Fatal("lost previous copy while recovery key was unavailable")
		}
	})
}

func TestRemoteS3RejectsMissingOrForeignKeys(t *testing.T) {
	const prior = "desk-20200101T000000Z-00000000000000000000000000000001.cdesk"
	lastObject := func(key string) string {
		return "<Contents>" + key + "<Size>8</Size><ETag>other</ETag></Contents><IsTruncated>false</IsTruncated>"
	}
	for tc, lastPage := range map[string]string{
		"missing key":        lastObject(""),
		"empty key":          lastObject("<Key/>"),
		"foreign key":        lastObject("<Key>other/desk-a</Key>"),
		"foreign prefix":     lastObject("<Key>lab/unrelated</Key>"),
		"replaced duplicate": lastObject("<Key>lab/" + prior + "</Key>"),
		"repeated token":     "<IsTruncated>true</IsTruncated><NextContinuationToken>more</NextContinuationToken>",
		"wrong count":        "<KeyCount>1</KeyCount><IsTruncated>false</IsTruncated>",
		"interrupted XML":    "<Contents>",
	} {
		t.Run(tc, func(t *testing.T) {
			s, b, now := remoteFixture(t)
			d := s.Desk
			first, err := d.saveBackup(now)
			deskOK(t, err)
			previous := remoteRun(t, d, now, false, true)
			listing := archivePages(t, func(w io.Writer, token string) {
				if token == "" {
					archiveXML(w, prior, "tag")
					io.WriteString(w, "<IsTruncated>true</IsTruncated><NextContinuationToken>more</NextContinuationToken>")
					return
				}
				io.WriteString(w, lastPage)
			})
			d.remote.bucket = clippedInventory{b, listing}
			status := remoteRun(t, d, now.AddDate(0, 0, 32), false, false)
			j, err := d.journal()
			deskOK(t, err)
			if status.CheckedAt != previous.CheckedAt || j.Owned[first.Name] == "" || b.deletes != 0 || b.reads != 1 {
				t.Fatal("incomplete listing changed ownership, inventory or recovery evidence")
			}
		})
	}
}

// Cancellation can race the last successful SDK response. With no remaining
// local files the backfill loop cannot be relied on to notice it.
type canceledListing struct {
	*testBucket
	cancel context.CancelFunc
}

func (b canceledListing) List(context.Context, int) (remoteInventory, error) {
	b.cancel()
	return remoteInventory{}, nil
}

func TestRemoteCanceledInventoryPreservesOwnership(t *testing.T) {
	s, b, now := remoteFixture(t)
	d := s.Desk
	first, err := d.saveBackup(now)
	deskOK(t, err)
	proof := remoteRun(t, d, now, true, true)
	deskOK(t, os.Remove(filepath.Join(d.dir(), first.Name)))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d.remote.bucket = canceledListing{b, cancel}
	if err := d.syncRemote(ctx, now.AddDate(0, 0, 32), false); err == nil {
		t.Error("accepted a canceled inventory")
	}
	j, err := d.journal()
	deskOK(t, err)
	if j.Status.CheckedAt != proof.CheckedAt || j.Status.Count != proof.Count || j.Owned[first.Name] != deskDigest(b.data[first.Name]) || b.deletes != 0 || b.reads != 1 {
		t.Fatal("canceled inventory changed ownership, status or recovery evidence")
	}
}

// Ignore impossible dates only once all pages have passed duplicate checks.
func TestRemoteS3InvalidDateStillParticipatesInDuplicateCheck(t *testing.T) {
	const invalid = "desk-20230230T000000Z-00000000000000000000000000000001.cdesk"
	archive := archivePages(t, func(w io.Writer, token string) {
		archiveXML(w, invalid, "tag")
		if token == "" {
			io.WriteString(w, "<IsTruncated>true</IsTruncated><NextContinuationToken>more</NextContinuationToken>")
			return
		}
		io.WriteString(w, "<IsTruncated>false</IsTruncated>")
	})
	if objects, _, err := readRemoteInventory(t.Context(), archive, 1); err == nil || objects != nil {
		t.Fatal("discarded a duplicate key before checking the complete listing")
	}
}
