package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"testing"

	"clusterdesk.local/clusterdesk/internal/modules"
)

func scaffold(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lab-widgets")
	if err := run([]string{"new", path}); err != nil {
		t.Fatal(err)
	}
	return path
}
func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func saveFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestTooling(t *testing.T) {
	dir := scaffold(t)
	for _, file := range []string{"AGENTS.md", "module-v2.schema.json", "samples.json", "samples-empty.json", "samples-not-ready.json"} {
		if len(readFixture(t, filepath.Join(dir, file))) == 0 {
			t.Fatal(file)
		}
	}
	t.Chdir(dir)
	for _, args := range [][]string{{"test"}, {"compatibility"}, {"benchmark", "-iterations", "3"}} {
		save := os.Stdout
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stdout = w
		err = run(args)
		os.Stdout = save
		w.Close()
		out, _ := io.ReadAll(r)
		r.Close()
		if err != nil || !json.Valid(out) {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		var fields map[string]any
		if err = json.Unmarshal(out, &fields); err != nil {
			t.Fatal(err)
		}
		if args[0] == "benchmark" && (fields["iterations"] != float64(3) || fields["wallNs"] == nil || fields["allocatedBytes"] == nil) {
			t.Fatal(fields)
		}
		if args[0] == "compatibility" && fields["clusterAccess"] != "unknown" {
			t.Fatal(fields)
		}
	}
	for _, args := range [][]string{{"test", "one", "two"}, {"benchmark", "-iterations", "0"}, {"benchmark", "-iterations", "100001"}, {"package"}, {"verify"}} {
		if run(args) == nil {
			t.Fatal(args)
		}
	}
	saveFixture(t, "samples.json", []byte("[{}]"))
	if run([]string{"test"}) == nil {
		t.Fatal("invalid sample accepted")
	}
	if run([]string{"benchmark"}) == nil {
		t.Fatal("invalid sample benchmarked")
	}
}

func keypair(t *testing.T, dir string) (string, string) {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	b, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	secret, trusted := filepath.Join(dir, "sign.pem"), filepath.Join(dir, "trust.pem")
	saveFixture(t, secret, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: a}))
	saveFixture(t, trusted, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: b}))
	return secret, trusted
}

func TestArchiveReproducibilityAndBoundaries(t *testing.T) {
	dir := scaffold(t)
	secret, trusted := keypair(t, t.TempDir())
	out := filepath.Join(dir, "viewer.zip")
	args := []string{"package", "-key", secret, "-out", out, dir}
	saveFixture(t, filepath.Join(dir, "package", "secret"), []byte("forbidden"))
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	if run(args) == nil {
		t.Fatal("overwrote published archive")
	}
	args[4] = out + "2"
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	data := readFixture(t, out)
	if !bytes.Equal(data, readFixture(t, args[4])) || bytes.Contains(data, []byte("forbidden")) {
		t.Fatal("archive content")
	}
	pkg, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(pkg.File) != 2 {
		t.Fatal(err)
	}
	unzipped := t.TempDir()
	for _, name := range []string{"app.json", "app.json.sig"} {
		f, err := pkg.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		buf, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		saveFixture(t, filepath.Join(unzipped, name), buf)
	}
	if _, err := modules.NewVerified(unzipped, trusted); err != nil {
		t.Fatal(err)
	}
	verify := []string{"verify", "-public-key", trusted, out}
	if err := run(verify); err != nil {
		t.Fatal(err)
	}
	_, other := keypair(t, t.TempDir())
	if run([]string{"verify", "-public-key", other, out}) == nil {
		t.Fatal("wrong key trusted")
	}
	for _, bad := range [][]byte{append(data, 1), bytes.ReplaceAll(data, []byte("app.json"), []byte("../a.txt")), bytes.ReplaceAll(data, []byte("lab-widgets"), []byte("bad-widgets"))} {
		saveFixture(t, out, bad)
		if run(verify) == nil {
			t.Fatal("invalid archive trusted")
		}
	}
	saveFixture(t, secret, []byte("invalid key"))
	args[4] = out + "3"
	if run(args) == nil {
		t.Fatal("invalid key accepted")
	}
	if _, err := os.Stat(args[4]); !os.IsNotExist(err) {
		t.Fatal("partial archive created")
	}
}

func TestProjectBoundary(t *testing.T) {
	dir := scaffold(t)
	manifest := filepath.Join(dir, "package", "app.json")
	outside := filepath.Join(t.TempDir(), "external.json")
	if err := os.Rename(manifest, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, manifest); err != nil {
		t.Skip(err)
	}
	secret, _ := keypair(t, t.TempDir())
	if run([]string{"package", "-key", secret, "-out", filepath.Join(dir, "invalid.zip"), dir}) == nil {
		t.Fatal("signed an external manifest")
	}
}
