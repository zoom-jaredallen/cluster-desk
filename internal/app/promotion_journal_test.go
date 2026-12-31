package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
)

func TestPromotionJournalMeasurements(t *testing.T) {
	f := newPromotionFixture(t)
	type snapshot struct {
		records, keys, bytes, heads, largest int
		file                                 int64
		hash                                 string
	}
	observe := func() snapshot {
		h := sha256.New()
		var n snapshot
		err := f.server.Desk.db.View(func(tx state.Tx) error {
			return tx.EachPrefix(state.Meta, "promotion", func(k string, v []byte) error {
				if strings.HasPrefix(k, promotionJournal) {
					n.records++
					n.largest = max(n.largest, len(k)+len(v))
				} else if strings.HasPrefix(k, promotionHeads) {
					n.heads += len(k) + len(v)
				}
				n.keys++
				h.Write([]byte(k))
				h.Write(v)
				n.bytes += len(k) + len(v)
				return nil
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(f.dbPath)
		if err != nil {
			t.Fatal(err)
		}
		n.file = st.Size()
		n.hash = fmt.Sprintf("%x", h.Sum(nil))
		return n
	}
	measure := func() {
		n := observe()
		t.Logf("operations=%d entries=%d record-B=%d largest-B=%d head-B=%d database-B=%d available-B=%d", n.records, n.keys, n.bytes-n.heads, n.largest, n.heads, n.file, promotionAvailable(t, f.dbPath))
	}
	measure()
	var last string
	pairs := 5
	if os.Getenv("CLUSTERDESK_PROMOTION_DIAGNOSTIC") == "1" {
		pairs = 500
	}
	for i := range pairs {
		if i > 0 && i%50 == 0 {
			f.restart()
		}
		in := f.selection()
		for j := range 2 {
			if j == 1 {
				in = promotionInput{DestinationID: in.DestinationID, Name: in.Name, UID: in.UID, Container: in.Container, ReverseOf: last}
			}
			review := f.report(http.MethodPost, "production/promotions/review", in, 200)
			if review.Phase != "reviewed" {
				t.Fatal(review.Blockers)
			}
			last = fmt.Sprintf("operation-%d-%d", i, j)
			in.RequestID, in.ReviewID, in.Confirmation = last, review.ReviewID, review.Confirmation
			applied := f.report(http.MethodPost, "production/promotions/apply", in, 200)
			if applied.Phase != "verified" {
				t.Fatal(applied.Phase)
			}
			if j == 1 && (i == 4 || i == 49) {
				measure()
			}
		}
	}
	if pairs > 5 {
		measure()
	}
	before := observe()
	counter := &promotionCommitProbe{Store: f.engine.db}
	f.engine.db = counter
	for _, id := range []string{"operation-0-0", last} {
		for range 25 {
			out := f.report(http.MethodGet, "production/promotions/operations/"+id, promotionInput{}, 200)
			if out.RequestID != id {
				t.Fatal("wrong receipt")
			}
		}
	}
	if before != observe() || before.records != 2*pairs || f.writes != 2*pairs || counter.updates != 0 {
		t.Fatal("receipt reads changed storage or repeated submission")
	}
}

// The cluster may acknowledge a patch just as the owning stack's journal
// becomes unavailable. Recovery must reconcile the original component once.
func TestPromotionInterruptedStack(t *testing.T) {
	f := newPromotionFixture(t)
	target := f.deps["production"]
	target.Labels = map[string]string{stackNameKey: "notes", stackComponentKey: "web"}
	target.Annotations = map[string]string{stackOwnerKey: "owner", stackOperationKey: "created"}
	in := f.selection()
	image := target.Spec.Template.Spec.Containers[0].Image
	nsID := "ns-production"
	cluster := sgDigest([]string{f.server.Cluster.Base, "", "local", "production", nsID})
	key := stackJournal + cluster + "/" + sgDigest([]string{"local", ""}) + "/fixture"
	head := stackHeads + cluster + "/notes"
	run := stackRun{ID: "fixture", Owner: "owner", NamespaceUID: nsID, Phase: "ready",
		Draft: stackDraft{Name: "notes", Namespace: "production", Components: []client.ComponentSpec{
			{Id: "web", Name: in.Name, Container: in.Container, Image: image, Deployment: &client.ImageDeploymentDraftV1{Image: image}},
			{Id: "worker", Image: "unaffected"},
		}},
		Steps: []stackStep{{Marker: "created", Submitted: true, StackStep: client.StackStep{Kind: "Deployment", UID: in.UID, ComponentId: "web"}}},
	}
	link := func(tx state.Tx) error { return tx.Put(state.Meta, head, []byte(key)) }
	deskOK(t, f.server.Desk.db.Update(func(tx state.Tx) error {
		if err := link(tx); err != nil {
			return err
		}
		return putRecord(tx, state.Meta, key, run)
	}))
	check := func(expected string) {
		t.Helper()
		var live stackRun
		deskOK(t, f.server.Desk.db.View(func(tx state.Tx) error { return json.Unmarshal(tx.Get(state.Meta, key), &live) }))
		web := live.Draft.Components[0]
		if web.Image != expected || web.Deployment.Image != expected || live.Draft.Components[1].Image != "unaffected" {
			t.Fatal("stack image mismatch or sibling changed")
		}
	}
	review := f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "reviewed" {
		t.Fatal(review.Blockers)
	}
	in.RequestID, in.ReviewID, in.Confirmation = "stack-original", review.ReviewID, review.Confirmation
	upstream := f.upstream.Client()
	transport := upstream.Transport
	upstream.Transport = federationTestTransport(func(r *http.Request) (*http.Response, error) {
		resp, err := transport.RoundTrip(r)
		if r.Method == http.MethodPatch && r.URL.Query().Get("dryRun") == "" {
			deskOK(t, f.server.Desk.db.Update(func(tx state.Tx) error { return tx.Delete(state.Meta, head) }))
		}
		return resp, err
	})
	partial := f.report(http.MethodPost, "production/promotions/apply", in, 200)
	if partial.Phase != "unconfirmed" || partial.CanReverse || f.writes != 1 {
		t.Fatalf("missing interruption %s", partial.Phase)
	}
	check(image)
	upstream.Transport = transport
	f.restart()
	deskOK(t, f.server.Desk.db.Update(link))
	receipt := f.report(http.MethodGet, "production/promotions/operations/stack-original", promotionInput{}, 200)
	if receipt.Phase != "verified" || f.writes != 1 {
		t.Fatal("failed to reconcile stack")
	}
	check(review.ProposedImage)
	reverse := promotionInput{DestinationID: in.DestinationID, Name: in.Name, UID: in.UID, Container: in.Container, ReverseOf: in.RequestID}
	restore := f.report(http.MethodPost, "production/promotions/review", reverse, 200)
	if restore.Phase != "reviewed" {
		t.Fatal(restore.Blockers)
	}
	reverse.RequestID, reverse.ReviewID, reverse.Confirmation = "restore-stack", restore.ReviewID, restore.Confirmation
	restored := f.report(http.MethodPost, "production/promotions/apply", reverse, 200)
	if restored.Phase != "verified" || f.writes != 2 {
		t.Fatal("restore failed")
	}
	check(image)
}
