package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotSources(t *testing.T) {
	d := t.TempDir()
	b, e := os.ReadFile("../../examples/marketplace/index.json")
	if e != nil {
		t.Fatal(e)
	}
	id := fmt.Sprintf("%x", sha256.Sum256(b))
	dir := filepath.Join(d, "blobs", "sha256")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	for _, file := range []string{filepath.Join(dir, id), filepath.Join(d, "index.json")} {
		if e := os.WriteFile(file, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	git := func(args ...string) string {
		c := exec.Command("git", args...)
		c.Dir = d
		v, e := c.CombinedOutput()
		if e != nil {
			t.Fatal(string(v))
		}
		return strings.TrimSpace(string(v))
	}
	git("init", "-q")
	git("add", "index.json")
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
	for src, pin := range map[string]string{"git": git("rev-parse", "HEAD"), "oci": "sha256:" + id} {
		if v, e := snapshot(src, d, pin); e != nil || !bytes.Equal(v, b) {
			t.Fatal(src, e)
		}
		if _, e := snapshot(src, d, "latest"); e == nil {
			t.Fatal("accepted mutable reference")
		}
	}
}
