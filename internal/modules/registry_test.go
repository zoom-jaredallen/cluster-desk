package modules

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const example = `{"apiVersion":"clusterdesk.local/v1","name":"backups","resources":[{"group":"backup.example.org","version":"v1","resource":"backups","kind":"Backup","columns":{"Phase":"status.phase","Ready":"condition.Ready"}}]}`

func custom(t *testing.T, s string) (*Registry, error) {
	t.Helper()
	d := t.TempDir()
	if e := os.WriteFile(filepath.Join(d, "module.json"), []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
	return New(d)
}
func TestCustomRead(t *testing.T) {
	m, e := custom(t, example)
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apis/backup.example.org/v1":
			fmt.Fprint(w, `{"resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["get","list"]}]}`)
		case "/apis/backup.example.org/v1/namespaces/lab/backups":
			if r.URL.Query().Get("limit") == "" {
				t.Error("missing page limit")
			}
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"daily","namespace":"lab","annotations":{"key":"private"}},"spec":{"password":"secret"},"status":{"phase":"Complete","conditions":[{"type":"Ready","status":"True","message":"private data"}]}}]}`)
		default:
			t.Errorf("unexpected path %v", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	result, e := m.Read(context.Background(), server.Client(), server.URL, "lab", "backups")
	if e != nil || len(result.Items) != 1 {
		t.Fatalf("%+v %v", result, e)
	}
	i := result.Items[0]
	if i.Name != "daily" || i.Fields["Phase"] != "Complete" || i.Fields["Ready"] != "True" || len(i.Fields) != 2 {
		t.Fatalf("%+v", i)
	}
}
func TestRejectedManifest(t *testing.T) {
	for _, s := range []string{strings.Replace(example, "backup.example.org", "rbac.authorization.k8s.io", 1), strings.Replace(example, `"backups","kind"`, `"../secrets","kind"`, 1), strings.Replace(example, "status.phase", "spec.password", 1), strings.Replace(example, `"resource":"backups"`, `"resource":"secrets"`, 1), strings.Replace(example, `"name":"backups"`, `"name":"workloads"`, 1), example + `{}`} {
		if _, e := custom(t, s); e == nil {
			t.Errorf("accepted %s", s)
		}
	}
}
func TestAccess(t *testing.T) {
	m, e := custom(t, example)
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apis/backup.example.org/v1" {
			fmt.Fprint(w, `{"resources":[{"name":"backups","namespaced":false,"kind":"Backup","verbs":["list"]}]}`)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/apis/backup.") {
			t.Error("should not access cluster-scoped objects")
		}
		w.WriteHeader(403)
	}))
	defer server.Close()
	for _, tc := range []struct {
		name, ns string
		code     int
	}{{"workloads", "lab", 403}, {"backups", "lab", 422}, {"nothing", "lab", 404}, {"workloads", "../lab", 400}} {
		_, e := m.Read(context.Background(), server.Client(), server.URL, tc.ns, tc.name)
		var ae *APIError
		if !errors.As(e, &ae) || ae.StatusCode != tc.code {
			t.Fatalf("%s: got %v want %d", tc.name, e, tc.code)
		}
	}
}
