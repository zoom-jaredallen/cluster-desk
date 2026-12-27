package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestPlatformPathValidation(t *testing.T) {
	var c *Client
	ctx := context.Background()
	for _, bad := range []string{"", ".", "..", "apps/status", "x?user=1", "%2f"} {
		if _, err := c.CustomResources(ctx, "lab", bad, "v1", 50, ""); err == nil {
			t.Fatal("invalid type accepted", bad)
		}
		if _, err := c.NamespaceSetup(ctx, bad); err == nil {
			t.Fatal("invalid receipt accepted", bad)
		}
		if _, err := c.CustomResourceDetail(ctx, "lab", "test", "v1", bad, "uid"); err == nil {
			t.Fatal("invalid name accepted", bad)
		}
	}
}
func TestPlatformRequests(t *testing.T) {
	var got []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.Header.Get("X-ClusterDesk-Request") != "1" {
			t.Error("missing request guard")
		}
		got = append(got, r.Method+" "+r.URL.RequestURI())
		fmt.Fprint(w, `{"state":"verified","items":[],"warnings":[]}`)
	}))
	defer s.Close()
	c, err := New(s.URL, "", s.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	in := NamespaceSetupRequest{Namespace: "lab", ProfileId: "development", Version: "v3"}
	if _, err = c.CustomResourceTypes(ctx, "lab"); err != nil {
		t.Fatal(err)
	}
	if _, err = c.CustomResources(ctx, "lab", "a_b", "v1", 50, "a+b/="); err != nil {
		t.Fatal(err)
	}
	if _, err = c.CustomResourceDetail(ctx, "lab", "a_b", "v1", "relay.demo", "id"); err != nil {
		t.Fatal(err)
	}
	if _, err = c.NamespaceProfiles(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = c.ReviewNamespaceSetup(ctx, in); err != nil {
		t.Fatal(err)
	}
	if _, err = c.ApplyNamespaceSetup(ctx, in); err != nil {
		t.Fatal(err)
	}
	if res, err := c.NamespaceSetup(ctx, "request-1"); err != nil || res.State != "verified" {
		t.Fatal("setup readback", err)
	}
	want := []string{
		"GET /api/v1/operations/custom-resource-types?namespace=lab",
		"GET /api/v1/namespaces/lab/custom-resources/a_b?cursor=a%2Bb%2F%3D&limit=50&version=v1",
		"GET /api/v1/namespaces/lab/custom-resources/a_b/relay.demo?uid=id&version=v1",
		"GET /api/v1/namespace-profiles",
		"POST /api/v1/namespace-setups/review",
		"POST /api/v1/namespace-setups/apply",
		"GET /api/v1/namespace-setups/request-1",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected requests: %v", got)
	}
}
