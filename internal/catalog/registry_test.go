package catalog

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReuseVerifiedPreview(t *testing.T) {
	key := authority("preview", 1).key
	path := filepath.Join(t.TempDir(), "preview.json")
	feed := NewDiscovery(nil).previewFeed(path, key.Public().(ed25519.PublicKey))
	data := testPreview(t, key, 2, "Jellyfin", false)
	var blobs int
	read := func(_ context.Context, url, token string, limit int64) ([]byte, error) {
		switch {
		case strings.Contains(url, "/token?"):
			return []byte(`{"token":"fixture"}`), nil
		case strings.HasSuffix(url, "/manifests/preview"):
			return []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"artifactType":"application/vnd.clusterdesk.catalog.v1","layers":[{"mediaType":"application/vnd.clusterdesk.preview.v1+json","digest":%q,"size":%d}]}`, ociManifest, hash(data), len(data))), nil
		case strings.HasSuffix(url, "/blobs/"+hash(data)):
			blobs++
			return data, nil
		default:
			t.Fatal("unexpected registry call")
			return nil, ErrSource
		}
	}
	check := func(want int) {
		t.Helper()
		if err := feed.syncPreview(t.Context(), read); err != nil || blobs != want {
			t.Fatalf("blobs %d want %d, err %v", blobs, want, err)
		}
	}
	check(1)
	check(1)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check(2)
	check(2)
	if err := os.WriteFile(path, make([]byte, len(data)), 0600); err != nil {
		t.Fatal(err)
	}
	check(3)
	check(3)
	data = testPreview(t, key, 3, "Updated", false)
	check(4)
	data = testPreview(t, key, 4, "Damaged", true)
	if feed.syncPreview(t.Context(), read) == nil || feed.body.Revision != 3 {
		t.Fatal("replaced verified state")
	}
}
