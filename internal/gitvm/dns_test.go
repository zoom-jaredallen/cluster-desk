package gitvm

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	seal "github.com/bitnami/sealed-secrets/pkg/crypto"
	"math/big"
	"strings"
	"testing"
	"time"
)

func TestDNSFileLifecycle(t *testing.T) {
	const root = "apps"
	const file = "apps/cd-dns-test.yaml"
	const index = "apps/kustomization.yaml"
	const initial = "# keep\nresources:\n  - base.yaml\n"
	files := map[string]string{index: initial}
	read := func(p string) (string, error) {
		v, ok := files[p]
		if !ok {
			return "", errMissing
		}
		return v, nil
	}
	plan := func(hash string, remove bool, success bool) []Change {
		t.Helper()
		changes, _, e := DNSFile(read, root, "cd-dns-test", hash, remove)
		if (e == nil) != success {
			t.Fatalf("unexpected decision %v", e)
		}
		return changes
	}
	for _, unsafe := range []string{"namespace: other", "patches: []", "commonLabels: {}", "resources: []", "namePrefix: x-"} {
		files[index] = initial + unsafe + "\n"
		plan("", false, false)
	}
	files[index] = initial
	changes := plan("", false, true)
	files[index] = changes[1].Content
	files[file] = "managed"
	plan("", false, false)
	plan(DNSHash("drift"), true, false)
	if len(plan(DNSHash("managed"), false, true)) != 1 {
		t.Fatal("unexpected root edit")
	}
	if plan(DNSHash("managed"), true, true)[1].Content != initial {
		t.Fatal("unrelated content changed")
	}
	files[index] += "  - cd-dns-test.yaml\n"
	plan(DNSHash("managed"), true, false)
}
func TestDNSSealStrictScope(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, e := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	const marker = "test-only-key"
	raw, e := SealDNS(cert, "cd-dns-home", "provider", map[string][]byte{"UNIFI_API_KEY": []byte(marker)})
	if e != nil || strings.Contains(string(raw), marker) {
		t.Fatal("unsafe ciphertext")
	}
	var doc struct {
		Spec struct{ EncryptedData map[string]string }
	}
	if json.Unmarshal(raw, &doc) != nil {
		t.Fatal("invalid JSON")
	}
	ciphertext, e := base64.StdEncoding.DecodeString(doc.Spec.EncryptedData["UNIFI_API_KEY"])
	if e != nil {
		t.Fatal(e)
	}
	for _, scope := range []string{"cd-dns-home/provider", "cd-dns-other/provider", "cd-dns-home/provider-2"} {
		plain, e := seal.HybridDecrypt(rand.Reader, map[string]*rsa.PrivateKey{"test": key}, ciphertext, []byte(scope))
		if (e == nil && string(plain) == marker) != (scope == "cd-dns-home/provider") {
			t.Fatal("wrong encryption scope")
		}
	}
}
