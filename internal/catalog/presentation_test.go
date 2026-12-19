package catalog

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"image"
	"image/png"
	"testing"
	"testing/fstest"

	"clusterdesk.local/clusterdesk/api/client"
)

func TestSignedPresentation(t *testing.T) {
	src := authority("lab", 1)
	fs := fstest.MapFS{}
	root := src.write(fs, 1, nil)
	d := NewDiscovery(nil)
	refresh := func() {
		t.Helper()
		if err := d.Refresh(t.Context(), fs, grants(src)); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	icon := hash(data.Bytes())
	fs[blob(icon)] = &fstest.MapFile{Data: data.Bytes()}
	row := d.current().rows[0].row
	card := Card{ID: row.Id, Digest: row.Digest, Description: "Explore local models.", Website: "https://example.org/", Tags: []string{"AI"}, IconDigest: icon}
	path := "applications/lab/cards.json"
	publish := func() {
		b := bytesOf(Presentation{APIVersion: PresentationVersion, RootDigest: hash(bytesOf(root)), Cards: []Card{card}})
		fs[path] = &fstest.MapFile{Data: b}
		fs[path+".sig"] = &fstest.MapFile{Data: []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(src.key, b)))}
		refresh()
	}
	publish()
	q := ApplicationQuery{Category: "AI", Text: "models"}
	page, err := d.Search(t.Context(), q)
	if err != nil || len(page.Items) != 1 || page.Items[0].Website != card.Website || page.Items[0].Installable {
		t.Fatalf("projection: %+v %v", page, err)
	}
	if _, err := d.Icon(icon); err != nil {
		t.Fatal(err)
	}
	pin := client.ApplicationPin{Publisher: row.Publisher, Repository: row.Repository, Id: row.Id, Version: row.Version, Digest: row.Digest}
	items := []client.ApplicationOperation{{Package: pin}, {Package: pin}}
	items[1].Package.Digest = hash([]byte("unrelated"))
	d.PresentInstallations(items)
	if items[0].IconDigest != icon || items[0].Title != row.Title || items[1].Title != "" || items[1].IconDigest != "" {
		t.Fatal("incorrect installation branding")
	}
	fs[blob(icon)].Data = []byte("tampered")
	if _, err := d.Icon(icon); err == nil {
		t.Fatal("modified bytes")
	}
	fs[path+".sig"].Data = []byte("bad")
	refresh()
	if _, err := d.Icon(icon); err == nil || d.current().rows[0].row.Description != "" {
		t.Fatal("untrusted card retained")
	}
	card.Website = "https://user@example.org"
	publish()
	if d.current().rows[0].row.Website != "" {
		t.Fatal("unsafe link")
	}
	card.Website = "https://example.org/"
	card.Digest = hash([]byte("wrong package"))
	publish()
	if d.current().rows[0].row.Description != "" {
		t.Fatal("cross-package presentation")
	}
}
