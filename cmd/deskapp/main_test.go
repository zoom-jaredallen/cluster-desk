package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"clusterdesk.local/clusterdesk/internal/modules"
)

func TestStarterRoundTrip(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	public := filepath.Join(dir, "public.pem")
	write := func(file string, data []byte) {
		t.Helper()
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(public, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	for _, template := range []string{"flux-sources", "cert-manager", "custom"} {
		dst := filepath.Join(dir, template)
		args := []string{"new", "-template", template, "-name", "lab-" + template, dst}
		if err := run(args); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dst, "package", "app.json")
		if err := run([]string{"check", file}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		samples, err := os.ReadFile(filepath.Join(dst, "samples.json"))
		if err != nil {
			t.Fatal(err)
		}
		preview, err := modules.PreviewDraft(data, samples)
		if err != nil || len(preview.Items) != len(templates[template]) {
			t.Fatal("starter examples do not match", err)
		}
		write(file+".sig", []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, data))))
		registry, err := modules.NewVerified(filepath.Dir(file), public)
		if err != nil || len(registry.InventoryResources("lab-"+template)) == 0 {
			t.Fatal("not installable", err)
		}
		write(file, append(data, ' '))
		if _, err := modules.NewVerified(filepath.Dir(file), public); err == nil {
			t.Fatal("tampered bytes accepted")
		}
		if err := run(args); err == nil {
			t.Fatal("existing directory overwritten")
		}
		write(file, bytes.Replace(data, []byte(`"resources":`), []byte(`"chart":"untrusted","resources":`), 1))
		if err := run([]string{"check", file}); err == nil {
			t.Fatal("publisher-selected chart accepted")
		}
	}
	for _, name := range []string{"../escape", "certificates", "marketplace", "bad name"} {
		if err := run([]string{"new", "-name", name, filepath.Join(dir, "invalid")}); err == nil {
			t.Fatal("invalid name accepted", name)
		}
	}
}
