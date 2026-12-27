package client

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAutomationClient(t *testing.T) {
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.RequestURI())
		if r.Method == "POST" && r.Header.Get("X-ClusterDesk-Request") != "1" {
			t.Error("missing request guard")
		}
		fmt.Fprint(w, `{"state":"reviewed","metricsState":"current"}`)
	}))
	defer server.Close()
	c, err := New(server.URL, "", server.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	proposal := WorkloadProposalRequest{Name: "example"}
	policy := HorizontalChange{Action: "create", Target: CapacityTarget{Name: "example"}}
	if _, e := c.ReviewWorkloadProposal(ctx, "../../bad", proposal); e == nil {
		t.Fatal("accepted invalid namespace")
	}
	if _, e := c.WorkloadProposal(ctx, "garden", "../bad"); e == nil {
		t.Fatal("accepted invalid request ID")
	}
	if _, e := c.Autoscalers(ctx, "garden", "example&all=1"); e == nil {
		t.Fatal("invalid deployment")
	}
	if row, e := c.ReviewWorkloadProposal(ctx, "garden", proposal); e != nil || row.State != "reviewed" {
		t.Fatalf("review %v", e)
	}
	if _, e := c.ApplyWorkloadProposal(ctx, "garden", proposal); e != nil {
		t.Fatal(e)
	}
	if _, e := c.WorkloadProposal(ctx, "garden", "a-b_C"); e != nil {
		t.Fatal(e)
	}
	if row, e := c.Autoscalers(ctx, "garden", "example"); e != nil || row.MetricsState != "current" {
		t.Fatalf("autoscalers %v", e)
	}
	if _, e := c.ReviewAutoscaler(ctx, "garden", policy); e != nil {
		t.Fatal(e)
	}
	if _, e := c.ApplyAutoscaler(ctx, "garden", policy); e != nil {
		t.Fatal(e)
	}
	if _, err := c.WorkloadPublishing(ctx, "garden", "example", ""); err == nil {
		t.Fatal("missing deployment UID")
	}
	if _, err := c.WorkloadPublishing(ctx, "garden", "example", "uid&key"); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /api/v1/namespaces/garden/workload-proposals/review", "POST /api/v1/namespaces/garden/workload-proposals/apply", "GET /api/v1/namespaces/garden/workload-proposals/a-b_C", "GET /api/v1/namespaces/garden/autoscalers?deployment=example", "POST /api/v1/namespaces/garden/autoscalers/review", "POST /api/v1/namespaces/garden/autoscalers/apply", "GET /api/v1/namespaces/garden/workload-publishing/example?uid=uid%26key"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("paths %v", got)
	}
}
