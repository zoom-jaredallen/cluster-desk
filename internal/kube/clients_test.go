package kube

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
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

func TestCertificateClientsUseCallerTransport(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer scoped" {
			t.Error("lost caller identity")
		}
		switch r.URL.Path {
		case "/tenant/apis/cert-manager.io/v1/clusterissuers", "/tenant/apis/acme.cert-manager.io/v1/namespaces/lab/orders":
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer upstream.Close()
	conn := Connection{Base: upstream.URL + "/tenant", Transport: upstream.Client().Transport}
	clients := NewClients(conn.Base, conn.Client("scoped"))
	cm, err := clients.CertManagerV1()
	if err != nil {
		t.Fatal(err)
	}
	acme, err := clients.ACMEV1()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cm.ClusterIssuers().List(t.Context(), meta.ListOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err = acme.Orders("lab").List(t.Context(), meta.ListOptions{}); err != nil {
		t.Fatal(err)
	}
}
