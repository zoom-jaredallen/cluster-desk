package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestNetworkPagesFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		calls       int32
	}{
		{"repeated cursor", "", 2},
		{"oversized page", strings.Repeat(`{"metadata":{"namespace":"lab"}},`, 100) + `{"metadata":{"namespace":"lab"}}`, 1},
		{"unexpected namespace", `{"metadata":{"namespace":"lab"}},{"metadata":{"namespace":"other"}}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if !strings.HasSuffix(r.URL.Path, "/pods") {
					io.WriteString(w, `{"items":[]}`)
					return
				}
				if calls.Add(1) > tc.calls {
					io.WriteString(w, `{"items":[]}`)
					return
				}
				fmt.Fprintf(w, `{"metadata":{"continue":"duplicate"},"items":[%s]}`, tc.extra)
			}))
			defer h.Close()
			s := Server{Cluster: &kube.Connection{Base: h.URL}}
			_, err := s.lbWorkloadInventory(t.Context(), h.Client(), "lab")
			var problem *kube.Error
			if !errors.As(err, &problem) || problem.Code != 502 || calls.Load() != tc.calls {
				t.Fatalf("calls=%d err=%v", calls.Load(), err)
			}
		})
	}
}

func TestNetworkPageLimits(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		pages, size, wantCalls int
		cancelAt, cycleAt      int
		code                   int
	}{
		{"empty", 1, 0, 1, 0, 0, 0},
		{"empty per page", 64, 0, 64, 0, 0, 0},
		{"page ceiling", 65, 0, 64, 0, 0, 503},
		{"item ceiling", 50, 100, 50, 0, 0, 0},
		{"more after item ceiling", 51, 100, 50, 0, 0, 503},
		{"cross item ceiling", 51, 99, 51, 0, 0, 503},
		{"overfull", 1, 101, 1, 0, 0, 502},
		{"cycle", 5, 4, 4, 0, 4, 502},
		{"cancelled between pages", 3, 2, 1, 1, 0, -1},
		{"cancelled final", 1, 2, 1, 1, 0, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var calls, visited int
			var cursor string
			rows := make([]meta.PartialObjectMetadata, tc.size)
			for i := range rows {
				rows[i].Namespace = "lab"
			}
			err := networkPages(ctx, "lab", func(opts meta.ListOptions) ([]meta.PartialObjectMetadata, string, error) {
				if opts.Limit != 100 || opts.Continue != cursor {
					t.Fatalf("unexpected options: limit=%d continue=%q", opts.Limit, opts.Continue)
				}
				calls++
				if calls == tc.cancelAt {
					cancel()
				}
				cursor = fmt.Sprint(calls)
				if calls == tc.pages {
					cursor = ""
				}
				if calls == tc.cycleAt {
					cursor = "1"
				}
				return rows, cursor, nil
			}, func(_ *meta.PartialObjectMetadata) { visited++ })
			if calls != tc.wantCalls {
				t.Fatalf("got %d requests, want %d", calls, tc.wantCalls)
			}
			var problem *kube.Error
			switch tc.code {
			case 0:
				if err != nil || visited != tc.pages*tc.size {
					t.Fatalf("visited %d, error %v", visited, err)
				}
			case -1:
				if !errors.Is(err, context.Canceled) || visited != 0 {
					t.Fatalf("visited %d, error %v", visited, err)
				}
			default:
				if !errors.As(err, &problem) || problem.Code != tc.code || visited > 5000 {
					t.Fatalf("visited %d, error %v", visited, err)
				}
			}
		})
	}
}

func TestNetworkPagesPropagateFailure(t *testing.T) {
	ctx := t.Context()
	calls := 0
	denied := kube.E(403, "denied")
	err := networkPages(ctx, "", func(opts meta.ListOptions) ([]meta.PartialObjectMetadata, string, error) {
		calls++
		if calls == 1 {
			return []meta.PartialObjectMetadata{
				{ObjectMeta: meta.ObjectMeta{Namespace: "other"}},
				{ObjectMeta: meta.ObjectMeta{Namespace: "lab"}},
			}, "page-two", nil
		}
		return nil, "replacement", fmt.Errorf("upstream: %w", denied)
	}, func(_ *meta.PartialObjectMetadata) {})
	if err != denied || calls != 2 {
		t.Fatalf("got err=%v calls=%d", err, calls)
	}
}

func TestLBSlicesDiscardPartialBackends(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			io.WriteString(w, `{"metadata":{"continue":"next"},"items":[{
				"metadata":{"namespace":"lab","labels":{"kubernetes.io/service-name":"web"},
					"ownerReferences":[{"apiVersion":"v1","kind":"Service","name":"web","uid":"svc","controller":true}]},
				"endpoints":[{"addresses":["10.0.0.1"],"conditions":{"ready":true}}]
			}]}`)
			return
		}
		if r.URL.Query().Get("continue") != "next" {
			t.Error("missing EndpointSlice continuation")
		}
		io.WriteString(w, `{"metadata":{"continue":"next"},"items":[]}`)
	}))
	defer up.Close()
	by, err := lbSlices(t.Context(), kube.NewClients(up.URL, up.Client()), "lab", []string{"web"})
	if calls.Load() != 2 || err == nil {
		t.Fatalf("expected a repeated cursor error after two reads, calls=%d err=%v", calls.Load(), err)
	}
	svc := &core.Service{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "web", UID: "svc"}}
	row := lbSummary(svc, by["lab/web"], err == nil, true)
	if row.Known || row.Total != 0 || row.Ready != 0 || len(row.Backends) != 0 {
		t.Fatalf("incomplete inventory exposed backend observations: %+v", row)
	}
}
