package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

func TestAppearanceScope(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	var view struct {
		Approved        []string
		DefaultId, Name string
	}
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "appearance", nil, 200), &view))
	if len(view.Approved) != 11 || view.DefaultId != "classic" || view.Name != "Cluster Desk" {
		t.Fatal(view)
	}
	s.Writes = false
	deskCall(t, h, "GET", "appearance", nil, 200)
	deskCall(t, h, "GET", "appearance/admin", nil, 403)
	deskCall(t, h, "POST", "appearance/review", nil, 403)
	deskCall(t, h, "PUT", "appearance", nil, 403)
}

func appearanceDraft() client.AppearanceConfig {
	c := factoryAppearance().AppearanceConfig
	visible, hidden := appearancePresets[0], appearancePresets[1]
	visible.Id, visible.Name = "custom-ec9d17ea-3052-4929-9af8-ee8a9da5ced5", "Lab blue"
	hidden.Id, hidden.Name = "custom-4eca17fb-30f9-4d94-aefe-553603188833", "Private"
	c.Name = " Lab Ω "
	c.Themes = []client.DeskTheme{visible, hidden}
	c.Approved = []string{visible.Id, "classic"}
	c.DefaultId = visible.Id
	return c
}

func reviewAppearance(t *testing.T, h http.Handler, c client.AppearanceConfig) client.AppearanceReview {
	t.Helper()
	var r client.AppearanceReview
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "appearance/review", c, 200), &r))
	return r
}
func publishAppearance(t *testing.T, h http.Handler, c client.AppearanceConfig) client.AppearanceConfig {
	t.Helper()
	var live client.AppearanceConfig
	deskOK(t, json.Unmarshal(deskCall(t, h, "PUT", "appearance", reviewAppearance(t, h, c), 200), &live))
	return live
}

func TestAppearanceReviewAndProfile(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	draft := appearanceDraft()
	r := reviewAppearance(t, h, draft)
	if r.Config.Name != "Lab Ω" || !slices.Contains(r.Changed, "approved") || r.Ticket == "" {
		t.Fatal(r)
	}
	fake := r
	fake.Config.Name = "Other"
	deskCall(t, h, "PUT", "appearance", fake, 409)
	deskCall(t, h, "PUT", "appearance", r, 200)
	deskCall(t, h, "PUT", "appearance", r, 409)
	deskCall(t, h, "POST", "appearance/review", draft, 409)
	var c client.AppearanceConfig
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "appearance/admin", nil, 200), &c))
	if len(c.Themes) != 2 || c.Revision == "0" {
		t.Fatal(c)
	}
	body := deskCall(t, h, "GET", "appearance", nil, 200)
	if bytes.Contains(body, []byte("Private")) || !bytes.Contains(body, []byte("Lab blue")) {
		t.Fatal(string(body))
	}
	var p = blankProfile()
	p.Theme, p.ThemeId = "dark", c.Themes[1].Id
	deskCall(t, h, "PUT", "profile", p, 400)
	p.ThemeId = c.DefaultId
	deskOK(t, json.Unmarshal(deskCall(t, h, "PUT", "profile", p, 200), &p))
	p.ThemeId = "" // older client
	deskOK(t, json.Unmarshal(deskCall(t, h, "PUT", "profile", p, 200), &p))
	if p.ThemeId != c.DefaultId {
		t.Fatal("lost selection")
	}
	c.Approved = []string{"classic"}
	c.DefaultId = "classic"
	c = publishAppearance(t, h, c)
	var retired client.DeskProfile
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "profile", nil, 200), &retired))
	if retired.ThemeId != "default" || retired.Theme != "dark" || retired.ThemeRetired == nil || !*retired.ThemeRetired {
		t.Fatal(retired)
	}
	// Reapproving cannot silently resurrect the user's original choice.
	c.Approved = append(c.Approved, p.ThemeId)
	c = publishAppearance(t, h, c)
	if !bytes.Contains(deskCall(t, h, "GET", "profile", nil, 200), []byte(`"themeRetired":true`)) {
		t.Fatal("resurrected preference")
	}
	saved := c.Themes
	c.Themes = []client.DeskTheme{}
	c.Approved = []string{"classic"}
	c = publishAppearance(t, h, c)
	c.Themes = saved
	deskCall(t, h, "POST", "appearance/review", c, 400)
	p.Dense = new(true)
	var updated client.DeskProfile
	deskOK(t, json.Unmarshal(deskCall(t, h, "PUT", "profile", p, 200), &updated))
	if updated.ThemeId != "default" || updated.ThemeRetired != nil || updated.Dense == nil {
		t.Fatal(updated)
	}
}

func appearancePNG(t *testing.T, width, height int) string {
	t.Helper()
	var b bytes.Buffer
	deskOK(t, png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, width, height))))
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestAppearanceValidation(t *testing.T) {
	for _, theme := range appearancePresets {
		if err := validateColors(&theme.Light, "Light"); err != nil {
			t.Fatal(theme.Name, err)
		}
		if err := validateColors(&theme.Dark, "Dark"); err != nil {
			t.Fatal(theme.Name, err)
		}
	}
	h := deskFixture(t).Handler()
	for _, mutate := range []func(*client.AppearanceConfig){
		func(c *client.AppearanceConfig) { c.Approved = nil },
		func(c *client.AppearanceConfig) { c.DefaultId = "lagoon" },
		func(c *client.AppearanceConfig) { c.Approved = append(c.Approved, "classic") },
		func(c *client.AppearanceConfig) { c.Name = "a\u202eb" },
		func(c *client.AppearanceConfig) { c.Name = "<script>" },
		func(c *client.AppearanceConfig) { c.Name = strings.Repeat("x", 41) },
		func(c *client.AppearanceConfig) { c.Themes[1].Id = c.Themes[0].Id },
		func(c *client.AppearanceConfig) { c.Themes[0].Id = "classic" },
		func(c *client.AppearanceConfig) { c.Themes[0].Base = "unknown" },
		func(c *client.AppearanceConfig) { c.Themes[0].Dark.Nav = "#FFFFFF" },
		func(c *client.AppearanceConfig) { c.Themes[0].Light.Accent = "#FFFFFF" },
		func(c *client.AppearanceConfig) { c.Themes[0].Light.Button = "url(x)" },
		func(c *client.AppearanceConfig) { c.Themes[0].Dark = client.ThemeColors{} },
		func(c *client.AppearanceConfig) { c.Logo = "https://example.com/logo.png" },
		func(c *client.AppearanceConfig) { c.Icon = appearancePNG(t, 33, 35) },
		func(c *client.AppearanceConfig) { c.Logo = appearancePNG(t, 513, 30) },
		func(c *client.AppearanceConfig) { c.Icon = base64.StdEncoding.EncodeToString([]byte("<svg/>")) },
		func(c *client.AppearanceConfig) {
			c.Logo = base64.StdEncoding.EncodeToString(make([]byte, (256<<10)+1))
		},
	} {
		c := appearanceDraft()
		mutate(&c)
		deskCall(t, h, "POST", "appearance/review", c, 400)
	}
	body, _ := json.Marshal(appearanceDraft())
	for _, extra := range []string{`"css":"display:none",`, `"name":"Conflict",`, `"Name":"Conflict",`, strings.Repeat(" ", 512<<10)} {
		deskCall(t, h, "POST", "appearance/review", append([]byte("{"+extra), body[1:]...), 400)
	}
}

func TestAppearanceBranding(t *testing.T) {
	s := deskFixture(t)
	html := []byte(`<html><head><script src="/appearance.js"></script></head></html>`)
	s.Files = fstest.MapFS{"index.html": {Data: html}, "console.html": {Data: html}, "index.html.gz": {Data: []byte("stale")}}
	h := s.Handler()
	c := appearanceDraft()
	c.Logo = appearancePNG(t, 64, 32)
	c.Icon = appearancePNG(t, 32, 32)
	live := publishAppearance(t, h, c)
	var v client.AppearancePublic
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "appearance", nil, 200), &v))
	get := func(path string, code int) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://localhost"+path, nil)
		r.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatal(path, w.Code)
		}
		return w
	}
	for _, path := range []string{"/", "/index.html", "/console.html", "/welcome"} {
		w := get(path, 200)
		reader, err := gzip.NewReader(w.Body)
		deskOK(t, err)
		body, err := io.ReadAll(reader)
		deskOK(t, err)
		_, tail, ok := strings.Cut(string(body), `name="desk-appearance" content="`)
		if !ok || !strings.Contains(tail, "/appearance.js") {
			t.Fatal(path)
		}
		encoded, _, _ := strings.Cut(tail, `"`)
		payload, err := base64.StdEncoding.DecodeString(encoded)
		deskOK(t, err)
		var boot client.AppearancePublic
		deskOK(t, json.Unmarshal(payload, &boot))
		if len(boot.Themes) != 1 || len(boot.Approved) != 1 || boot.Themes[0].Id != live.DefaultId || boot.Icon != v.Icon || boot.Name != "Lab Ω" || bytes.Contains(payload, []byte("Private")) {
			t.Fatal(boot)
		}
	}
	if !strings.Contains(get("/api/v1/session", 200).Body.String(), live.Revision) {
		t.Fatal("stale session")
	}
	for _, url := range []string{v.Logo, v.Icon} {
		w := get(url, 200)
		if w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" || url != "/branding/"+deskDigest(w.Body.Bytes()) {
			t.Fatal(url)
		}
	}
	live.Logo = ""
	publishAppearance(t, h, live)
	get(v.Logo, 404)
	get(v.Icon, 200)
	for _, item := range s.Activity.list("", true) {
		if strings.Contains(item.Action, c.Icon) || strings.Contains(item.Resource, c.Logo) {
			t.Fatal("image logged")
		}
	}
}

func TestAppearanceArchive(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	key, err := s.Desk.key()
	deskOK(t, err)
	seal := func() []byte {
		raw, err := state.Seal(s.Desk.db, key, time.Now())
		deskOK(t, err)
		deskOK(t, verifyRestore(s.Desk.path, raw, key))
		return raw
	}
	legacy := seal()
	draft := appearanceDraft()
	draft.Icon = appearancePNG(t, 32, 32)
	published := publishAppearance(t, h, draft)
	p := blankProfile()
	p.ThemeId = published.DefaultId
	deskCall(t, h, "PUT", "profile", p, 200)
	backup := seal()
	restore := func(raw []byte, name, theme string) {
		var r client.RestoreReview
		deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "restore/review", raw, 200), &r))
		if r.AppearanceName != name || r.AppearanceDefault != theme {
			t.Fatal(r)
		}
		deskCall(t, h, "POST", "restore/apply", raw, 200, "X-Desk-Review", r.Ticket, "X-Desk-Confirm", "RESTORE")
	}
	restore(legacy, "Cluster Desk", "Classic")
	a, err := s.Desk.appearance()
	deskOK(t, err)
	if a.Name != "Cluster Desk" || a.Icon != "" || a.DefaultId != "classic" {
		t.Fatal(a)
	}
	restore(backup, "Lab Ω", "Lab blue")
	a, err = s.Desk.appearance()
	deskOK(t, err)
	if a.Revision == published.Revision || a.Icon != published.Icon || !bytes.Contains(deskCall(t, h, "GET", "profile", nil, 200), []byte(p.ThemeId)) {
		t.Fatal("incorrect restored identity")
	}
	snap, err := state.Unseal(backup, key)
	deskOK(t, err)
	snap.Rows[state.Settings]["other"] = json.RawMessage("{}")
	if validateArchive(snap) == nil {
		t.Fatal("unknown setting accepted")
	}
	delete(snap.Rows[state.Settings], "other")
	a.Icon = "invalid"
	snap.Rows[state.Settings]["appearance"], _ = json.Marshal(a)
	if validateArchive(snap) == nil {
		t.Fatal("invalid image accepted")
	}
}

func TestAppearanceReviewIdentity(t *testing.T) {
	s := deskFixture(t)
	s.Mode = "managed"
	s.Managed = &Managed{allAdmins: true, namespaces: []string{"lab"}}
	r := httptest.NewRequest("POST", "http://localhost/api/v1/desk/appearance/review", nil)
	as := func(r *http.Request, user, role string) *http.Request {
		return r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{user, role}))
	}
	for _, role := range []string{"viewer", "operator"} {
		if s.permitWrite(as(r, "other", role), "POST /api/v1/desk/appearance/review") {
			t.Fatal(role)
		}
	}
	raw, _ := json.Marshal(appearanceDraft())
	r.Body = io.NopCloser(bytes.NewReader(raw))
	w := httptest.NewRecorder()
	deskOK(t, s.adminAppearance(w, as(r, "one", "administrator"), nil))
	r = httptest.NewRequest("PUT", "http://localhost/api/v1/desk/appearance", w.Body)
	if err := s.adminAppearance(httptest.NewRecorder(), as(r, "two", "administrator"), nil); err == nil {
		t.Fatal("review transferred between admins")
	}
	s.Managed.allAdmins = false
	if s.permitWrite(as(r, "one", "administrator"), "PUT /api/v1/desk/appearance") {
		t.Fatal("namespace administrator allowed")
	}
}

func TestAppearancePNGMetadata(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString(appearancePNG(t, 32, 32))
	deskOK(t, err)
	withChunk := func(kind string) string {
		b := binary.BigEndian.AppendUint32(nil, 8)
		b = append(b, kind...)
		b = append(b, 0, 0, 0, 1, 0, 0, 0, 0)
		b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
		return base64.StdEncoding.EncodeToString(slices.Concat(raw[:33], b, raw[33:]))
	}
	if _, err := normalizeBrandPNG(withChunk("acTL"), true); err == nil {
		t.Fatal("accepted animation")
	}
	data := withChunk("tEXt")
	cleaned, err := normalizeBrandPNG(data, true)
	deskOK(t, err)
	if cleaned == data {
		t.Fatal("retained embedded metadata")
	}
}
