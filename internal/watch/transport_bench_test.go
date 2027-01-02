package watch

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Compare connection churn and compression separately. The in-process
// server is part of the benchmark, so bytes/op include both endpoints.
func BenchmarkWatchSetup(b *testing.B) {
	doc := []byte(`{"metadata":{"resourceVersion":"1"},"items":[{"metadata":{"annotations":{"fixture":"` + strings.Repeat("x", 8192) + `"}}}]}`)
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write(doc); err != nil {
		b.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		b.Fatal(err)
	}
	for _, h2 := range []bool{false, true} {
		for _, zip := range []bool{false, true} {
			b.Run(fmt.Sprintf("h2=%t/gzip=%t", h2, zip), func(b *testing.B) {
				srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Query().Get("watch") == "true" {
						w.(http.Flusher).Flush()
						<-r.Context().Done()
						return
					}
					if zip && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
						w.Header().Set("Content-Encoding", "gzip")
						_, _ = w.Write(compressed.Bytes())
					} else {
						_, _ = w.Write(doc)
					}
				}))
				srv.EnableHTTP2 = h2
				srv.StartTLS()
				defer srv.Close()
				client := srv.Client()
				b.ReportAllocs()
				for b.Loop() {
					ctx, cancel := context.WithCancel(b.Context())
					version, status := startVersion(ctx, client, srv.URL)
					if status != 200 || version != "1" {
						cancel()
						b.Fatal(status)
					}
					res, err := get(ctx, client, srv.URL+"?watch=true", "PartialObjectMetadata")
					if err != nil {
						cancel()
						b.Fatal(err)
					}
					if (res.ProtoMajor == 2) != h2 {
						b.Error("unexpected negotiated protocol")
					}
					cancel()
					res.Body.Close()
				}
			})
		}
	}
}

// Isolate gzip reader setup from network and TLS costs.
func BenchmarkPageInflate(b *testing.B) {
	var payload bytes.Buffer
	zw := gzip.NewWriter(&payload)
	if _, err := io.WriteString(zw, strings.Repeat("workload", 14000)); err != nil {
		b.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		zr, err := gzip.NewReader(bytes.NewReader(payload.Bytes()))
		if err != nil {
			b.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, zr); err != nil {
			b.Fatal(err)
		}
		if err := zr.Close(); err != nil {
			b.Fatal(err)
		}
	}
}
