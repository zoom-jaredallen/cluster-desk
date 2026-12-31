package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/json"
	"fmt"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"net/http"
	"net/http/httptest"
	"path"
	"runtime"
	"sync/atomic"
	"testing"
)

// BenchmarkStackReferenceHeap samples retained heap, not allocation traffic.
// Run with -benchtime=1x -count=5. Forced GC makes elapsed time artificial.
func BenchmarkStackReferenceHeap(t *testing.B) {
	var first, last atomic.Int64

	measure := func() uint64 {
		runtime.GC()
		runtime.GC()
		var stat runtime.MemStats
		runtime.ReadMemStats(&stat)
		return stat.HeapAlloc
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(r.URL.Path)
		switch name {
		case "object-00":
			first.Store(int64(measure()))
		case "object-09":
			last.Store(int64(measure()))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(core.Secret{ObjectMeta: meta.ObjectMeta{Name: name, Namespace: "lab", UID: "one", ResourceVersion: "1"}, Data: map[string][]byte{"p": make([]byte, 512*1024)}})
	}))
	defer up.Close()
	api, err := kube.NewClients(up.URL, up.Client()).CoreV1()
	if err != nil {
		t.Fatal(err)
	}
	q := stackRequest{workloadRequest: workloadRequest{ctx: t.Context(), ns: "lab"}, core: api, permissions: map[string]bool{}}
	q.run.Bindings = map[string]string{}
	d := &client.ImageDeploymentDraftV1{}
	for i := range 10 {
		name := fmt.Sprintf("object-%02d", i)
		q.permissions["/secrets/get/"+name] = true
		d.Environment = append(d.Environment, client.ImageEnvironmentRef{Kind: "Secret", Source: name, Key: "p"})
	}
	q.run.Draft.Components = []client.ComponentSpec{{Deployment: d}}
	var delta int64
	for t.Loop() {
		q.evidence = nil
		if err := q.references(); err != nil {
			t.Fatal(err)
		}
		delta += last.Load() - first.Load()
	}
	t.ReportMetric(float64(delta)/float64(t.N), "live-delta-B/op")
}
