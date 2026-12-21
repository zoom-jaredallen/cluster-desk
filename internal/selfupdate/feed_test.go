package selfupdate

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) (Feed, ed25519.PrivateKey) {
	_, key, _ := ed25519.GenerateKey(nil)
	d := "sha256:" + strings.Repeat("1", 64)
	target := Release{Version: "1.5.0-rc.100", From: []string{"1.5.0-rc.80"}, Commit: strings.Repeat("a", 40), Index: d, ARM64: d, AMD64: d, Chart: d, MinimumKubernetes: "1.30.0", Rollback: true, Protocol: 1}
	return Feed{Channel: "preview", Revision: 4, Expires: time.Now().Add(time.Hour), Releases: []Release{target}}, key
}
func TestSignedChannel(t *testing.T) {
	f, k := fixture(t)
	key := k.Public().(ed25519.PublicKey)
	b, _ := Sign(f, k)
	got, err := Verify(b, key, "preview", 4, time.Now())
	if err != nil || got.Next("1.5.0-rc.80") == nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		channel string
		rev     int
		now     time.Time
	}{{"stable", 1, time.Now()}, {"preview", 5, time.Now()}, {"preview", 1, time.Now().Add(time.Hour * 2)}} {
		if _, err := Verify(b, key, bad.channel, bad.rev, bad.now); err == nil {
			t.Fatal("invalid feed accepted")
		}
	}
	b[len(b)/2] ^= 1
	if _, err := Verify(b, key, "preview", 0, time.Now()); err == nil {
		t.Fatal("tampered feed")
	}
	f.Releases[0].Withdrawn = true
	if f.Next("1.5.0-rc.80") != nil {
		t.Fatal("withdrawn")
	}
	f.Releases[0].Withdrawn = false
	if f.Next("1.5.0-rc.80+local") != nil {
		t.Fatal("unknown build")
	}
	f.Channel = "stable"
	b, _ = Sign(f, k)
	if _, err := Verify(b, key, "stable", 0, time.Now()); err == nil {
		t.Fatal("preview on stable")
	}
}
func TestRefresh(t *testing.T) {
	f, k := fixture(t)
	b, _ := Sign(f, k)
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("If-None-Match") == "v4" {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", "v4")
		w.Write(b)
	}))
	defer srv.Close()
	c := &Cache{Source: Source{URL: srv.URL, Key: k.Public().(ed25519.PublicKey), Channel: "preview", HTTP: srv.Client()}}
	for range 2 {
		if err := c.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	c.attempt = time.Time{}
	if err := c.Check(context.Background()); err != nil || calls != 2 {
		t.Fatal(err)
	}
	snap := c.Snapshot()
	if snap.Stale || snap.Feed.Next("1.5.0-rc.80") == nil {
		t.Fatal("missing")
	}
	if raw, _ := json.Marshal(snap.Feed); len(raw) > 128<<10 {
		t.Fatal("oversize")
	}
}

func TestPinnedChartAndReplayAcrossRestart(t *testing.T) {
	f, k := fixture(t)
	chart := []byte("fixture chart")
	f.Releases[0].Chart = Hash(chart)
	b, _ := Sign(f, k)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/channel/cluster-desk-1.5.0-rc.100.tgz":
			w.Write(chart)
		case "/channel/preview.json":
			old := f
			old.Revision--
			raw, _ := Sign(old, k)
			w.Write(raw)
		case "/redirect":
			http.Redirect(w, r, "/channel/preview.json", 302)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Cache{Source: Source{URL: srv.URL + "/channel/preview.json", Key: k.Public().(ed25519.PublicKey), Channel: "preview", HTTP: srv.Client()}}
	if err := c.Restore(b); err != nil {
		t.Fatal(err)
	}
	if c.Check(t.Context()) == nil || !c.Snapshot().Stale || c.Snapshot().Feed.Revision != f.Revision {
		t.Fatal("accepted a replay")
	}
	r := f.Releases[0]
	if got, e := c.Chart(t.Context(), r); e != nil || string(got) != string(chart) {
		t.Fatal("chart not verified", e)
	}
	r.Chart = Hash([]byte("changed"))
	if _, e := c.Chart(t.Context(), r); e == nil {
		t.Fatal("chart substitution")
	}
}

func TestOnlyOperatorConfiguredHTTPSOrigins(t *testing.T) {
	_, k := fixture(t)
	key := base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
	for _, u := range []string{"http://lab/feed", "https://user:pass@lab/feed", "https://lab/feed?other=1", "https://lab/feed#unsafe", "https:///feed"} {
		if _, e := NewSource(u, "preview", key); e == nil {
			t.Fatal("accepted", u)
		}
	}
	src, e := NewSource("https://lab.example/feed", "preview", key)
	if e != nil || src.HTTP.CheckRedirect(nil, nil) == nil {
		t.Fatal("redirect policy")
	}
}
