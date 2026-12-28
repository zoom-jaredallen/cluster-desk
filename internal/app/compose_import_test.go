package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposeBoundary(t *testing.T) {
	t.Setenv("STACK_SENTINEL", "private-environment-value")
	for name, input := range map[string]string{
		"duplicate": "services: {web: {image: test:v1, image: test:v2}}",
		"alias":     "services: {web: &self {depends_on: [*self]}}",
		"tag":       "services: {web: {image: !private tag}}",
		"multiple":  "services: {web: {image: test:v1}}\n---\nservices: {other: {image: test:v2}}",
		"oversize":  strings.Repeat("x", 256<<10+1),
		"nesting":   "services: " + strings.Repeat("[", 100) + "x" + strings.Repeat("]", 100),
	} {
		t.Run("M7-F17-A/"+name, func(t *testing.T) {
			if _, _, err := parseStack([]byte(input)); err == nil {
				t.Fatal("unsafe input accepted")
			}
		})
	}
	t.Run("M7-F17-A/offline", func(t *testing.T) {
		include := filepath.Join(t.TempDir(), "private.yaml")
		if err := os.WriteFile(include, []byte("services: {private-sentinel: {image: hidden:1}}"), 0600); err != nil {
			t.Fatal(err)
		}
		d, findings, err := parseStack([]byte(`name: fieldnotes
include: ` + include + `
services:
  web:
    image: web:2.3.4
    ports: ["8080:80"]
    depends_on: [db]
  db:
    image: db:16.4.1
    environment:
      PASSWORD: ${STACK_SENTINEL}
    volumes: ["./data:/data"]
    privileged: true
`))
		if err != nil || len(d.Components) != 2 || d.Name != "fieldnotes" {
			t.Fatalf("expected a repairable draft: components=%d findings=%d error=%v", len(d.Components), len(findings), err)
		}
		b, err := json.Marshal([]any{d, findings})
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"private-environment", "STACK_SENTINEL", include, "private-sentinel", "hidden:1", "./data"} {
			if strings.Contains(string(b), forbidden) {
				t.Fatalf("import disclosed input content: %q", forbidden)
			}
		}
		if len(findings) < 5 {
			t.Fatalf("expected source findings, got %+v", findings)
		}
		for _, f := range findings {
			if f.Line < 1 || f.Field == "" || f.Resolution == "" {
				t.Fatalf("missing finding location or remedy: %+v", f)
			}
		}
		wantBlocks := map[string]int{"include": 2, "services.db.environment": 11, "services.db.volumes": 12, "services.db.privileged": 13}
		for _, f := range findings {
			if line, ok := wantBlocks[f.Field]; ok && f.Line == line && f.Blocking {
				delete(wantBlocks, f.Field)
			}
		}
		if len(wantBlocks) != 0 {
			t.Fatalf("missing blocking lines: %v; got %+v", wantBlocks, findings)
		}
	})
}

func FuzzComposeBoundary(f *testing.F) {
	f.Add([]byte("services: {web: {image: test:v1}}"))
	f.Add([]byte("services: &loop {again: *loop}"))
	f.Fuzz(func(t *testing.T, data []byte) {
		d, findings, err := parseStack(data)
		if err == nil && (len(d.Components) > 20 || len(findings) > 100) {
			t.Fatal("parsed draft exceeded result limits")
		}
	})
}
