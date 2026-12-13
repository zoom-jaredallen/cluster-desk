package modules

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/sdk/marketplace"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestScopedTrust(t *testing.T) {
	tmp := t.TempDir()
	file := func(n string, b []byte) string {
		p := filepath.Join(tmp, n)
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	pub, k, _ := ed25519.GenerateKey(nil)
	policy := marketplace.Policy{APIVersion: marketplace.Version, Grants: []marketplace.Grant{{Publisher: "lab", Repository: "examples", MinimumRevision: 1, Kinds: []string{"viewer", "infrastructure", "application", "vm-image"}, Viewers: []string{"flux-sources"}, PublicKey: base64.StdEncoding.EncodeToString(pub)}}}
	load := func() *Registry {
		b, _ := json.Marshal(policy)
		r, e := NewWithPublishers("", "../catalog/viewers/public.pem", file("policy", b), tmp)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	index, _ := os.ReadFile("../../examples/marketplace/index.json")
	sig, e := marketplace.Sign(index, k)
	if e != nil {
		t.Fatal(e)
	}
	file("examples.json", index)
	file("examples.json.sig", []byte(sig))
	r := load()
	inv := r.Extensions(true)
	if len(inv.Packages) != 3 || len(inv.Publishers) != 1 || len(r.Extensions(false).Packages) > 0 {
		t.Fatal("wrong package visibility", inv.RegistryError)
	}
	b, _ := os.ReadFile("../catalog/viewers/flux-sources-1.1.0.json")
	original, _ := os.ReadFile("../catalog/viewers/flux-sources-1.1.0.json.sig")
	if _, e := r.parse(b, string(original)); e == nil {
		t.Fatal("default key bypass")
	}
	req := client.ExtensionRequest{Action: "review", Manifest: string(b), Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(k, b)), Revision: inv.Revision}
	if _, e := r.parse(b, req.Signature); e != nil {
		t.Fatal(e)
	}
	if plan, e := r.Review(req); e != nil || plan.Signer != Fingerprint(pub) {
		t.Fatal("review", e)
	}
	policy.Revoked = []string{Fingerprint(pub)}
	r = load()
	if _, e := r.parse(b, req.Signature); e == nil {
		t.Fatal("revoked")
	}
	if _, e := r.parse(b, string(original)); e == nil {
		t.Fatal("fallback")
	}
	if r.Extensions(true).Revision == inv.Revision || r.registryError == "" || len(r.packages) != 0 {
		t.Fatal("revocation not applied")
	}
}
