package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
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

func TestWorkspaceRollback(t *testing.T) {
	s := deskFixture(t)
	s.Files = fstest.MapFS{"workspaces/cdi/manifest.json": {Data: []byte(`{"version":"1.5.0-rc.54"}`)}}
	h := s.Handler()
	pub, key, _ := ed25519.GenerateKey(nil)
	enc := base64.StdEncoding.EncodeToString
	t.Setenv("CLUSTERDESK_WORKSPACE_KEY", enc(pub))
	read := func() client.WorkspaceEntry {
		var list client.WorkspaceList
		deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "workspaces", nil, 200), &list))
		for _, x := range list.Items {
			if x.Id == "cdi" {
				return x
			}
		}
		t.Fatal("missing workspace")
		return client.WorkspaceEntry{}
	}
	change := func(action, v string, status int) {
		var bundle string
		if v != "" {
			raw, _ := json.Marshal(map[string]any{"id": "cdi", "version": v, "host": 2, "js": []byte(v), "source": strings.Repeat("f", 40)})
			bundle = enc(raw) + "." + enc(ed25519.Sign(key, append([]byte("clusterdesk-workspace-v1\n"), raw...)))
		}
		deskCall(t, h, "POST", "workspaces", client.WorkspaceChange{Id: "cdi", Action: action, Revision: read().Revision, Bundle: bundle}, status)
	}
	change("upgrade", "1.5.0-rc.54.1", 200)
	change("upgrade", "1.5.0-rc.54.2", 200)
	change("rollback", "", 200)
	if read().Version != "1.5.0-rc.54.1" {
		t.Fatal("previous signed release not restored")
	}
	change("rollback", "", 409)
	change("remove", "", 200)
	change("rollback", "", 409)
}

func TestWorkspaceDiscovery(t *testing.T) {
	s := deskFixture(t)
	s.Files = fstest.MapFS{"workspaces/cdi/manifest.json": {Data: []byte(`{"version":"1.5.0-rc.54"}`)}}
	h := s.Handler()
	pub, key, _ := ed25519.GenerateKey(nil)
	enc := base64.StdEncoding.EncodeToString
	t.Setenv("CLUSTERDESK_WORKSPACE_KEY", enc(pub))
	source := strings.Repeat("a", 40)
	release := "1.5.0-rc.54.10"
	raw, _ := json.Marshal(workspaceCode{ID: "cdi", Version: release, Source: source, Host: 2, JS: []byte("sample")})
	data := []byte(enc(raw) + "." + enc(ed25519.Sign(key, append([]byte("clusterdesk-workspace-v1\n"), raw...))))
	digest := deskDigest(data)
	checks := 0
	s.Desk.releases.fetch = func(_ context.Context, url string, _ int64) ([]byte, error) {
		if url == "https://github.com/zoom-jaredallen/cluster-desk/releases/download/workspace-v"+release+"/cdi.desk" {
			return data, nil
		}
		if !strings.HasPrefix(url, "https://api.github.com/repos/zoom-jaredallen/cluster-desk/releases?") {
			t.Fatal(url)
		}
		checks++
		var offers []any
		for _, v := range []string{"1.5.0-rc.55.1", release, "1.5.0-rc.54.2", "../bad"} {
			offers = append(offers, map[string]any{"tag_name": "workspace-v" + v, "target_commitish": source, "assets": []map[string]string{{"name": "cdi.desk", "digest": "sha256:" + digest}}})
		}
		return json.Marshal(offers)
	}
	s.Writes = false
	deskCall(t, h, "GET", "workspace-updates", nil, 403)
	s.Writes = true
	get := func() []client.WorkspaceOffer {
		var updates client.WorkspaceUpdates
		deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "workspace-updates", nil, 200), &updates))
		return updates.Items
	}
	if len(get()) != 1 || get()[0].Release != release || checks != 1 {
		t.Fatal("incorrect compatible release or cache")
	}
	var list client.WorkspaceList
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "workspaces", nil, 200), &list))
	in := client.WorkspaceChange{Id: "cdi", Release: release, Source: source, Digest: digest, Action: "review"}
	for _, x := range list.Items {
		if x.Id == "cdi" {
			in.Revision = x.Revision
		}
	}
	post := func(code int) { deskCall(t, h, "POST", "workspaces", in, code) }
	post(200)
	in.Action = "upgrade"
	original := data
	data = []byte("changed")
	post(409)
	data = original
	in.Source = strings.Repeat("b", 40)
	post(409)
	in.Source = source
	post(200)
	post(409)
	if len(get()) != 0 {
		t.Fatal("installed version offered again")
	}
	for _, redirect := range []string{"http://release-assets.githubusercontent.com/", "https://example.org/", "https://release-assets.githubusercontent.com:8888/path"} {
		if releaseRedirect(httptest.NewRequest("GET", redirect, nil), nil) == nil {
			t.Fatal(redirect)
		}
	}
}
