package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/state"
)

// Fail after the callback, before commit. The real database must roll
// back both the reservation head and every modified receipt together.
type promotionCommitProbe struct {
	state.Store
	updates, failAt int
}

func (p *promotionCommitProbe) Update(fn func(state.Tx) error) error {
	return p.Store.Update(func(tx state.Tx) error {
		p.updates++
		if err := fn(tx); err != nil {
			return err
		}
		if p.updates == p.failAt {
			return syscall.ENOSPC
		}
		return nil
	})
}

func (f *promotionFixture) reviewedInput(in promotionInput, id string) promotionInput {
	f.t.Helper()
	review := f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "reviewed" {
		f.t.Fatal("review unavailable")
	}
	in.RequestID, in.ReviewID, in.Confirmation = id, review.ReviewID, review.Confirmation
	return in
}

func TestPromotionReservationFailure(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.reviewedInput(f.selection(), "reservation")
	f.engine.db = &promotionCommitProbe{Store: f.engine.db, failAt: 1}
	f.run(http.MethodPost, "production/promotions/apply", in, "", 503)
	f.restart()
	f.run(http.MethodGet, "production/promotions/operations/reservation", promotionInput{}, "", 404)
	if f.writes != 0 {
		t.Fatal("failed reservation submitted")
	}
	// A fresh review can claim the exact same generation and request ID.
	next := f.reviewedInput(f.selection(), in.RequestID)
	if f.report(http.MethodPost, "production/promotions/apply", next, 200).Phase != "verified" || f.writes != 1 {
		t.Fatal("orphaned reservation head")
	}
}

func TestPromotionCommitRecovery(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.reviewedInput(f.selection(), "original")
	for i := range 2 {
		if i == 1 {
			in = f.reviewedInput(promotionInput{DestinationID: in.DestinationID, Name: in.Name, UID: in.UID, Container: in.Container, ReverseOf: in.RequestID}, "reversal")
		}
		f.engine.db = &promotionCommitProbe{Store: f.engine.db, failAt: 2}
		result := f.report(http.MethodPost, "production/promotions/apply", in, 200)
		if result.Phase != "unconfirmed" || result.CanReverse || f.writes != i+1 {
			t.Fatal("ambiguous commit reported as confirmed")
		}
		f.restart()
		receipt := f.report(http.MethodGet, "production/promotions/operations/"+in.RequestID, promotionInput{}, 200)
		if receipt.Phase != "verified" || receipt.RequestID != in.RequestID {
			t.Fatal("receipt did not reconcile")
		}
		f.report(http.MethodPost, "production/promotions/apply", in, 200)
		if f.writes != i+1 {
			t.Fatal("reconciliation repeated an upstream write")
		}
	}
	f.restart()
	f.checkReversalHistory()
}

func (f *promotionFixture) checkReversalHistory() {
	t := f.t
	t.Helper()
	links := map[string]promotionRecord{}
	deskOK(t, f.engine.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, promotionJournal, func(key string, raw []byte) error {
			var rec promotionRecord
			if err := json.Unmarshal(raw, &rec); err != nil {
				return err
			}
			if !strings.HasSuffix(key, "/"+rec.ID) {
				t.Fatal("receipt ID mismatch")
			}
			links[rec.ID] = rec
			return nil
		})
	}))
	if len(links) != 2 || links["original"].ReversedBy != "reversal" || links["reversal"].ReverseOf != "original" {
		t.Fatal("incomplete reversal history")
	}
}

func TestPromotionReviewBound(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.reviewedInput(f.selection(), "expired")
	for range 127 {
		f.reviewedInput(f.selection(), "unused")
	}
	f.run(http.MethodPost, "production/promotions/review", f.selection(), "", 429)
	f.engine.mu.Lock()
	old := f.engine.reviews[in.ReviewID]
	old.Expires = time.Now().Add(-time.Minute)
	f.engine.reviews[in.ReviewID] = old
	f.engine.mu.Unlock()
	f.run(http.MethodPost, "production/promotions/apply", in, "", 409)
	f.reviewedInput(f.selection(), "replacement")
	if len(f.engine.reviews) != 128 || f.writes != 0 {
		t.Fatal("review bound or expiration failed")
	}
}

// Exercise a second, independently reviewed attempt while the first is
// waiting for Kubernetes to accept its patch.
func TestPromotionConcurrentSubmission(t *testing.T) {
	f := newPromotionFixture(t)
	first := f.reviewedInput(f.selection(), "first")
	other := f.reviewedInput(f.selection(), "other")
	upstream := f.upstream.Client()
	base := upstream.Transport
	attempted := false
	upstream.Transport = federationTestTransport(func(r *http.Request) (*http.Response, error) {
		if !attempted && r.Method == http.MethodPatch && r.URL.Query().Get("dryRun") == "" {
			attempted = true
			f.run(http.MethodPost, "production/promotions/apply", other, "", 409)
		}
		return base.RoundTrip(r)
	})
	out := f.report(http.MethodPost, "production/promotions/apply", first, 200)
	if !attempted || out.Phase != "verified" || f.writes != 1 {
		t.Fatal("concurrent apply escaped the lifecycle lock")
	}
}

// Exercise the whole quiesced database, including records excluded from the
// portable settings archive. No live installation or shared volume is used.
func TestPromotionWholeDatabaseRestore(t *testing.T) {
	f := newPromotionFixture(t)
	original := f.reviewedInput(f.selection(), "original")
	f.report(http.MethodPost, "production/promotions/apply", original, 200)
	reverse := f.reviewedInput(promotionInput{
		DestinationID: original.DestinationID, Name: original.Name, UID: original.UID,
		Container: original.Container, ReverseOf: original.RequestID,
	}, "reversal")
	f.report(http.MethodPost, "production/promotions/apply", reverse, 200)
	f.checkReversalHistory()
	deskOK(t, f.engine.db.Update(func(tx state.Tx) error {
		return tx.Put(state.Settings, "unrelated", []byte("retained"))
	}))
	t.Setenv("CLUSTERDESK_PROMOTIONS", "false")
	source := f.dbPath
	deskOK(t, f.server.Desk.Close())
	f.server.Desk = nil
	snapshot, err := os.ReadFile(source)
	deskOK(t, err)
	f.dbPath = filepath.Join(t.TempDir(), "restored.db")
	deskOK(t, os.WriteFile(f.dbPath, snapshot, 0600))
	f.restart()
	deskOK(t, f.engine.db.Check())
	f.checkReversalHistory()
	deskOK(t, f.engine.db.View(func(tx state.Tx) error {
		if string(tx.Get(state.Settings, "unrelated")) != "retained" {
			t.Fatal("restored database lost unrelated state")
		}
		return nil
	}))
	for _, id := range []string{"original", "reversal"} {
		report := f.report(http.MethodGet, "production/promotions/operations/"+id, promotionInput{}, 200)
		if report.RequestID != id {
			t.Fatal("receipt identity changed during recovery")
		}
	}
	f.checkReversalHistory()
	after, err := os.ReadFile(source)
	deskOK(t, err)
	if !bytes.Equal(after, snapshot) || f.writes != 2 {
		t.Fatal("recovery modified the source or replayed an operation")
	}
}
