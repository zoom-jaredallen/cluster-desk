package modules

import (
	"context"
	"errors"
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
		fmt.Fprintf(w, `{"apiVersion":"backup.example.org/v1","kind":"BackupList","metadata":{"continue":%q},"items":[{"metadata":{"name":%q,"namespace":"lab"},"status":{"Phase":"private","phase":"Ready"}}]}`, next, name)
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

func TestViewerRejectsInvalidSecondPage(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		status int
		want   int
	}{
		{"wrong group", `{"apiVersion":"other.example.org/v1","kind":"BackupList","items":[]}`, 200, 502},
		{"duplicate envelope", `{"apiVersion":"backup.example.org/v1","kind":"OtherList","kind":"BackupList","items":[]}`, 200, 502},
		{"repeat cursor", `{"apiVersion":"backup.example.org/v1","kind":"BackupList","metadata":{"continue":"next"},"items":[]}`, 200, 502},
		{"oversized cursor", `{"apiVersion":"backup.example.org/v1","kind":"BackupList","metadata":{"continue":"` + strings.Repeat("x", 4097) + `"},"items":[]}`, 200, 502},
		{"truncated input", `{"apiVersion":"backup.example.org/v1","kind":"BackupList","items":[`, 200, 502},
		{"expired cursor", `{}`, 410, 410},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg, err := custom(t, example)
			if err != nil {
				t.Fatal(err)
			}
			lists, discovery := 0, 0
			h := &http.Client{Transport: moduleTransport(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/apis/backup.example.org/v1":
					discovery++
					return moduleReply(req, 200, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["list"]}]}`)
				case "/apis/backup.example.org/v1/namespaces/lab/backups":
					lists++
					if req.URL.Query().Get("continue") == "next" {
						return moduleReply(req, tc.status, tc.body)
					}
					return moduleReply(req, 200, `{"apiVersion":"backup.example.org/v1","kind":"BackupList","metadata":{"continue":"next"},"items":[{"metadata":{"name":"one","namespace":"lab"}}]}`)
				default:
					t.Errorf("unexpected path %s", req.URL.Path)
					return moduleReply(req, 404, "{}")
				}
			})}
			first, err := reg.ReadPage(t.Context(), h, "https://example.test", "lab", "backups", "")
			if err != nil || len(first.Items) != 1 || first.Next == "" {
				t.Fatalf("first page: %+v, %v", first, err)
			}
			second, err := reg.ReadPage(t.Context(), h, "https://example.test", "lab", "backups", first.Next)
			var status *APIError
			if !errors.As(err, &status) || status.StatusCode != tc.want || second.Next != "" || len(second.Items) != 0 {
				t.Fatalf("invalid second page: %+v, %v", second, err)
			}
			if lists != 2 || discovery != 2 {
				t.Fatalf("upstream requests: list=%d, discovery=%d", lists, discovery)
			}
		})
	}
}

func TestViewerCancellationDiscardsPage(t *testing.T) {
	reg, err := custom(t, example)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	h := &http.Client{Transport: moduleTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Path == "/apis/backup.example.org/v1" {
			return moduleReply(req, 200, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["list"]}]}`)
		}
		cancel()
		return moduleReply(req, 200, `{"apiVersion":"backup.example.org/v1","kind":"BackupList","metadata":{"continue":"next"},"items":[{"metadata":{"name":"one","namespace":"lab"}}]}`)
	})}
	result, err := reg.ReadPage(ctx, h, "https://example.test", "lab", "backups", "")
	if err == nil || len(result.Items) != 0 || result.Next != "" || calls != 2 {
		t.Fatalf("canceled read returned %+v, %v, %d requests", result, err, calls)
	}
}
