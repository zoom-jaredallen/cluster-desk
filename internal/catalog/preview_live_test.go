package catalog

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

func TestPreviewPublic(t *testing.T) {
	if os.Getenv("CLUSTERDESK_TEST_PUBLIC_PREVIEW") != "1" {
		t.Skip("opt-in live public registry verification")
	}
	data, err := fetchPreview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(previewPublic))
	d := NewDiscovery(nil)
	feed := d.previewFeed("", pub)
	if err = feed.accept(t.Context(), data); err != nil {
		t.Fatal(err)
	}
	t.Log("verified", hash(data))
	for _, r := range d.current().rows {
		if r.row.Id == "plex" && r.row.Blocked == "" {
			t.Fatal("Plex must remain pending")
		}
	}
}
