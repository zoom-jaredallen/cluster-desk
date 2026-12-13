package main

import (
	"bytes"
	"go.yaml.in/yaml/v3"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPermissionsReport(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	if err := run([]string{"new", "-template", "flux-sources", dir}); err != nil {
		t.Fatal(err)
	}
	b, e := os.ReadFile(filepath.Join(dir, "permissions.yaml"))
	if e != nil {
		t.Fatal(e)
	}
	var d map[string]any
	if e := yaml.Unmarshal(b, &d); e != nil {
		t.Fatal(e)
	}
	if d["kind"] != "PackagePermissions" || len(d["host"].([]any)) != 2 || !bytes.Contains(b, []byte("gitrepositories")) || strings.Contains(string(b), "RoleBinding") {
		t.Fatal(string(b))
	}
	path := filepath.Join(dir, "package", "app.json")
	m, _ := os.ReadFile(path)
	if e := os.WriteFile(path, append(m, ' '), 0600); e != nil {
		t.Fatal(e)
	}
	if e := run([]string{"test", dir}); e == nil || !strings.Contains(e.Error(), "permissions.yaml") {
		t.Fatal("stale report not rejected", e)
	}
}
