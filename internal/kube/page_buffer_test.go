package kube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestPageScratch(t *testing.T) {
	b := bytes.NewBufferString("private page")
	data := b.Bytes()
	if !resetPage(b) || b.Len() != 0 || !bytes.Equal(data, make([]byte, len(data))) {
		t.Fatal("reusable page retained data")
	}
	b.Grow(1 << 20)
	if resetPage(b) {
		t.Fatal("cached oversized page")
	}
}

type pageRoundTrip func(*http.Request) (*http.Response, error)

func (f pageRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestListStream(t *testing.T) {
	id := PageResource{GroupVersionResource: schema.GroupVersionResource{Version: "v1", Resource: "pods"}, Kind: "Pod"}
	const doc = `{"apiVersion":"v1","kind":"PodList","items":[{"field":"value"}]}`
	for _, code := range []int{200, 207, 403, 503} {
		calls := 0
		c := NewClients("https://example.test", &http.Client{Transport: pageRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: code, Request: r, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(doc))}, nil
		})})
		read := func(ctx context.Context) (ResourcePage[json.RawMessage], error) {
			return ReadResourcePage[json.RawMessage](ctx, c, id, "", PageQuery{Limit: 100})
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := read(ctx); !errors.Is(err, context.Canceled) || calls != 0 {
			t.Fatal("sent cancelled read")
		}
		page, err := read(t.Context())
		if code == 200 {
			if err != nil || len(page.Items) != 1 || string(page.Items[0]) != `{"field":"value"}` {
				t.Fatalf("row changed after release %v", err)
			}
		} else if err == nil {
			t.Errorf("accepted %d", code)
		}
		if calls != 1 {
			t.Errorf("made %d requests", calls)
		}
	}
}

func TestPageReopensTransientGET(t *testing.T) {
	calls := 0
	c := NewClients("https://example.test", &http.Client{Transport: pageRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, io.EOF
		}
		return pageTransport(`{"apiVersion":"v1","kind":"PodList","items":[]}`).RoundTrip(r)
	})})
	id := PageResource{GroupVersionResource: schema.GroupVersionResource{Version: "v1", Resource: "pods"}, Kind: "Pod"}
	if _, err := ReadResourcePage[projectedItem](t.Context(), c, id, "lab", PageQuery{Limit: 100}); err != nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}
