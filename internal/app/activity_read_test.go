package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

func readActivity(t *testing.T, h http.Handler, query string, want int) client.ActivityReport {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/api/v1/activity"+query, nil))
	if w.Code != want {
		t.Fatalf("%s: got %d, want %d: %.180s", query, w.Code, want, w.Body.String())
	}
	var out client.ActivityReport
	deskOK(t, json.Unmarshal(w.Body.Bytes(), &out))
	if want == 200 && out.Items == nil {
		t.Fatal("missing items")
	}
	return out
}

func TestActivityReadScope(t *testing.T) {
	for _, mode := range []string{"disk", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			s := deskFixture(t)
			if mode == "legacy" {
				s.Activity = &Activity{}
			}
			h := s.Handler()
			when := time.Unix(1727000000, 0).UTC()
			add := func(actor, ns, resource, id string) {
				when = when.Add(time.Second)
				deskOK(t, s.Activity.record(ActivityEntry{Actor: actor, Namespace: ns, Resource: resource, RequestID: id, Time: when}))
			}
			const resource = "lab/a.example.test"
			const query = "?resource=lab%2Fa.example.test&namespace=&limit=2"
			add("local", "", resource, "first")
			add("local", "", resource, "second")
			add("local", "", resource, "third")
			add("local", "apps", resource, "wrong-scope")
			add("local", "", "lab/a.example.test.extra", "wrong-resource")
			add("other", "", resource, "hidden")
			all := readActivity(t, h, "", 200)
			if len(all.Items) != 5 || all.Next != "" || all.Items[0].RequestId != "wrong-resource" {
				t.Fatal(all)
			}
			page := readActivity(t, h, query, 200)
			if len(page.Items) != 2 || page.Next == "" || page.Items[0].RequestId != "third" || page.Items[1].RequestId != "second" {
				t.Fatal(page)
			}
			add("local", "", resource, "newer")
			cursor := "&cursor=" + url.QueryEscape(page.Next)
			next := readActivity(t, h, query+cursor, 200)
			if len(next.Items) != 1 || next.Next != "" || next.Items[0].RequestId != "first" {
				t.Fatal(next)
			}
			readActivity(t, h, "?limit=2"+cursor, 409)
			namespaced := readActivity(t, h, "?namespace=apps&limit=10", 200)
			if len(namespaced.Items) != 1 || namespaced.Next != "" || namespaced.Items[0].RequestId != "wrong-scope" {
				t.Fatal(namespaced)
			}
			if got := readActivity(t, h, "?resource=lab%2Fa.example.test", 200); len(got.Items) != 5 {
				t.Fatal(got)
			}
			for _, invalid := range []string{"?limit=0", "?limit=501", "?limit=bad", "?cursor=bad", "?namespace=a&namespace=b", "?resource=%zz"} {
				readActivity(t, h, invalid, 400)
			}
		})
	}
}

func TestActivityReadContinuationVisibility(t *testing.T) {
	a := &Activity{items: []ActivityEntry{{Actor: "operator"}, {Actor: "other"}, {Actor: "operator"}}}
	q := activityQuery{actor: "operator", all: true, limit: 1}
	page, err := a.read(t.Context(), q)
	if err != nil || len(page.Items) != 1 || page.Next == "" {
		t.Fatal(page, err)
	}
	q.cursor = page.Next
	q.all = false
	if _, err := a.read(t.Context(), q); err == nil {
		t.Fatal("cursor survived role change")
	}
	q.all = true
	q.actor = "someone-else"
	if _, err := a.read(t.Context(), q); err == nil {
		t.Fatal("cursor survived actor change")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.read(ctx, q); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestActivityReadCorrupt(t *testing.T) {
	s := deskFixture(t)
	deskOK(t, s.Activity.db.Update(func(tx state.Tx) error {
		for _, key := range []string{"newer", "newest"} {
			if err := putRecord(tx, state.Activity, key, ActivityEntry{Actor: "local", RequestID: key}); err != nil {
				return err
			}
		}
		return tx.Put(state.Activity, "corrupt", []byte("{"))
	}))
	h := s.Handler()
	if got := readActivity(t, h, "?limit=1", 200); len(got.Items) != 1 || got.Next == "" {
		t.Fatal(got)
	}
	readActivity(t, h, "?limit=10", 503)
	readActivity(t, h, "", 503)
}

type stalledActivityStore struct {
	state.Store
	started, release chan struct{}
}

func (s stalledActivityStore) View(f func(state.Tx) error) error {
	close(s.started)
	<-s.release
	return s.Store.View(f)
}

func TestActivityReadAllowsWriter(t *testing.T) {
	s := deskFixture(t)
	st := stalledActivityStore{s.Activity.db, make(chan struct{}), make(chan struct{})}
	s.Activity.db = st
	h := s.Handler()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://localhost/api/v1/activity?limit=10", nil))
	}()
	defer func() { close(st.release); <-done }()
	select {
	case <-st.started:
	case <-time.After(3 * time.Second):
		t.Fatal("read never started")
	}
	if !s.Activity.ready() {
		t.Fatal("read held readiness lock")
	}
	written := make(chan error, 1)
	go func() { written <- s.Activity.record(ActivityEntry{Actor: "local", Time: time.Now().UTC()}) }()
	select {
	case err := <-written:
		deskOK(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("read blocked writer")
	}
}

func BenchmarkActivityRead(b *testing.B) {
	db, err := state.Open(filepath.Join(b.TempDir(), "desk.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	a := &Activity{db: db}
	if err := db.Update(func(tx state.Tx) error {
		for i := range 10000 {
			e := ActivityEntry{Time: time.Unix(int64(i), 0).UTC(), Actor: "local", Resource: "lab/a.example.test", RequestID: fmt.Sprint(i), Action: "POST /api/v1/dns/apply", Status: 200}
			if err := putRecord(tx, state.Activity, activityKey(e, e.RequestID), e); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	b.Run("all", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(a.list("local", false)) != 10000 {
				b.Fatal("missing entries")
			}
		}
	})

	b.Run("dns", func(b *testing.B) {
		resource, namespace := "lab/a.example.test", ""
		q := activityQuery{actor: "local", resource: &resource, namespace: &namespace, limit: 10}
		b.ReportAllocs()
		for b.Loop() {
			if page, err := a.read(b.Context(), q); err != nil || len(page.Items) != 10 || page.Next == "" {
				b.Fatal("missing entries", err)
			}
		}
	})
}
