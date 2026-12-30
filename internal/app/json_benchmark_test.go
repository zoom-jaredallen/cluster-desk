package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"net/http"
	"net/http/httptest"
	"testing"
)

type responseSink struct {
	header http.Header
	status int
}

func (w *responseSink) Header() http.Header         { return w.header }
func (w *responseSink) WriteHeader(n int)           { w.status = n }
func (w *responseSink) Write(p []byte) (int, error) { return len(p), nil }

func BenchmarkJSONDelivery(b *testing.B) {
	s := &Server{Mode: "local", Cluster: &kube.Connection{}}
	h := s.Handler()
	r := httptest.NewRequest("GET", "http://localhost/api/v1/activity", nil)
	w := &responseSink{header: make(http.Header)}
	payload := map[string]string{"status": "ok"}
	b.Run("output", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			output(w, 200, payload)
		}
	})
	b.Run("request", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			h.ServeHTTP(w, r)
		}
		if w.status != 200 {
			b.Fatal(w.status)
		}
	})
}
