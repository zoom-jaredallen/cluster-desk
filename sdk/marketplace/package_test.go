package marketplace

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

func TestReferencePackages(t *testing.T) {
	b, e := os.ReadFile("../../examples/marketplace/index.json")
	if e != nil {
		t.Fatal(e)
	}
	idx, e := Parse(b)
	if e != nil || len(idx.Packages) != 3 {
		t.Fatal(e)
	}
	key, priv, _ := ed25519.GenerateKey(nil)
	other, _, _ := ed25519.GenerateKey(nil)
	sig, e := Sign(b, priv)
	if e != nil {
		t.Fatal(e)
	}
	g := Grant{"lab", "examples", base64.StdEncoding.EncodeToString(key), []string{"vm-image", "infrastructure", "application"}, 1, nil}
	old := g
	old.PublicKey = base64.StdEncoding.EncodeToString(other)
	policy := func(gs []Grant, rev ...string) *Store {
		data, _ := json.Marshal(Policy{Version, gs, rev})
		s, err := NewStore(data)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	store := policy([]Grant{old, g}, Fingerprint(other))
	if _, fp, err := store.Verify(b, sig); err != nil || fp != Fingerprint(key) {
		t.Fatal(err)
	}
	for _, s := range []*Store{nil, policy([]Grant{old}), policy([]Grant{g}, Fingerprint(key))} {
		if _, _, err := s.Verify(b, sig); err == nil {
			t.Fatal("untrusted signer")
		}
	}
	for _, mutate := range []func(*Grant){func(a *Grant) { a.MinimumRevision++ }, func(a *Grant) { a.Publisher = "wrong" }, func(a *Grant) { a.Repository = "other" }, func(a *Grant) { a.Kinds = []string{"viewer"} }} {
		changed := g
		mutate(&changed)
		if _, _, err := policy([]Grant{changed}).Verify(b, sig); err == nil {
			t.Fatal("grant bypass")
		}
	}
	if _, _, err := store.Verify(append(b, ' '), sig); err == nil {
		t.Fatal("tampering")
	}
	for _, pair := range [][2]string{{"ubuntu-server", "../bad"}, {"vm-image", "shell"}, {"https://example", "https://user:pass@example"}, {"arm64", "other"}, {"1.5.0", "01.5.0"}, {"sha256:", "md5:"}, {`"title":`, `"title":"evil","title":`}} {
		if _, err := Parse(bytes.Replace(b, []byte(pair[0]), []byte(pair[1]), 1)); err == nil {
			t.Fatal(pair)
		}
	}
	idx.Packages = append(idx.Packages, idx.Packages[0])
	if _, err := Encode(idx); err == nil {
		t.Fatal("duplicate offer")
	}
}
