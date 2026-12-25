package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
)

// Rows newer than the continuation must not be decoded or affect an older page.
func TestActivityContinuationWindow(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	when := time.Unix(1727000000, 4321).UTC()
	put := func(id, actor string, when time.Time) string {
		t.Helper()
		e := ActivityEntry{Actor: actor, Time: when, RequestID: id}
		key := activityKey(e, "private-storage-"+id)
		deskOK(t, s.Activity.db.Update(func(tx state.Tx) error {
			return putRecord(tx, state.Activity, key, e)
		}))
		return key
	}
	put("first", "local", when.Add(-time.Nanosecond))
	put("second", "local", when)
	anchor := put("third", "local", when)
	put("zzfourth", "local", when)
	first := readActivity(t, h, "?limit=2", 200)
	if len(first.Items) != 2 || first.Items[1].RequestId != "third" || first.Next == "" {
		t.Fatal(first)
	}
	raw, err := base64.RawURLEncoding.DecodeString(first.Next)
	deskOK(t, err)
	if bytes.Contains(raw, []byte("private-storage")) {
		t.Fatal("cursor exposed storage key")
	}
	// Equal timestamps must seek just above every possible suffix and resume
	// at the visible, exact anchor, including after another insert.
	put("fifth", "local", when.Add(time.Nanosecond))
	put("zz", "local", when)
	deskOK(t, s.Activity.db.Update(func(tx state.Tx) error {
		return tx.Put(state.Activity, activityKey(ActivityEntry{Time: when.Add(time.Second)}, "unrelated"), []byte("{"))
	}))
	query := "?limit=2&cursor=" + first.Next
	next := readActivity(t, h, query, 200)
	if len(next.Items) != 2 || next.Items[0].RequestId != "second" || next.Items[1].RequestId != "first" || next.Next != "" {
		t.Fatal(next)
	}
	put("third", "other", when)
	readActivity(t, h, query, 409)
	deskOK(t, s.Activity.db.Update(func(tx state.Tx) error {
		return tx.Delete(state.Activity, anchor)
	}))
	readActivity(t, h, query, 409)
}

func TestActivityLegacyContinuation(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	var key string
	deskOK(t, s.Activity.db.Update(func(tx state.Tx) error {
		for i := range 3 {
			e := ActivityEntry{Actor: "local", Time: time.Unix(int64(i), 0).UTC(), RequestID: fmt.Sprint(i)}
			key = activityKey(e, e.RequestID)
			if err := putRecord(tx, state.Activity, key, e); err != nil {
				return err
			}
		}
		return nil
	}))
	data, _ := json.Marshal([]any{"local", false, nil, nil, key})
	sum := sha256.Sum256(data)
	legacy := base64.RawURLEncoding.EncodeToString(sum[:])
	next := readActivity(t, h, "?limit=1&cursor="+legacy, 200)
	if len(next.Items) != 1 || next.Items[0].RequestId != "1" || len(next.Next) <= len(legacy) {
		t.Fatal("legacy cursor did not upgrade", next)
	}
}

func BenchmarkActivityCursor(b *testing.B) {
	for _, sparse := range []bool{false, true} {
		name, lastPage, anchor := "dense", 100, 100
		if sparse {
			name, lastPage, anchor = "sparse", 10, 1000
		}
		b.Run(name, func(b *testing.B) {
			db, err := state.Open(filepath.Join(b.TempDir(), "a.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			a := Activity{db: db}
			var key string
			err = db.Update(func(tx state.Tx) error {
				for i := range 10000 {
					item := ActivityEntry{Time: time.Unix(int64(i), 0).UTC(), Actor: "local", RequestID: fmt.Sprint(i), Resource: "demo", Action: "POST /api/v1/dns/apply", Status: 200}
					if sparse && i%10 != 0 {
						item.Resource = "miss"
					}
					k := activityKey(item, item.RequestID)
					if i == anchor {
						key = k
					}
					if err := putRecord(tx, state.Activity, k, item); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				b.Fatal(err)
			}
			q := activityQuery{actor: "local", limit: 100}
			if sparse {
				resource := "demo"
				q.resource = &resource
			}
			for _, page := range []int{1, lastPage} {
				if page == lastPage {
					q.cursor = q.token(key)
				}
				b.Run(fmt.Sprint(page), func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						p, err := a.read(b.Context(), q)
						if err != nil || len(p.Items) != 100 {
							b.Fatal(err, len(p.Items))
						}
					}
				})
			}
		})
	}
}

func TestActivityCursorBindsHistoryFilters(t *testing.T) {
	key := activityKey(ActivityEntry{Time: time.Now()}, "private-row")
	original := activityQuery{actor: "local", category: "certificate", certificateUID: "leaf-1"}
	for _, changed := range []activityQuery{
		{actor: "local", category: "certificate", certificateUID: "leaf-2"},
		{actor: "local", category: "other", certificateUID: "leaf-1"},
		{actor: "local"},
	} {
		if original.token(key) == changed.token(key) {
			t.Fatal("cursor did not bind history filters")
		}
	}
}

func TestActivityInvalidSeekHints(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	at := time.Unix(1700000000, 10).UTC()
	for i := range 3 {
		deskOK(t, s.Activity.record(ActivityEntry{Time: at.Add(time.Duration(i)), Actor: "local"}))
	}
	cursor := readActivity(t, h, "?limit=1", 200).Next
	readActivity(t, h, "?cursor="+cursor, 400)
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	deskOK(t, err)
	if len(raw) != cursorTimeBytes+sha256.Size {
		t.Fatal("missing seek hint")
	}
	// A valid time for a different row cannot substitute for a matching ID.
	raw[cursorTimeBytes-1]--
	readActivity(t, h, "?limit=1&cursor="+base64.RawURLEncoding.EncodeToString(raw), 409)
	raw[8] = 0xff // nanoseconds outside the legal range
	readActivity(t, h, "?limit=1&cursor="+base64.RawURLEncoding.EncodeToString(raw), 400)
}
