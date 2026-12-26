package client

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestApplicationTraceClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/api/v1/namespaces/lab/operations/application-trace" || q.Get("kind") != "Service" || q.Get("name") != "cart" || q.Get("uid") != "shop" || q.Get("limit") != "50" || q.Get("continue") != "opaque+page" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		fmt.Fprint(w, `{"root":"Service/shop","continue":"next","state":"partial","warnings":["Pod access denied."]}`)
	}))
	defer server.Close()
	c, err := New(server.URL, "", server.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	page, err := c.ApplicationTrace(t.Context(), "lab", "Service", "cart", "shop", "opaque+page", 50)
	if err != nil || page.Root != "Service/shop" || page.Continue != "next" || len(page.Warnings) != 1 {
		t.Fatal(page, err)
	}
	if _, err = c.ApplicationTrace(t.Context(), "../lab", "Service", "cart", "shop", "", 0); err == nil {
		t.Fatal("invalid namespace accepted")
	}
}
