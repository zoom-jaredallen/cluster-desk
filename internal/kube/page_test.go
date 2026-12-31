package kube

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

type pageTransport string

func (p pageTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Request: r, Body: io.NopCloser(strings.NewReader(string(p)))}, nil
}

type projectedItem struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
}

func BenchmarkListPage(b *testing.B) {
	for _, group := range []string{"apps", "gateway.networking.k8s.io"} {
		b.Run(group, func(b *testing.B) {
			row := fmt.Sprintf(`{"metadata":{"name":"demo"},"ignored":"%s"}`, strings.Repeat("x", 1536))
			data := `{"apiVersion":"` + group + `/v1","kind":"ExampleList","items":[` + strings.Repeat(row+",", 99) + row + "]}"
			c := NewClients("https://example.test", &http.Client{Transport: pageTransport(data)})
			gvr := schema.GroupVersionResource{Group: group, Version: "v1", Resource: "examples"}
			b.ReportAllocs()
			for b.Loop() {
				page, err := ReadResourcePage[projectedItem](b.Context(), c, PageResource{GroupVersionResource: gvr, Kind: "Example"}, "lab", PageQuery{Limit: 100})
				if err != nil || len(page.Items) != 100 || page.Items[99].Metadata.Name != "demo" {
					b.Fatalf("bad page %v", err)
				}
			}
		})
	}
}

func TestProjectedPageRejectsTrailingInput(t *testing.T) {
	for _, suffix := range []string{"{}", "null", "garbage", strings.Repeat(" ", 8<<20)} {
		c := NewClients("https://example.test", &http.Client{Transport: pageTransport(`{"apiVersion":"apps/v1","kind":"DeploymentList","items":[]}` + suffix)})
		gvr := schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
		if _, err := ReadResourcePage[projectedItem](t.Context(), c, PageResource{GroupVersionResource: gvr, Kind: "Deployment"}, "lab", PageQuery{Limit: 100}); err == nil {
			t.Errorf("accepted %d trailing bytes", len(suffix))
		}
	}
}

func TestProjectedPageUsesCallerAndExactPath(t *testing.T) {
	for _, tc := range []struct{ group, ns, path string }{
		{"", "", "/api/v1"},
		{"apps", "test", "/apis/apps/v1/namespaces/test"},
		{"gateway.networking.k8s.io", "test", "/apis/gateway.networking.k8s.io/v1/namespaces/test"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/tenant"+tc.path+"/examples" || r.URL.Query().Get("limit") != "100" || r.URL.Query().Get("continue") != "a+b/" || r.Header.Get("Authorization") != "Bearer reader" {
					t.Error("wrong path, scope, cursor, limit or caller")
				}
				w.WriteHeader(http.StatusForbidden)
			}))
			defer up.Close()
			conn := Connection{Base: up.URL + "/tenant", Transport: http.DefaultTransport}
			c := NewClients(conn.Base, conn.Client("reader"))
			gvr := schema.GroupVersionResource{Group: tc.group, Version: "v1", Resource: "examples"}
			_, err := ReadResourcePage[projectedItem](t.Context(), c, PageResource{GroupVersionResource: gvr, Kind: "Example"}, tc.ns, PageQuery{Continue: "a+b/", Limit: 100})
			if status, ok := err.(*Error); !ok || status.Code != 403 {
				t.Errorf("lost upstream denial: %v", err)
			}
		})
	}
}

func TestProjectedPageKeepsListBudgetSeparateFromViewer(t *testing.T) {
	row := fmt.Sprintf(`{"metadata":{"name":"demo","annotations":{"notes":"%s"}}}`, strings.Repeat("x", 6144))
	data := `{"apiVersion":"apps/v1","kind":"DeploymentList","items":[` + strings.Repeat(row+",", 99) + row + "]}"
	c := NewClients("https://example.test", &http.Client{Transport: pageTransport(data)})
	gvr := schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	page, err := ReadResourcePage[projectedItem](t.Context(), c, PageResource{GroupVersionResource: gvr, Kind: "Deployment"}, "lab", PageQuery{Limit: 100})
	if err != nil || len(page.Items) != 100 {
		t.Errorf("normal inventory lost its 8 MiB budget: %v", err)
	}
	if _, err := c.ViewerPage(t.Context(), gvr, "lab", PageQuery{Limit: 100}); err == nil {
		t.Error("viewer exceeded its 512 KiB budget")
	}
}

func TestProjectedPageRequiresExtensionKind(t *testing.T) {
	c := NewClients("https://example.test", &http.Client{Transport: pageTransport(`{"apiVersion":"gateway.networking.k8s.io/v1","items":[]}`)})
	gvr := schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}
	if _, err := ReadResourcePage[projectedItem](t.Context(), c, PageResource{GroupVersionResource: gvr, Kind: "Gateway"}, "lab", PageQuery{Limit: 100}); err == nil {
		t.Fatal("accepted untyped extension response")
	}
}

func TestProjectedPageRejectsMismatchedGroup(t *testing.T) {
	c := NewClients("https://example.test", &http.Client{Transport: pageTransport(`{"apiVersion":"other.example/v2","kind":"ExampleList","items":[]}`)})
	gvr := schema.GroupVersionResource{Group: "review.example", Version: "v1", Resource: "examples"}
	if _, err := ReadResourcePage[projectedItem](t.Context(), c, PageResource{GroupVersionResource: gvr, Kind: "Example"}, "lab", PageQuery{Limit: 100}); err == nil {
		t.Fatal("accepted a resource page from another API")
	}
}
