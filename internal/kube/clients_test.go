package kube

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestDiscoveryIsBoundedAndSharedOnlyWithinCaller(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/tenant/apis/apps/v1" {
			t.Errorf("unexpected path %s", r.URL)
		}
		switch r.Header.Get("Authorization") {
		case "Bearer reader":
			fmt.Fprint(w, `{"groupVersion":"apps/v1","resources":[]}`)
		case "Bearer large":
			fmt.Fprintf(w, `{"groupVersion":"apps/v1","resources":[],"extra":%q}`, strings.Repeat("x", 512<<10))
		case "Bearer wrong":
			fmt.Fprint(w, `{"groupVersion":"other/v1","resources":[]}`)
		default:
			w.WriteHeader(403)
		}
	}))
	defer up.Close()
	conn := Connection{Base: up.URL + "/tenant", Transport: http.DefaultTransport}
	gv := schema.GroupVersion{Group: "apps", Version: "v1"}
	clients := NewClients(conn.Base, conn.Client("reader"))
	ctx := t.Context()
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := clients.Discover(ctx, gv); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, id := range []string{"denied", "large", "wrong"} {
		if _, err := NewClients(conn.Base, conn.Client(id)).Discover(ctx, gv); err == nil {
			t.Error("accepted invalid discovery", id)
		}
	}
	if calls.Load() != 4 {
		t.Fatalf("unexpected discovery count %d", calls.Load())
	}
}
