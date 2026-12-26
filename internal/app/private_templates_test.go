package app

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	bolt "go.etcd.io/bbolt"
)

func TestPrivateTemplates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desk.db")
	// Start from a disposable schema-one volume and use a copy for upgrade.
	legacy, err := bolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = legacy.Update(func(tx *bolt.Tx) error {
		for _, bucket := range []string{state.Meta, state.Profiles, state.Activity, state.Tasks, state.Settings} {
			if _, err := tx.CreateBucket([]byte(bucket)); err != nil {
				return err
			}
		}
		if err := tx.Bucket([]byte(state.Profiles)).Put([]byte("existing"), []byte(`{"name":"kept"}`)); err != nil {
			return err
		}
		return tx.Bucket([]byte(state.Meta)).Put([]byte("schema"), []byte("1"))
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	legacyBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "upgrade.db")
	if err := os.WriteFile(path, legacyBytes, 0600); err != nil {
		t.Fatal(err)
	}
	open := func() *Server {
		db, e := state.Open(path)
		if e != nil {
			t.Fatal(e)
		}
		return &Server{Desk: &Desk{path: path, db: db}, Cluster: &kube.Connection{Base: "https://lab.invalid"}, Mode: "managed", Managed: &Managed{allAdmins: true}, Writes: true}
	}
	s := open()
	owner := principal{"alice", "administrator"}
	other := principal{"bob", "administrator"}
	call := func(actor principal, op string, value any, code int) string {
		t.Helper()
		body := ""
		if value != nil {
			b, _ := json.Marshal(value)
			body = string(b)
		}
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/v1/private-templates"+op, strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, actor))
		if strings.Contains(op, "versions") {
			r.SetPathValue("id", "notes")
			r.SetPathValue("revision", "1")
		}
		w := httptest.NewRecorder()
		if err := s.privateTemplates(w, r, nil); err != nil {
			fail(w, err)
		}
		if w.Code != code {
			t.Fatalf("got %d want %d %s", w.Code, code, w.Body.String())
		}
		return w.Body.String()
	}
	d := client.TemplateDefaults{Image: "registry.example/team/notes@" + registryHash("a"), CPURequest: "100m", MemoryRequest: "128Mi", Replicas: 2, Ports: []int{80}, Variables: []client.TemplateVariable{{Name: "TOKEN", Kind: "Secret"}}, Volumes: []client.TemplateVolume{{MountPath: "/data"}}}
	in := client.PrivateTemplateInput{SchemaVersion: 1, Id: "notes", Action: "create", Defaults: &d, RequestId: deskID()}
	release := func() {
		t.Helper()
		var rev client.PrivateTemplateResult
		if json.Unmarshal([]byte(call(owner, "/review", in, 200)), &rev) != nil || rev.ReviewId == "" {
			t.Fatal("missing review")
		}
		in.ReviewId = rev.ReviewId
		in.Confirm = in.Id
		call(other, "/apply", in, 403)
		call(owner, "/apply", in, 200)
		call(owner, "/apply", in, 200)
		in.ExpectedRevision++
		in.RequestId = deskID()
		in.ReviewId = ""
		in.Confirm = ""
	}
	in.SchemaVersion = 2
	call(owner, "/review", in, 400)
	in.SchemaVersion = 1
	call(owner, "/review", map[string]any{"literal": "PLANTED"}, 400)
	d.Image = "bad:latest"
	call(owner, "/review", in, 400)
	d.Image = "registry.example/team/notes@" + registryHash("a")
	d.CPURequest = "129"
	call(owner, "/review", in, 400)
	d.CPURequest = "100m"
	d.Readiness = &client.ImageHTTPProbe{Port: 80, Path: "//example.com", PeriodSeconds: 2}
	call(owner, "/review", in, 400)
	d.Readiness = nil
	release()
	const version = "/notes/versions/1"
	call(other, version, nil, 404)
	if strings.Contains(call(other, "", nil, 200), "notes") {
		t.Fatal("disclosed private version")
	}
	in.Action = "revise"
	d.Replicas = 3
	release()
	in.Action = "share"
	in.Defaults = nil
	in.ReadGroup = "administrator"
	release()
	if !strings.Contains(call(other, version, nil, 200), `"replicas":2`) {
		t.Fatal("lost old version")
	}
	for in.ExpectedRevision < 50 {
		release()
	}
	in.ReadGroup = ""
	release()
	call(other, version, nil, 404)
	in.ExpectedRevision--
	call(owner, "/review", in, 409)
	in.ExpectedRevision++
	if err := s.Desk.db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "PLANTED") {
		t.Fatal("invalid cold backup", err)
	}
	path = filepath.Join(t.TempDir(), "restored.db")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	s = open()
	defer s.Desk.db.Close()
	if err := s.Desk.db.View(func(tx state.Tx) error {
		if string(tx.Get(state.Profiles, "existing")) != `{"name":"kept"}` || string(tx.Get(state.Meta, "schema")) != state.Schema {
			t.Error("lost prior schema data")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	call(owner, version, nil, 200)
	call(other, version, nil, 404)
	in.Action = "archive"
	release()
	call(owner, version, nil, 404)
	// Archived names remain reserved but must release an active slot.
	in = client.PrivateTemplateInput{SchemaVersion: 1, Id: "new-name", Action: "create", Defaults: &d, RequestId: deskID()}
	prefix := "image-templates/v1/" + deskDigest([]byte(s.Cluster.Base)) + "/"
	if err := s.Desk.db.Update(func(tx state.Tx) error {
		for i := 0; i < 99; i++ {
			if err := tx.Put(state.Meta, prefix+deskID(), []byte(`{"Archived":false}`)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	release()
	in.Id = "overflow"
	in.ExpectedRevision = 0
	call(owner, "/review", in, 409)
	s.Desk.path = ""
	if !strings.Contains(call(owner, "", nil, 200), `"persistent":false`) {
		t.Fatal("offline")
	}
}
