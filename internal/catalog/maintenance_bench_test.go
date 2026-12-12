package catalog

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Synthetic dependencies only. No kubeconfig or cluster connection is needed.
func BenchmarkControllerReview(b *testing.B) {
	idx, err := currentIndex()
	if err != nil {
		b.Fatal(err)
	}
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Query().Get("limit") != "1" {
			b.Error("unbounded request")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"items":[]}`)
	}))
	defer server.Close()
	var rel, src observed
	rel.Spec.ReleaseName = "cert-manager"
	rel.Spec.TargetNamespace = "cert-manager"
	rel.Spec.ChartRef.Kind = "OCIRepository"
	rel.Spec.ChartRef.Name = "cert-manager"
	rel.Spec.Values = idx.values
	src.Spec.URL = "oci://quay.io/jetstack/charts/cert-manager"
	src.Spec.Ref = map[string]string{"digest": idx.Entries[0].ChartDigest}
	r := reader{context.Background(), server.Client(), server.URL}
	b.ReportAllocs()
	for b.Loop() {
		p := Plan{State: "ready"}
		p.retention(r)
		p.fluxChange(&rel, &src, idx)
		if p.Change != "rollback" {
			b.Fatal("missing patch")
		}
	}
	b.ReportMetric(float64(calls.Load())/float64(b.N), "GET/review")
}
