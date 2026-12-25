package app

import (
	"context"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

// Legacy test fixtures inspect the complete audit trail. A failed read is
// always a test failure, never an empty history.
func (a *Activity) list(actor string, all bool) []ActivityEntry {
	page, err := a.read(context.Background(), activityQuery{actor: actor, all: all})
	if err != nil {
		panic(err)
	}
	return page.Items
}

func TestHistoryCategoryBeforePaging(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	deskOK(t, s.Desk.db.Update(func(tx state.Tx) error {
		for i := 0; i < 250; i++ {
			e := ActivityEntry{Time: time.Unix(int64(10000+i), 0), Namespace: "lab", Resource: "leaf", Actor: "local", RequestID: deskID(), Action: "POST other"}
			switch i {
			case 0, 1:
				e.Action = "Marketplace installation ready"
			case 2:
				e.Action = "POST /api/v1/security-groups/rollout"
			case 3:
				e.Action = "Marketplace remove ready"
				e.Actor = "other"
			case 4:
				e.CertificateUID = "current"
			default:
				e.CertificateUID = "old"
			}
			if err := putRecord(tx, state.Activity, activityKey(e, e.RequestID), e); err != nil {
				return err
			}
		}
		return nil
	}))
	const path = "?limit=1&category=marketplace"
	page := readActivity(t, h, path, 200)
	if len(page.Items) != 1 || page.Items[0].Actor != "local" || page.Next == "" {
		t.Fatal(page)
	}
	cursor := "&cursor=" + url.QueryEscape(page.Next)
	next := readActivity(t, h, path+cursor, 200)
	if len(next.Items) != 1 || next.Next != "" || next.Items[0].RequestId == page.Items[0].RequestId {
		t.Fatal(next)
	}
	readActivity(t, h, "?limit=1"+cursor, 409)
	for _, bad := range []string{"rollouts", "unknown", "", "marketplace&category=marketplace"} {
		readActivity(t, h, "?category="+bad, 400)
	}
	q := activityQuery{actor: "local", category: "certificates", certificateUID: "current"}
	entries, warn := s.Activity.history(t.Context(), q)
	if warn != "" || len(entries) != 1 || entries[0].CertificateUID != "current" {
		t.Fatal(warn, len(entries))
	}
	q.certificateUID = ""
	entries, warn = s.Activity.history(t.Context(), q)
	if len(entries) != historyLimit || warn == "" {
		t.Fatal(warn, len(entries))
	}
	q.category = "rollouts"
	entries, warn = s.Activity.history(t.Context(), q)
	if warn != "" || len(entries) != 1 || entries[0].Action != "POST /api/v1/security-groups/rollout" {
		t.Fatal(warn, len(entries))
	}
}

func TestHistoryReadFailureRetainsRegistry(t *testing.T) {
	s := deskFixture(t)
	reg := sgRegistry{History: []client.SGHistory{{Subject: "independent"}}}
	check := func(ctx context.Context) {
		var sg client.SGState
		s.sgHistory(httptest.NewRequestWithContext(ctx, "GET", "/", nil), reg, &sg)
		if sg.HistoryWarning == "" || len(sg.History) != 1 || sg.History[0].Subject != "independent" {
			t.Fatal(sg)
		}
		if items, warn := s.Activity.history(ctx, activityQuery{actor: "local", category: "certificates"}); len(items) != 0 || warn == "" {
			t.Fatal(warn)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check(ctx)
	deskOK(t, s.Desk.db.Update(func(tx state.Tx) error { return tx.Put(state.Activity, "bad", []byte("{")) }))
	check(t.Context())
}
