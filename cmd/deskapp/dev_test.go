package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestLocalPreview(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lab")
	if err := run([]string{"new", "-template", "flux-sources", "-name", "lab-sources", dir}); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	host := "127.0.0.1:8089"
	handler := previewHandler(root, host, fstest.MapFS{"developer.html": {Data: []byte("kit")}, "assets/a.js": {Data: []byte("js")}})
	request := func(method, path, domain, origin string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "http://"+domain+path, nil)
		r.Header.Set("Origin", origin)
		handler.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("%s %s: %d", method, path, w.Code)
		}
		return w.Body.String()
	}
	const path = "/__deskapp/preview"
	for _, file := range []string{"/samples.json", "/package/app.json", "/.env", "/assets/../developer.html", "/api/v1/session"} {
		request("GET", file, host, "", 404)
	}
	request("GET", path, "example.test", "", 403)
	request("GET", path, host, "https://other.example", 403)
	request("POST", path, host, "", 405)
	if request("GET", "/", host, "", 200) != "kit" || request("GET", "/assets/a.js", host, "", 200) != "js" {
		t.Fatal("assets")
	}
	read := func() map[string]any {
		t.Helper()
		var p map[string]any
		if err := json.Unmarshal([]byte(request("GET", path, host, "http://"+host, 200)), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := read()
	if first["revision"] == nil || first["manifest"] == nil || first["result"] == nil || first["error"] != nil {
		t.Fatal(first)
	}
	write := func(data string) {
		t.Helper()
		if err := root.WriteFile("samples.json", []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	same := httptest.NewRequest("GET", "http://"+host+path, nil)
	same.Header.Set("If-None-Match", `"`+first["revision"].(string)+`"`)
	cached := httptest.NewRecorder()
	handler.ServeHTTP(cached, same)
	if cached.Code != 304 || cached.Body.Len() != 0 {
		t.Fatal("unchanged fixture sent twice")
	}
	write("[]")
	if next := read(); next["revision"] == first["revision"] || next["error"] != nil {
		t.Fatal(next)
	}
	write("private-value")
	p := read()
	if p["result"] != nil || p["error"] == nil || !strings.Contains(p["error"].(string), "samples.json") || strings.Contains(p["error"].(string), "private-value") {
		t.Fatal(p)
	}
	write(strings.Repeat(" ", 1<<20) + "[]")
	if read()["error"] == nil {
		t.Fatal("oversize fixture")
	}
	if err := root.Remove("samples.json"); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "samples.json")); err != nil {
		t.Fatal(err)
	}
	if read()["error"] == nil {
		t.Fatal("outside file followed")
	}
}
