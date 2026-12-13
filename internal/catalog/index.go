package catalog

import (
	"crypto/ed25519"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
)

//go:embed curated/*
var bundled embed.FS

type Image struct {
	Repository    string   `json:"repository"`
	Digest        string   `json:"digest"`
	Architectures []string `json:"architectures"`
}
type Index struct {
	SchemaVersion int     `json:"schemaVersion"`
	Published     string  `json:"published"`
	Entries       []Entry `json:"entries"`
	inventory     []Entry
	manifest      string
	values        []byte
}

func hash(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
func readLimited(fsys fs.FS, name string, max int64) ([]byte, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if int64(len(data)) > max {
		return nil, errors.New("catalog file exceeds size limit")
	}
	return data, err
}
func verifiedIndex(fsys fs.FS, key ed25519.PublicKey) (*Index, error) {
	data, err := readLimited(fsys, "index.json", 128<<10)
	if err != nil {
		return nil, err
	}
	signature, err := readLimited(fsys, "index.sig", 256)
	if err != nil {
		return nil, err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature)))
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, data, sig) {
		return nil, errors.New("invalid catalog signature")
	}
	var index Index
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, err
	}
	if index.SchemaVersion != 1 || len(index.Entries) > 256 {
		return nil, errors.New("unsupported curated catalog")
	}
	// The release inventory may grow independently of the two privileged
	// controller adapters. Never dispatch an unknown entry to an installer.
	index.inventory = index.Entries
	entries := map[string]Entry{}
	for _, entry := range index.inventory {
		if entry.ID == "" || entries[entry.ID].ID != "" {
			return nil, errors.New("invalid curated identity")
		}
		entries[entry.ID] = entry
	}
	index.Entries = nil
	for _, id := range []string{"cert-manager", "flux"} {
		entry, ok := entries[id]
		if !ok {
			return nil, errors.New("missing controller adapter input")
		}
		index.Entries = append(index.Entries, entry)
	}
	manifest, err := readLimited(fsys, "cert-manager.yaml", 64<<10)
	if err != nil {
		return nil, err
	}
	values, err := readLimited(fsys, "values.json", 64<<10)
	if err != nil {
		return nil, err
	}
	if hash(manifest) != index.Entries[0].ManifestDigest || hash(values) != index.Entries[0].ValuesHash {
		return nil, errors.New("curated plan digest mismatch")
	}
	index.manifest = string(manifest)
	index.values = values
	return &index, nil
}

var currentIndex = sync.OnceValues(func() (*Index, error) {
	fsys, err := fs.Sub(bundled, "curated")
	if err != nil {
		return nil, err
	}
	keyData, err := fs.ReadFile(fsys, "public.key")
	if err != nil {
		return nil, err
	}
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(keyData)))
	if err != nil {
		return nil, err
	}
	if dir := os.Getenv("CLUSTERDESK_CATALOG_DIR"); dir != "" {
		fsys = os.DirFS(dir)
	}
	return verifiedIndex(fsys, key)
})
