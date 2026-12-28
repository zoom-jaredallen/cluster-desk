package app

import (
	"strings"
	"testing"
	"time"
)

func TestPromotionDescriptor(t *testing.T) {
	now := time.Now().UTC()
	d := promotionDescriptor{
		SourceID: "lab", Namespace: "stage", Name: "notes", UID: "workload-1",
		ResourceVersion: "1", Container: "main", Image: "registry.example/team/notes@sha256:" + strings.Repeat("a", 64),
		IndexDigest: "sha256:" + strings.Repeat("a", 64), Platforms: []string{"amd64", "arm64"},
		DestinationID: "other", ExpiresAt: now.Add(time.Minute).Format(time.RFC3339),
	}
	d.Proof = promotionProof(d)
	if !validPromotionDescriptor(d, "lab", "other", now, true) {
		t.Fatal("expected verified descriptor")
	}
	if validPromotionDescriptor(d, "lab", "different", now, true) || validPromotionDescriptor(d, "lab", "other", now.Add(2*time.Minute), true) {
		t.Fatal("accepted wrong audience or expired evidence")
	}
	d.ResourceVersion = "2"
	if validPromotionDescriptor(d, "lab", "other", now, true) {
		t.Fatal("accepted altered evidence")
	}
}

func TestPromotionBindings(t *testing.T) {
	e := promotionEvidence{Platforms: map[string]string{"amd64": "amd-digest", "arm64": "arm-digest"}}
	d := destinationSnapshot{Required: []string{"arm64"}}
	r := comparePromotion(promotionDescriptor{Platforms: []string{"amd64", "arm64"}}, d, e)
	if len(r.Blockers) != 0 || r.PlatformDigest != "arm-digest" || len(r.Retained) == 0 {
		t.Fatalf("ARM64 binding and retained destination configuration missing: %+v", r)
	}
	busy := d
	busy.Policy = []string{"Surge capacity is exhausted."}
	if r := comparePromotion(promotionDescriptor{Platforms: []string{"amd64", "arm64"}}, busy, promotionEvidence{}); strings.Join(r.Blockers, "") != busy.Policy[0] {
		t.Fatalf("incomplete platform evidence was reported as incompatibility: %+v", r)
	}
	delete(e.Platforms, "arm64")
	if r := comparePromotion(promotionDescriptor{Platforms: []string{"amd64", "arm64"}}, d, e); len(r.Blockers) != 1 {
		t.Fatalf("destination registry missing the required child: %+v", r)
	}
}

func TestPromotionOwnership(t *testing.T) {
	in := promotionInput{SourceID: "source", SourceNamespace: "source-ns", SourceName: "notes", SourceUID: "source-uid", SourceContainer: "main", DestinationID: "destination", Name: "notes", UID: "dest-uid", Container: "main", RequestID: "request-1", ReviewID: "12345678901234567890123456789012", Confirmation: "destination/target"}
	if err := validatePromotionInput("apply", "target", in); err != nil {
		t.Fatal(err)
	}
	in.Confirmation = "source/target"
	if err := validatePromotionInput("apply", "target", in); err == nil {
		t.Fatal("accepted confirmation for another cluster")
	}
}
