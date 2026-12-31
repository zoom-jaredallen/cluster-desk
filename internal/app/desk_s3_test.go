package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestS3DestinationValidation(t *testing.T) {
	for _, endpoint := range []string{"http://host", "https://user:password@host", "https://host/path", "https://host?secret=x", "https://host/#fragment", "https://host:0"} {
		if _, e := newArchiveBucket(endpoint, "us-east-1", "archive", "lab", "/tmp", false); e == nil {
			t.Errorf("accepted %q", endpoint)
		}
	}
	for _, prefix := range []string{"", "/", "../outside", "lab//a", "lab/../a", "lab%2f.."} {
		if _, e := newArchiveBucket("https://host", "us-east-1", "archive", prefix, "/tmp", false); e == nil {
			t.Errorf("accepted %q", prefix)
		}
	}
}

// Run only with an isolated, loopback MinIO server. Each run owns a new bucket.
func TestMinIORecovery(t *testing.T) {
	endpoint := os.Getenv("DESK_TEST_MINIO")
	if endpoint == "" {
		t.Skip("set DESK_TEST_MINIO and DESK_TEST_MINIO_KEYS for disposable TLS MinIO")
	}
	b, e := newArchiveBucket(endpoint, "us-east-1", "desk-"+deskID(), "lab/backups", os.Getenv("DESK_TEST_MINIO_KEYS"), true)
	deskOK(t, e)
	if b.endpoint.Hostname() != "127.0.0.1" {
		t.Fatal("requires isolated loopback MinIO")
	}
	ctx := context.Background()
	_, e = b.api.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(b.bucket)})
	deskOK(t, e)
	s := deskFixture(t)
	d := s.Desk
	deskOK(t, d.enableRemote(b, b.destination(), 30, 7))
	now := time.Now().UTC().Truncate(time.Second)
	first, e := d.saveBackup(now)
	deskOK(t, e)
	st := remoteRun(t, d, now, false, true)
	if st.VerifiedFile != first.Name {
		t.Fatal("missing restore proof")
	}
	raw, e := os.ReadFile(filepath.Join(d.dir(), first.Name))
	deskOK(t, e)
	if _, e = b.Put(ctx, first.Name, []byte("overwrite")); e == nil {
		t.Fatal("overwrite allowed")
	}
	if e = b.Delete(ctx, first.Name, "wrong-tag"); e == nil {
		t.Fatal("stale delete")
	}
	found, e := b.List(ctx, 0)
	deskOK(t, e)
	if len(found) != 1 {
		t.Fatal("wrong object count")
	}
	got, e := b.Get(ctx, first.Name, found[first.Name].Tag)
	deskOK(t, e)
	if !bytes.Equal(raw, got) {
		t.Fatal("remote bytes differ")
	}
	later := now.Add(31 * 24 * time.Hour)
	second, e := d.saveBackup(later)
	deskOK(t, e)
	st = remoteRun(t, d, later, false, true)
	found, e = b.List(ctx, 0)
	deskOK(t, e)
	if len(found) != 1 || found[second.Name].Tag == "" || st.VerifiedFile != second.Name {
		t.Fatal("remote retention or periodic restore failed")
	}
	fresh := deskFixture(t)
	deskOK(t, fresh.Desk.enableRemote(b, b.destination(), 30, 7))
	st = remoteRun(t, fresh.Desk, later, true, true)
	if st.VerifiedFile != second.Name {
		t.Fatal("fresh recovery discovery failed")
	}
	t.Log("TLS upload, overwrite and stale delete protection, download, scheduled recovery, retention and fresh installation passed")
}
