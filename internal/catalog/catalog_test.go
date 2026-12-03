package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadClassifiesServedMissingAndForbidden(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		switch r.URL.Path {
		case "/apis/cert-manager.io/v1":
			w.WriteHeader(403)
		case "/apis/source.toolkit.fluxcd.io/v1":
			fmt.Fprint(w, `{"groupVersion":"source.toolkit.fluxcd.io/v1","resources":[{"name":"gitrepositories"}]}`)
		case "/apis/kustomize.toolkit.fluxcd.io/v1":
			fmt.Fprint(w, `{"groupVersion":"kustomize.toolkit.fluxcd.io/v1","resources":[]}`)
		case "/apis/helm.toolkit.fluxcd.io/v2":
			w.WriteHeader(404)
		default:
			t.Errorf("unplanned request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	out, err := Read(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Entries) != 2 {
		t.Fatal(out)
	}
	if e := out.Entries[0]; e.State != "unknown" || e.Checks[0].State != "forbidden" || e.ArtifactDigest == "" {
		t.Fatalf("%+v", e)
	}
	if e := out.Entries[1]; e.State != "partial" {
		t.Fatalf("%+v", e)
	}
}
func TestReadUnauthenticated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	_, err := Read(context.Background(), srv.Client(), srv.URL)
	var api *APIError
	if !errors.As(err, &api) || api.StatusCode != 401 {
		t.Fatal(err)
	}
}
func TestPackageState(t *testing.T) {
	for _, tc := range []struct {
		checks []Check
		want   string
	}{
		{[]Check{{"a", "served"}, {"b", "served"}}, "detected"},
		{[]Check{{"a", "not-served"}, {"b", "not-served"}}, "not-detected"},
		{[]Check{{"a", "not-served"}, {"b", "unavailable"}}, "unknown"},
		{[]Check{{"a", "served"}, {"b", "forbidden"}}, "partial"},
	} {
		if got := packageState(tc.checks); got != tc.want {
			t.Errorf("got %s want %s", got, tc.want)
		}
	}
}
