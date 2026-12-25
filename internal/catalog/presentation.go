package catalog

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"strings"
	"sync"

	app "clusterdesk.local/clusterdesk/sdk/marketplace/application"
)

// Presentation is optional publisher-signed display data. The root digest
// binds publisher and repository. Each card pins a single offered package.
// No field grants permission to install or alters the package's chart inputs.
const PresentationVersion = "marketplace.clusterdesk.local/presentation/v1alpha1"

type Presentation struct {
	APIVersion string `json:"apiVersion"`
	RootDigest string `json:"rootDigest"`
	Cards      []Card `json:"cards"`
}
type Card struct {
	ID          string   `json:"id"`
	Digest      string   `json:"digest"`
	Website     string   `json:"website"`
	Description string   `json:"description"`
	Tags        []string `json:"tags,omitempty"`
	IconDigest  string   `json:"iconDigest,omitempty"`
	Blocked     string   `json:"blocked,omitempty"`
}

func validText(v string, max int) bool {
	return len(v) <= max && v != "" && strings.TrimSpace(v) == v && !strings.ContainsAny(v, "\r\n\t")
}

// Ignore absent, withdrawn or invalid branding without losing the catalog.
func presentation(files fs.FS, repo, root string, key ed25519.PublicKey) (map[string]Card, string) {
	path := "applications/" + repo + "/cards.json"
	raw, e := readLimited(files, path, 2<<20)
	if e != nil {
		return nil, ""
	}
	sig, e := readLimited(files, path+".sig", 256)
	if e != nil {
		return nil, ""
	}
	signature, e := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(string(sig)))
	if e != nil || !ed25519.Verify(key, raw, signature) {
		return nil, ""
	}
	var p Presentation
	if parseDiscovery(raw, &p) != nil || p.APIVersion != PresentationVersion || p.RootDigest != root || len(p.Cards) > 4096 {
		return nil, ""
	}
	cards := make(map[string]Card, len(p.Cards))
	for _, c := range p.Cards {
		if !appID.MatchString(c.ID) || !sumID.MatchString(c.Digest) || cards[c.ID].ID != "" || !app.ValidWebsite(c.Website) || !validText(c.Description, 320) || c.Blocked != "" && !validText(c.Blocked, 128) || len(c.Tags) > 6 {
			return nil, ""
		}
		for _, tag := range c.Tags {
			if !validText(tag, 48) {
				return nil, ""
			}
		}
		if !sumID.MatchString(c.IconDigest) {
			c.IconDigest = ""
		}
		cards[c.ID] = c
	}
	return cards, hash(raw)
}

// iconValidation is scoped to one signed digest in one catalog snapshot.
// Only the decode verdict survives. The backing file can change between reads.
type iconValidation struct {
	once  sync.Once
	valid bool
}

// Icon only serves referenced, bounded local raster blobs. Never fetch URLs
// or expose arbitrary package blobs through the media endpoint.
func (d *Discovery) Icon(digest string) ([]byte, error) {
	state := d.current()
	check := state.icons[digest]
	if check == nil || !sumID.MatchString(digest) {
		return nil, ErrDetail
	}
	data, err := readLimited(state.files, blob(digest), 64<<10)
	if err != nil || hash(data) != digest {
		return nil, ErrDetail
	}
	check.once.Do(func() { check.valid = validRaster(data) })
	if !check.valid {
		return nil, ErrDetail
	}
	return data, nil
}

func validRaster(data []byte) bool {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "png" && format != "jpeg" || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 512 || cfg.Height > 512 || bytes.Contains(data, []byte("acTL")) {
		return false
	}
	_, _, err = image.Decode(bytes.NewReader(data))
	return err == nil
}
