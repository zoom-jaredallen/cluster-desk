package kube

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	virt "kubevirt.io/api/core/v1"
)

func TestSDKCallerAndLifecycle(t *testing.T) {
	seen := make(chan string, 2)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("Authorization")
		if r.Method != "PUT" || r.URL.Path != "/apis/subresources.kubevirt.io/v1/namespaces/lab/virtualmachines/test/start" || r.Header.Get("Accept") != "*/*" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected lifecycle request %s %s %q %q", r.Method, r.URL, r.Header.Get("Accept"), r.Header.Get("Content-Type"))
		}
		w.WriteHeader(202)
	}))
	defer s.Close()
	conn := Connection{Base: s.URL, Transport: s.Client().Transport}
	for _, id := range []string{"a", "b"} {
		k, e := Core(s.URL, conn.Client(id))
		if e != nil {
			t.Fatal(e)
		}
		if e := k.VirtualMachines("lab").Start(t.Context(), "test", &virt.StartOptions{}); e != nil {
			t.Fatal(e)
		}
	}
	if len(seen) != 2 || <-seen != "Bearer a" || <-seen != "Bearer b" {
		t.Fatal("caller mismatch")
	}
}

func TestSDKBoundaries(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/redirect"):
			http.Redirect(w, r, "/unexpected", 307)
		case strings.HasSuffix(r.URL.Path, "/conflict"):
			w.WriteHeader(409)
			io.WriteString(w, `{"message":"changed"}`)
		case strings.HasSuffix(r.URL.Path, "/large"):
			io.WriteString(w, "{}"+strings.Repeat(" ", 16<<20))
		default:
			t.Error("unexpected request")
		}
	}))
	defer s.Close()
	k, e := Core(s.URL, s.Client())
	if e != nil {
		t.Fatal(e)
	}
	get := func(ctx context.Context, name string) error {
		_, e := k.VirtualMachines("lab").Get(ctx, name, metav1.GetOptions{})
		return SDKError(e)
	}
	for name, code := range map[string]int{"redirect": 307, "conflict": 409} {
		e := get(t.Context(), name)
		var status *Error
		if !errors.As(e, &status) || status.Code != code || (code == 409 && status.Message != "changed") {
			t.Errorf("%s: %v", name, e)
		}
	}
	if get(t.Context(), "large") == nil {
		t.Fatal("oversize response accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(get(ctx, "cancelled"), context.Canceled) {
		t.Fatal("lost cancellation")
	}
}

func TestSDKDoesNotLogUntrustedAdmissionWarnings(t *testing.T) {
	cfg, _ := sdk("https://example.invalid", http.DefaultClient)
	if _, ok := cfg.WarningHandlerWithContext.(rest.NoWarnings); !ok {
		t.Fatal("client-go would log untrusted warning text")
	}
}
