package app

import (
	"bytes"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
)

// Each pass starts with the same S3 inventory, missing one freshly sealed
// local archive. Include SDK signing and XML decoding, the conditional upload,
// receipt commit, test restore and final bbolt journal commit in the timing.
func remoteSyncFixture(t testing.TB, count int) (run func(), check func(int)) {
	t.Helper()
	d := deskFixture(t).Desk
	now := time.Date(2026, 1, 4, 2, 0, 0, 0, time.UTC)
	file, err := d.saveBackup(now)
	deskOK(t, err)
	raw, err := os.ReadFile(filepath.Join(d.dir(), file.Name))
	deskOK(t, err)
	path := "/backup/lab/" + file.Name
	tag := `"` + deskDigest(raw)[:32] + `"`

	// Seed an hourly history. Pre-render responses so benchmark allocations
	// exclude XML fixture generation and include the loopback server's I/O.
	owned := make(map[string]string, count)
	pages := make(map[string][]byte)
	token := ""
	for start := 0; start < count; start += 1000 {
		end := min(start+1000, count)
		var xml bytes.Buffer
		fmt.Fprintf(&xml, "<ListBucketResult><KeyCount>%d</KeyCount><IsTruncated>%t</IsTruncated>", end-start, end < count)
		for i := start; i < end; i++ {
			at := now.Add(-time.Duration(count-i) * time.Hour)
			name := backupFilename(at, fmt.Sprintf("%032x", i))
			owned[name] = fmt.Sprintf(`"%032x"`, i)
			fmt.Fprintf(&xml, "<Contents><Key>lab/%s</Key><Size>512</Size><ETag>%s</ETag><LastModified>%s</LastModified></Contents>", name, owned[name], at.Format(time.RFC3339))
		}
		if end < count {
			fmt.Fprintf(&xml, "<NextContinuationToken>%d</NextContinuationToken>", end)
		}
		xml.WriteString("</ListBucketResult>")
		pages[token] = xml.Bytes()
		token = strconv.Itoa(end)
	}

	var lists, uploads, downloads atomic.Int64
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.Method == http.MethodGet && q.Get("list-type") == "2":
			page := pages[q.Get("continuation-token")]
			if page == nil || q.Get("prefix") != "lab/desk-" || q.Get("max-keys") != "1000" {
				t.Error("unexpected S3 inventory request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			lists.Add(1)
			w.Header().Set("Content-Type", "application/xml")
			w.Write(page)
		case r.Method == http.MethodPut && r.URL.Path == path && r.Header.Get("If-None-Match") == "*":
			data, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Equal(data, raw) {
				t.Error("uploaded archive differs from local ciphertext")
			}
			uploads.Add(1)
			w.Header().Set("ETag", tag)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == path && r.Header.Get("If-Match") == tag:
			downloads.Add(1)
			// The temporary receipt must already be durable before verification.
			if err := d.db.View(func(tx state.Tx) error {
				if string(tx.Get(state.Meta, d.remote.id+"/receipt/"+file.Name)) != tag {
					t.Error("missing upload receipt before verification")
				}
				return nil
			}); err != nil {
				t.Error(err)
			}
			w.Header().Set("ETag", tag)
			w.Write(raw)
		default:
			t.Errorf("unexpected S3 operation %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	deskOK(t, os.WriteFile(filepath.Join(dir, "ca.crt"), ca, 0600))
	for _, name := range []string{"accessKeyId", "secretAccessKey"} {
		deskOK(t, os.WriteFile(filepath.Join(dir, name), []byte("loopback-fixture"), 0600))
	}
	bucket, err := newArchiveBucket(server.URL, "us-east-1", "backup", "lab", dir, true)
	deskOK(t, err)
	deskOK(t, d.enableRemote(bucket, bucket.destination(), 3650, 7))
	j, err := d.journal()
	deskOK(t, err)
	j.Owned = owned
	deskOK(t, d.writeJournal(j))

	run = func() {
		deskOK(t, d.syncRemote(t.Context(), now, true))
	}
	check = func(n int) {
		if lists.Load() != int64(n*len(pages)) || uploads.Load() != int64(n) || downloads.Load() != int64(n) {
			t.Fatalf("unexpected requests over %d passes: %d lists, %d uploads, %d downloads", n, lists.Load(), uploads.Load(), downloads.Load())
		}
		saved, err := d.journal()
		deskOK(t, err)
		if len(saved.receipts) != 0 || saved.Owned[file.Name] != tag || len(saved.Owned) != count+1 {
			t.Fatal("journal commit did not fold and preserve upload receipts")
		}
		if saved.Status.Count != count+1 || len(saved.Tags) != 100 || len(saved.Status.Backups) != 100 ||
			saved.Status.Backups[0].Name != file.Name || saved.Status.VerifiedFile != file.Name || saved.VerifiedTag != tag {
			t.Fatal("incomplete inventory or missing recovery proof")
		}
	}
	return run, check
}

func TestRemoteS3SyncCommit(t *testing.T) {
	run, check := remoteSyncFixture(t, 1001)
	run()
	check(1)
}

func BenchmarkRemoteS3Sync(b *testing.B) {
	for _, count := range []int{10001, 87600} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			run, check := remoteSyncFixture(b, count)
			b.ReportAllocs()
			for b.Loop() {
				run()
			}
			check(b.N)
		})
	}
}
