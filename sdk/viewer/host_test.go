package viewer_test

import (
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/sdk/viewer"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func TestHostIntegration(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(pub)
	pubBytes := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	data, _ := viewer.Encode(widgets())
	sig, err := viewer.Sign(data, key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, b := range map[string][]byte{"app.json": data, "app.json.sig": []byte(sig), "trust.pem": pubBytes} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	r, err := modules.NewVerified(dir, filepath.Join(dir, "trust.pem"))
	if err != nil || !r.Enabled("lab-widgets") {
		t.Fatalf("host rejected signed draft: %v", err)
	}
}
