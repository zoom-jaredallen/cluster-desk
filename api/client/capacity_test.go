package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCapacityPlanClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/operations/capacity":
			query := r.URL.Query()
			if query.Get("limit") != "10" || query.Get("metrics") != "true" || query.Get("continue") != "next+/=" {
				t.Errorf("incorrect inventory query %s", r.URL)
			}
			fmt.Fprint(w, `{"outcome":"snapshot","next":"page"}`)
		case "POST /api/v1/namespaces/lab/operations/capacity/preview":
			var draft CapacityDraft
			if r.Header.Get("X-ClusterDesk-Request") != "1" || json.NewDecoder(r.Body).Decode(&draft) != nil || draft.Replicas == nil || *draft.Replicas != 2 || draft.Requests["cpu"] != "1" {
				t.Error("incorrect request or draft")
			}
			fmt.Fprint(w, `{"outcome":"estimated","placed":2}`)
		default:
			t.Errorf("unexpected route %s", r.URL)
		}
	}))
	defer server.Close()
	c, err := New(server.URL, "", server.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.Capacity(t.Context(), 10, "next+/=", true)
	if err != nil || first.Next != "page" {
		t.Fatalf("inventory: %+v %v", first, err)
	}
	replicas := 2
	draft := CapacityDraft{Replicas: &replicas, Requests: map[string]string{"cpu": "1"}}
	report, err := c.PreviewCapacity(t.Context(), "lab", draft)
	if err != nil || report.Placed != 2 {
		t.Fatalf("preview: %+v %v", report, err)
	}
	if _, err := c.PreviewCapacity(t.Context(), "../other", draft); err == nil {
		t.Fatal("accepted invalid namespace")
	}
}
