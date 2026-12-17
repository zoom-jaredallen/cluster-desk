package catalog

import (
	"clusterdesk.local/clusterdesk/api/client"
	app "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func testPreview(t *testing.T, key ed25519.PrivateKey, revision int, title string, damage bool) []byte {
	t.Helper()
	var pkg VerifiedApplication
	for name, target := range map[string]any{"template.yaml": &pkg.Template, "chart.lock.json": &pkg.Lock} {
		b, err := os.ReadFile("../../examples/marketplace/jellyfin/" + name)
		if err != nil || app.Decode(b, target) != nil {
			t.Fatal("fixture")
		}
	}
	pkg.Template.Metadata.Title = title
	pkg.Report = app.Report{Effects: app.Effects{Resources: []string{}, Elevated: []string{}, Workloads: []app.Workload{}, Ports: []app.Exposure{}}, Objects: []string{}, Installer: []app.Rule{}}
	pkg.Plan = app.Plan{Selected: map[string]string{}, Reasons: []app.Reason{}, Warnings: []app.Reason{}, Pending: []string{}, Alternatives: []app.Alternative{}, Simulation: true, Status: app.Eligible}
	data := bytesOf(pkg)
	pin := hash(data)
	rows := bytesOf([]Listing{{"jellyfin", title, []string{"Media"}, []client.ApplicationVersion{{Version: "1.0.0", Digest: pin}}}})
	root := bytesOf(ApplicationRoot{ApplicationRootVersion, "cluster-desk", "preview", revision, "1.0.0", []Shard{{hash(rows), len(rows), 1}}})
	files := map[string][]byte{blob(pin): data, blob(hash(rows)): rows}
	for name, b := range map[string][]byte{"root.json": root, "cards.json": bytesOf(Presentation{PresentationVersion, hash(root), []Card{{ID: "jellyfin", Digest: pin, Website: "https://jellyfin.org/", Description: "Stream media."}}})} {
		path := "applications/preview/" + name
		files[path] = b
		files[path+".sig"] = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, b)))
	}
	if damage {
		delete(files, blob(pin))
	}
	payload := bytesOf(previewBody{Format: previewFormat, Revision: revision, Files: files})
	return bytesOf(envelope{payload, ed25519.Sign(key, payload)})
}

func TestPreviewLastGood(t *testing.T) {
	key := authority("preview", 1).key
	path := filepath.Join(t.TempDir(), "preview.json")
	d := NewDiscovery(nil)
	feed := d.previewFeed(path, key.Public().(ed25519.PublicKey))
	valid := testPreview(t, key, 2, "Jellyfin", false)
	if err := feed.accept(t.Context(), valid); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, testPreview(t, key, 1, "Jellyfin", false), testPreview(t, key, 2, "Conflict", false), testPreview(t, key, 3, "Jellyfin", true), testPreview(t, authority("preview", 1).key, 3, "Jellyfin", false)} {
		if feed.accept(t.Context(), bad) == nil {
			t.Fatal("accepted damaged, untrusted or stale state")
		}
	}
	other := NewDiscovery(nil)
	other.previewFeed(path, key.Public().(ed25519.PublicKey))
	for _, disc := range []*Discovery{d, other} {
		s := disc.current()
		if len(s.rows) != 1 || s.rows[0].row.Title != "Jellyfin" || s.sources["preview"].root.Revision != 2 {
			t.Fatal("lost last good state")
		}
	}
}
