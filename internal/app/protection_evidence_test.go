package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
)

func evidenceRecord(now time.Time, claim string) protectionRecord {
	return protectionRecord{
		Scope:            applicationScope{Cluster: "cluster", NamespaceUID: "ns"},
		Manifest:         protectionManifest{Workload: protectionRef{UID: "work"}, Claim: &protectionClaim{UID: claim}},
		SourceGeneration: 8, Request: protectionRequest{Action: "restore"}, State: "complete", RehearsalPodUID: "pod", PointAt: now.Add(-time.Hour), Finished: now.Add(-time.Minute), Bytes: protectionBytes{Snapshot: strings.Repeat("a", 64), Tree: strings.Repeat("b", 64)}}
}

func receiptFixture(t testing.TB) (*Server, []string) {
	t.Helper()
	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := protectionNow()
	ids := make([]string, protectionLimit)
	err = db.Update(func(tx state.Tx) error {
		for i := range ids {
			ids[i] = fmt.Sprintf("claim-%03d", i)
			rec := evidenceRecord(now, ids[i])
			rec.Request.RequestID = fmt.Sprintf("%032x", i)
			buf, err := json.Marshal(rec)
			if err != nil {
				return err
			}
			if err := tx.Put(state.Meta, protectionPrefix+rec.Request.RequestID, buf); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Server{Desk: &Desk{db: db}, Cluster: &kube.Connection{Base: "cluster"}}, ids
}

func BenchmarkProtectionEvidence(b *testing.B) {
	s, ids := receiptFixture(b)
	for _, n := range []int{1, 8, 32} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				decision := s.protectionFor("ns", "work", 8, n)
				for _, id := range ids[:n] {
					if !decision.verified(b.Context(), id) {
						b.Fatal("missing evidence")
					}
				}
			}
		})
	}
}

// Frozen truth conditions from e8a302b verifiedProtection, independent of
// the batched reader and its lookup implementation.
func originalProof(r protectionRecord, uid string, now time.Time) bool {
	return r.Scope.Cluster == "cluster" && r.Scope.NamespaceUID == "ns" &&
		r.Manifest.Workload.UID == "work" && r.Manifest.Claim != nil && r.Manifest.Claim.UID == uid &&
		r.Request.Action == "restore" && r.State == "complete" && r.Bytes.valid() && r.RehearsalPodUID != "" &&
		r.SourceGeneration == 8 && !r.PointAt.IsZero() && !r.PointAt.After(r.Finished) &&
		now.Sub(r.PointAt) <= 7*24*time.Hour && !r.Finished.After(now) && now.Sub(r.Finished) <= 7*24*time.Hour
}

func TestReceiptPredicateParity(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scope := evidenceScope{"cluster", "ns", "work", 8}
	for name, edit := range map[string]func(*protectionRecord){
		"eligible":            func(r *protectionRecord) {},
		"other cluster":       func(r *protectionRecord) { r.Scope.Cluster = "other" },
		"replaced namespace":  func(r *protectionRecord) { r.Scope.NamespaceUID = "new" },
		"replaced deployment": func(r *protectionRecord) { r.Manifest.Workload.UID = "new" },
		"missing claim":       func(r *protectionRecord) { r.Manifest.Claim = nil },
		"replaced claim":      func(r *protectionRecord) { r.Manifest.Claim.UID = "new" },
		"generation":          func(r *protectionRecord) { r.SourceGeneration++ },
		"backup":              func(r *protectionRecord) { r.Request.Action = "backup" },
		"interrupted":         func(r *protectionRecord) { r.State = "running" },
		"snapshot":            func(r *protectionRecord) { r.Bytes.Snapshot = "invalid" },
		"tree":                func(r *protectionRecord) { r.Bytes.Tree = "" },
		"rehearsal":           func(r *protectionRecord) { r.RehearsalPodUID = "" },
		"zero":                func(r *protectionRecord) { r.PointAt = time.Time{} },
		"inverted":            func(r *protectionRecord) { r.PointAt = now },
		"future":              func(r *protectionRecord) { r.Finished = now.Add(time.Nanosecond) },
		"old":                 func(r *protectionRecord) { r.PointAt = now.Add(-7*24*time.Hour - time.Nanosecond) },
		"inclusive":           func(r *protectionRecord) { r.PointAt = now.Add(-7 * 24 * time.Hour); r.Finished = now },
	} {
		t.Run(name, func(t *testing.T) {
			r := evidenceRecord(now, "claim")
			edit(&r)
			row, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Update(func(tx state.Tx) error {
				if err := tx.Put(state.Meta, protectionPrefix+"broken", []byte("{")); err != nil {
					return err
				}
				return tx.Put(state.Meta, protectionPrefix+"row", row)
			}); err != nil {
				t.Fatal(err)
			}
			want := originalProof(r, "claim", now)
			single := readVerifiedClaims(t.Context(), db, scope, now, "claim", false)
			group := readVerifiedClaims(t.Context(), db, scope, now, "another", true)
			if (single.first == "claim") != want || group.others["claim"] != want {
				t.Fatalf("single=%v group=%v want=%t", single, group, want)
			}
		})
	}
}

func TestEvidenceCannotCombineTransactions(t *testing.T) {
	s, ids := receiptFixture(t)
	d := s.protectionFor("ns", "work", 8, 2)
	if !d.verified(t.Context(), ids[0]) {
		t.Fatal("missing initial evidence")
	}
	done := make(chan error, 1)
	go func() {
		done <- s.Desk.db.Update(func(tx state.Tx) error {
			if err := tx.Delete(state.Meta, protectionPrefix+fmt.Sprintf("%032x", 0)); err != nil {
				return err
			}
			raw, err := json.Marshal(evidenceRecord(protectionNow(), "replacement"))
			if err != nil {
				return err
			}
			return tx.Put(state.Meta, protectionPrefix+"replacement", raw)
		})
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if d.verified(t.Context(), "replacement") {
		t.Fatal("mixed disjoint views")
	}
	next := s.protectionFor("ns", "work", 8, 2)
	if next.verified(t.Context(), ids[0]) || !next.verified(t.Context(), "replacement") {
		t.Fatal("did not refresh evidence")
	}
	s.Desk.db = &countedJournal{Store: s.Desk.db, fail: true}
	failed := s.protectionFor("ns", "work", 8, 2)
	if failed.verified(t.Context(), ids[1]) || failed.verified(t.Context(), ids[2]) {
		t.Fatal("partial read authorized claims")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if next.verified(ctx, "replacement") {
		t.Fatal("canceled decision accepted")
	}
}
