package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestWorkspaceLifecycle(t *testing.T) {
	s := deskFixture(t)
	s.Files = fstest.MapFS{"workspaces/cdi/manifest.json": {Data: []byte(`{"version":"1.0.0"}`)}}
	h := s.Handler()
	pub, key, _ := ed25519.GenerateKey(nil)
	enc := base64.StdEncoding.EncodeToString
	t.Setenv("CLUSTERDESK_WORKSPACE_KEY", enc(pub))
	bundle := func(id, v string, host int) string {
		raw, _ := json.Marshal(map[string]any{"id": id, "version": v, "host": host, "js": []byte("fixture"), "css": []byte("style")})
		return enc(raw) + "." + enc(ed25519.Sign(key, append([]byte("clusterdesk-workspace-v1\n"), raw...)))
	}
	type row struct{ ID, State, Revision, Version, Script string }
	change := func(a, rev, b string, code int) row {
		data := deskCall(t, h, "POST", "workspaces", map[string]string{"id": "cdi", "action": a, "revision": rev, "bundle": b}, code)
		var out row
		deskOK(t, json.Unmarshal(data, &out))
		return out
	}
	read := func() row {
		var list struct{ Items []row }
		deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "workspaces", nil, 200), &list))
		for _, r := range list.Items {
			if r.ID == "cdi" {
				return r
			}
		}
		t.Fatal("missing workspace")
		return row{}
	}
	original := read()
	if original.State != "bundled" || original.Revision == "" {
		t.Fatal(original)
	}
	signed := bundle("cdi", "1.1.0", 2)
	for _, bad := range []string{"bad", signed + "x", bundle("longhorn", "1.1.0", 2), bundle("cdi", "1.1.0", 1), bundle("cdi", "1.0.0", 2)} {
		change("upgrade", original.Revision, bad, 400)
	}
	review := change("review", original.Revision, signed, 200)
	if review.Version != "1.1.0" || read() != original {
		t.Fatal("review modified state")
	}
	s.Writes = false
	change("disable", original.Revision, "", 403)
	s.Writes = true
	active := change("upgrade", original.Revision, signed, 200)
	if active.State != "installed" || active != read() || active.Script == "" {
		t.Fatal(active)
	}
	checkAsset := func(code int) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/workspace-assets/cdi/"+active.Script+".js", nil))
		if w.Code != code || code == 200 && w.Body.String() != "fixture" {
			t.Fatal(w.Code)
		}
	}
	checkAsset(200)
	change("disable", original.Revision, "", 409)
	off := change("disable", active.Revision, "", 200)
	checkAsset(404)
	if off.State != "disabled" {
		t.Fatal(off)
	}
	on := change("enable", off.Revision, "", 200)
	checkAsset(200)
	t.Setenv("CLUSTERDESK_WORKSPACE_KEY", "")
	checkAsset(404)
	if read().State != "blocked" {
		t.Fatal("revoked key accepted")
	}
	t.Setenv("CLUSTERDESK_WORKSPACE_KEY", enc(pub))
	removed := change("remove", on.Revision, "", 200)
	checkAsset(404)
	if removed.State != "removed" {
		t.Fatal(removed)
	}
	installed := change("install", removed.Revision, signed, 200)
	if change("restore", installed.Revision, "", 200).State != "bundled" {
		t.Fatal("restore failed")
	}
}

func TestWorkspaceRestart(t *testing.T) {
	path := t.TempDir() + "/test.db"
	open := func() *Server {
		d, a, e := OpenDesk(path, "", "")
		deskOK(t, e)
		return &Server{Mode: "local", Writes: true, Desk: d, Activity: a, Cluster: &kube.Connection{}}
	}
	s := open()
	var list client.WorkspaceList
	deskOK(t, json.Unmarshal(deskCall(t, s.Handler(), "GET", "workspaces", nil, 200), &list))
	in := client.WorkspaceChange{Id: list.Items[0].Id, Revision: list.Items[0].Revision, Action: "disable"}
	deskCall(t, s.Handler(), "POST", "workspaces", in, 200)
	deskOK(t, s.Desk.Close())
	s = open()
	defer s.Desk.Close()
	deskOK(t, json.Unmarshal(deskCall(t, s.Handler(), "GET", "workspaces", nil, 200), &list))
	if list.Items[0].State != "disabled" {
		t.Fatal("lost workspace state")
	}
	deskCall(t, s.Handler(), "POST", "workspaces", in, 409)
}
