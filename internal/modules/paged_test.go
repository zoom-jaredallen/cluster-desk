package modules

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestViewerCursor(t *testing.T) {
	reg, e := custom(t, example)
	if e != nil {
		t.Fatal(e)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/v1") {
			fmt.Fprint(w, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["list"]}]}`)
			return
		}
		if r.URL.Query().Get("limit") != "100" {
			t.Error("unexpected page limit")
		}
		next := "next"
		name := "one"
		if r.URL.Query().Get("continue") == "next" {
			name = "two"
			next = ""
		}
		fmt.Fprintf(w, `{"kind":"BackupList","metadata":{"continue":%q},"items":[{"metadata":{"name":%q,"namespace":"lab"},"status":{"Phase":"private","phase":"Ready"}}]}`, next, name)
	}))
	defer up.Close()
	read := func(ns, cursor string) (Result, error) {
		return reg.ReadPage(t.Context(), up.Client(), up.URL, ns, "backups", cursor)
	}
	first, e := read("lab", "")
	if e != nil || first.Next == "" || len(first.Items) != 1 || first.Items[0].Name != "one" {
		t.Fatal(first, e)
	}
	if _, e = read("other", first.Next); e == nil {
		t.Fatal("cursor scope")
	}
	if _, e = read("lab", first.Next+"!"); e == nil {
		t.Fatal("cursor tampering")
	}
	last, e := read("lab", first.Next)
	if e != nil || last.Next != "" || len(last.Items) != 1 || last.Items[0].Name != "two" {
		t.Fatal(last, e)
	}
}
