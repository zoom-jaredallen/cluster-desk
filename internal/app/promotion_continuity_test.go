package app

import (
	"net/http"
	"testing"
)

func TestPromotionStatusRace(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.selection()
	try := func(id string) promotionReport {
		r := f.report(http.MethodPost, "production/promotions/review", in, 200)
		if r.Phase != "reviewed" {
			t.Fatalf("unexpected review blockers %v", r.Blockers)
		}
		input := in
		input.RequestID, input.ReviewID, input.Confirmation = id, r.ReviewID, r.Confirmation
		return f.report(http.MethodPost, "production/promotions/apply", input, 200)
	}
	client := f.upstream.Client()
	transport := client.Transport
	client.Transport = federationTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPatch && r.URL.Query().Get("dryRun") == "" {
			f.mu.Lock()
			f.deps["production"].ResourceVersion = "after-status"
			f.mu.Unlock()
		}
		return transport.RoundTrip(r)
	})
	if rejected := try("stale"); rejected.Phase != "failed" || f.writes != 0 {
		t.Fatalf("unexpected stale outcome %s, writes %d", rejected.Phase, f.writes)
	}
	client.Transport = transport
	f.restart()
	if fresh := try("fresh"); fresh.Phase != "verified" || f.writes != 1 {
		t.Fatalf("fresh review failed after status race %s", fresh.Phase)
	}
}

func TestPromotionReceiptAfterRename(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.selection()
	r := f.report(http.MethodPost, "production/promotions/review", in, 200)
	in.RequestID, in.ReviewID, in.Confirmation = "original", r.ReviewID, r.Confirmation
	f.report(http.MethodPost, "production/promotions/apply", in, 200)
	f.server.ClusterName = "New display label"
	f.restart()
	rec := f.report(http.MethodGet, "production/promotions/operations/original", promotionInput{}, 200)
	if !rec.CanReverse || rec.Phase != "verified" {
		t.Fatal("rename lost receipt or reversal")
	}
}

func TestPromotionGitStackExport(t *testing.T) {
	f := newPromotionFixture(t)
	f.deps["production"].Labels = map[string]string{"kustomize.toolkit.fluxcd.io/name": "apps", "kustomize.toolkit.fluxcd.io/namespace": "flux", stackNameKey: "notes"}
	in := f.selection()
	r := f.report(http.MethodPost, "production/promotions/review", in, 200)
	if r.Phase != "blocked" || r.Owner != "flux-stack" || r.ReviewID != "" || r.ProposedImage == "" || r.Source == nil || f.writes != 0 {
		t.Fatalf("unexpected handoff %q %q", r.Phase, r.Owner)
	}
}
