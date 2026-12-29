package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
)

type storagePageBody struct {
	io.Reader
	closed bool
}

func (b *storagePageBody) Close() error { b.closed = true; return nil }

func TestInventoryPageBuffer(t *testing.T) {
	var buf bytes.Buffer
	for _, size := range []int{4096, 4096, 2 << 20, 1024} {
		body := &storagePageBody{Reader: strings.NewReader(strings.Repeat("x", size))}
		before := buf.Bytes()
		data, err := readInventoryPage(&buf, body)
		if err != nil || !body.closed || len(data) != size || buf.Cap() > 1<<20 {
			t.Fatalf("size %d closed=%v bytes=%d buffer=%d/%d err=%v", size, body.closed, len(data), buf.Len(), buf.Cap(), err)
		}
		if cap(before) > size && &before[0] != &data[0] {
			t.Fatal("discarded reusable page buffer")
		}
	}
}

type cancelPageReader struct{ cancel context.CancelFunc }

func (r cancelPageReader) Read([]byte) (int, error) { r.cancel(); return 0, context.Canceled }

func TestStorageStreamContinuation(t *testing.T) {
	const page = `{"kind":"PersistentVolumeClaimList","apiVersion":"v1","metadata":{"continue":"%s"},"items":[{"metadata":{"namespace":"lab","name":"%s","uid":"id","resourceVersion":"1"}}]}`
	for _, mode := range []string{"small", "denied", "oversize", "truncated", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var last *storagePageBody
			calls := 0
			h := &http.Client{Transport: evidenceTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if last != nil && !last.closed {
					t.Fatal("previous body still open")
				}
				status := 200
				var body io.Reader
				switch r.URL.Query().Get("continue") {
				case "":
					body = strings.NewReader(strings.Repeat(" ", 2<<20) + fmt.Sprintf(page, "second", "first"))
				case "second":
					raw := fmt.Sprintf(page, "", "second")
					body = strings.NewReader(raw)
					switch mode {
					case "denied":
						status = 403
						body = strings.NewReader("{}")
					case "oversize":
						body = io.MultiReader(body, strings.NewReader(strings.Repeat(" ", 8<<20)))
					case "truncated":
						body = strings.NewReader(raw[:len(raw)-1])
					case "canceled":
						body = cancelPageReader{cancel}
					}
				default:
					t.Fatal("unexpected cursor")
				}
				last = &storagePageBody{Reader: body}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: last}, nil
			})}
			api, err := openStorage("https://cluster.invalid", h)
			if err != nil {
				t.Fatal(err)
			}
			got, err := collectClaims(ctx, api, "lab", func(p *core.PersistentVolumeClaim) string {
				if !last.closed {
					t.Error("page body still open during projection")
				}
				return p.Name
			})
			if calls != 2 || !last.closed || len(got) == 0 || got[0] != "first" {
				t.Fatalf("calls=%d claims=%v err=%v", calls, got, err)
			}
			if mode == "small" {
				if err != nil || len(got) != 2 || got[1] != "second" {
					t.Fatalf("claims=%v err=%v", got, err)
				}
				return
			}
			if err == nil || len(got) != 1 {
				t.Fatalf("expected partial claims: %v %v", got, err)
			}
			var denied *kube.Error
			var oversized *http.MaxBytesError
			switch mode {
			case "denied":
				if !errors.As(err, &denied) || denied.Code != 403 {
					t.Fatal(err)
				}
			case "oversize":
				if !errors.As(err, &oversized) || oversized.Limit != 8<<20 {
					t.Fatal(err)
				}
			case "canceled":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
		})
	}
}
