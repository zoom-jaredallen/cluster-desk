package watch

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBrokerScopeAndDisconnect(t *testing.T) {
	var broker Broker[string]
	started := 0
	var upstream []*Subscription
	var contexts []context.Context
	start := func(ctx context.Context) *Subscription {
		started++
		sub := newSubscription()
		upstream = append(upstream, sub)
		contexts = append(contexts, ctx)
		context.AfterFunc(ctx, func() { close(sub.Done) })
		return sub
	}
	ctx, cancel := context.WithCancel(t.Context())
	first := broker.Join(ctx, "alice/lab", start)
	other := broker.Join(t.Context(), "bob/lab", start)
	last, stop := context.WithCancel(t.Context())
	defer stop()
	second := broker.Join(last, "alice/lab", start)
	if started != 2 {
		t.Fatal("expected two upstream groups")
	}
	upstream[0].invalidate("disks")
	for _, s := range []*Subscription{first, second} {
		select {
		case <-s.Updates:
			if !slices.Equal(s.Drain(), []string{"disks"}) {
				t.Fatal("lost batch")
			}
		case <-time.After(time.Second):
			t.Fatal("missing invalidation")
		}
	}
	if len(other.Drain()) != 0 {
		t.Fatal("cross-scope invalidation")
	}
	cancel()
	upstream[0].invalidate("vms")
	select {
	case <-second.Updates:
	case <-time.After(time.Second):
		t.Fatal("first cancellation stopped shared watch")
	}
	stop()
	select {
	case <-contexts[0].Done():
	case <-time.After(time.Second):
		t.Fatal("last reader leaked watch")
	}
}

func TestBootstrapExpiredVersionAndDeniedWatches(t *testing.T) {
	var lists atomic.Int32
	ended := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes" {
			http.Error(w, "no access", 403)
			return
		}
		if r.URL.Query().Get("watch") != "true" {
			if r.URL.Query().Get("limit") != "1" {
				t.Error("unbounded bootstrap")
			}
			fmt.Fprintf(w, `{"metadata":{"resourceVersion":"%d"},"items":[]}`, lists.Add(1))
			return
		}
		if r.URL.Query().Get("resourceVersion") == "1" {
			fmt.Fprintln(w, `{"type":"ERROR","object":{"code":410}}`)
			return
		}
		if r.URL.Query().Get("resourceVersion") != "2" {
			t.Error("wrong resource version")
		}
		fmt.Fprintln(w, `{"type":"MODIFIED","object":{"metadata":{"resourceVersion":"3","name":"secret-name"},"spec":{"value":"private"}}}`)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(ended)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := Subscribe(ctx, srv.Client(), srv.URL, "lab")
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-s.Updates:
			for _, r := range s.Drain() {
				if r != "disks" {
					t.Fatalf("leaked unauthorized resource: %q", r)
				}
			}
			if lists.Load() >= 2 {
				cancel()
				select {
				case <-ended:
				case <-deadline:
					t.Fatal("watch remained open after cancellation")
				}
				return
			}
		case <-deadline:
			t.Fatal("no refresh after expired watch")
		}
	}
}
func TestBurstCoalesces(t *testing.T) {
	s := newSubscription()
	for i := 0; i < 1000; i++ {
		s.invalidate("nodes")
		s.invalidate("vms")
	}
	if len(s.Updates) != 1 {
		t.Fatal("pending notifications unbounded")
	}
	if got := s.Drain(); !slices.Equal(got, []string{"nodes", "vms"}) {
		t.Fatal(got)
	}
}

func TestDisabledFeaturesNeverOpenWatch(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/api/v1/nodes" {
			t.Errorf("unexpected watch %s", r.URL.Path)
		}
		w.WriteHeader(403)
	}))
	defer srv.Close()
	sub := SubscribeEnabled(context.Background(), srv.Client(), srv.URL, "lab", func(id string) bool { return id == "nodes" })
	select {
	case <-sub.Done:
	case <-time.After(3 * time.Second):
		t.Fatal("subscription did not finish")
	}
	if requests.Load() != 1 {
		t.Fatal(requests.Load())
	}
}

type watchFixture struct{}

func (watchFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{Request: r, StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"type":"BOOKMARK","object":{"metadata":{"resourceVersion":"123"}}}`))}, nil
}
func BenchmarkShortWatch(b *testing.B) {
	client := &http.Client{Transport: watchFixture{}}
	sub := newSubscription()
	b.ReportAllocs()
	for b.Loop() {
		if version, status := sub.stream(b.Context(), client, "https://example.test/api/v1/pods", "pods", "1", false); version != "123" || status != 200 {
			b.Fatal(version, status)
		}
	}
}

func TestWatchEventBufferBounds(t *testing.T) {
	for _, tc := range []struct {
		name    string
		size    int
		status  int
		version string
	}{
		{"grow past initial buffer", 8 << 10, 200, "2"},
		{"below cap", (2 << 20) - 1, 200, "2"},
		{"over cap", (2 << 20) + 1, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const start = `{"type":"MODIFIED","object":{"metadata":{"resourceVersion":"2","annotations":{"note":"`
			const end = `"}}}}`
			line := start + strings.Repeat("a", tc.size-len(start)-len(end)) + end + "\n"
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, line)
			}))
			defer up.Close()
			sub := newSubscription()
			version, status := sub.stream(t.Context(), up.Client(), up.URL, "pods", "1", false)
			if version != tc.version || status != tc.status {
				t.Fatalf("got version %q and status %d", version, status)
			}
			got := sub.Drain()
			if tc.status == 200 && !slices.Equal(got, []string{"pods"}) || tc.status == 0 && len(got) != 0 {
				t.Errorf("unexpected invalidation %v", got)
			}
		})
	}
}
