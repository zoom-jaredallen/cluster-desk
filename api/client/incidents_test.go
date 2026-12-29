package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIncidentInboxClient(t *testing.T) {
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/api/v1/operations/incidents" || q.Get("namespace") != "lab" || q.Get("limit") != "25" || q.Get("continue") != "cursor+one" {
			t.Errorf("invalid scoped request %q", r.URL)
		}
		fmt.Fprint(w, `{"providerCoverage":"snapshot","items":[],"sources":[],"observedAt":"2026-12-26T12:00:00Z"}`)
	}))
	defer host.Close()
	c, err := New(host.URL, "", host.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Incidents(context.Background(), "lab", "cursor+one", 25)
	if err != nil || got.ProviderCoverage != "snapshot" {
		t.Fatalf("invalid response %+v %v", got, err)
	}
	if _, err := c.Incidents(context.Background(), "../outside", "", 0); err == nil {
		t.Fatal("invalid namespace")
	}
}

func TestIncidentInboxDeliveryClient(t *testing.T) {
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + alertDeliveryRoot + "delivery":
			fmt.Fprint(w, `{"state":"disabled"}`)
		case "POST " + alertDeliveryRoot + "rules/preview":
			fmt.Fprint(w, `{"metricState":"missing"}`)
		case "POST " + alertDeliveryRoot + "silences/review":
			fmt.Fprint(w, `{"reviewId":"one"}`)
		case "POST " + alertDeliveryRoot + "silences/receipt":
			fmt.Fprint(w, `{"state":"not-submitted"}`)
		case "POST " + alertDeliveryRoot + "silences/apply":
			fmt.Fprint(w, `{"state":"accepted"}`)
		default:
			t.Error("unknown delivery API")
		}
	}))
	defer host.Close()
	c, err := New(host.URL, "", host.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := c.AlertDelivery(t.Context()); err != nil || out.State != "disabled" {
		t.Fatal(out, err)
	}
	if out, err := c.PreviewAlertRule(t.Context(), AlertRuleRequest{Namespace: "lab", Minutes: 1, Threshold: 3}); err != nil || out.MetricState != "missing" {
		t.Fatal(out, err)
	}
	if out, err := c.ReviewAlertSilence(t.Context(), SilenceRequest{Fingerprint: "abc", Minutes: 5, Reason: "investigating"}); err != nil || out.ReviewId != "one" {
		t.Fatal(out, err)
	}
	if out, err := c.CheckAlertSilence(t.Context(), SilenceApply{ReviewId: "unused", Confirm: "DeskPodRestarts"}); err != nil || out.State != "not-submitted" {
		t.Fatal(out, err)
	}
	if out, err := c.ApplyAlertSilence(t.Context(), SilenceApply{ReviewId: "one", Confirm: "DeskPodRestarts"}); err != nil || out.State != "accepted" {
		t.Fatal(out, err)
	}
}
