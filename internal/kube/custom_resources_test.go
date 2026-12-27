package kube

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCustomResourcesRules(t *testing.T) {
	none, err := ParseCustomResources("")
	if err != nil || len(none) > 0 {
		t.Fatal("discovery must default to off")
	}
	rules, err := ParseCustomResources("widgets.garden.test, releases.garden.test:conditions")
	if err != nil || len(rules) != 2 || rules[0].Conditions || !rules[1].Conditions || rules[1].Group != "garden.test" || rules[0].Resource != "widgets" {
		t.Fatalf("invalid rules %#v, %v", rules, err)
	}
	for _, value := range []string{"*", "pods", "secrets.example.io", "widgets.garden.test/foo", "widgets/status.garden.test", "widgets.garden.test:all", "widgets.garden.test,widgets.garden.test:conditions", "widgets.garden.test,", strings.Repeat("widgets.garden.test,", 8) + "more.garden.test"} {
		if _, err := ParseCustomResources(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}

func TestCustomResourcesCancellation(t *testing.T) {
	started := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := NewClients(upstream.URL, upstream.Client()).ResolveCustomResource(ctx, CustomResourceRule{Group: "garden.test", Resource: "widgets"}, "lab")
		done <- err
	}()
	select {
	case <-started:
		cancel()
	case <-ctx.Done():
		t.Fatal("discovery never started")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation lost: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("discovery outlived request")
	}
}

func TestCustomResourcesEmptyMetadataList(t *testing.T) {
	// kube-apiserver builds the partial metadata array by appending each
	// projected item. With no objects it can serialize a nil slice as null.
	for _, tc := range []struct {
		metadata, items string
		ok              bool
	}{
		{`{"resourceVersion":"9"}`, `,"items":null`, true},
		{`{"resourceVersion":"9"}`, `,"items":[]`, true},
		{`{"resourceVersion":"9"}`, "", false},
		{`{}`, `,"items":null`, false},
		{`{"resourceVersion":"9","continue":"more"}`, `,"items":null`, false},
	} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"kind":"PartialObjectMetadataList","apiVersion":"meta.k8s.io/v1","metadata":` + tc.metadata + tc.items + `}`))
		}))
		d := CustomResourceDefinition{CustomResourceRule: CustomResourceRule{Group: "garden.test", Resource: "widgets"}, Kind: "Widget", Versions: []string{"v1"}}
		got, err := NewClients(up.URL, up.Client()).CustomResourcePage(t.Context(), d, "lab", "v1", "", "", 50)
		up.Close()
		if (err == nil) != tc.ok || len(got.Items) != 0 {
			t.Errorf("metadata=%s items=%q, got %v", tc.metadata, tc.items, err)
		}
	}
}
