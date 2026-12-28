package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Exercise placement with a busy destination without serializing each
// synthetic page per reader. Only the two source replicas require moves.
func TestEvacuationReaderCost(t *testing.T) {
	if testing.Short() {
		t.Skip("concurrent preview exercise")
	}
	f, s, _, db := newEvacuationHTTPFixture(t)
	f.destination.Status.Allocatable[core.ResourcePods] = resource.MustParse("520")
	pods := slices.Clone(f.pods)
	for len(pods) < 500 {
		p := evacuationTestPod("other-" + strconv.Itoa(len(pods)))
		p.Namespace = "background"
		p.Spec.NodeName = "target"
		p.Spec.Containers[0].Resources.Requests[core.ResourceCPU] = resource.MustParse("1m")
		pods = append(pods, p)
	}
	pages := map[string][]byte{}
	for offset := 0; offset < len(pods); offset += diagnosticPageSize {
		end := min(len(pods), offset+diagnosticPageSize)
		page := core.PodList{TypeMeta: meta.TypeMeta{Kind: "PodList", APIVersion: "v1"}, Items: pods[offset:end]}
		key := ""
		if offset > 0 {
			key = strconv.Itoa(offset)
		}
		if end < len(pods) {
			page.Continue = strconv.Itoa(end)
		}
		data, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		pages[key] = data
	}
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" {
			t.Error("preview submitted a write")
			w.WriteHeader(405)
			return
		}
		if r.URL.Path == "/api/v1/pods" && r.URL.Query().Get("fieldSelector") == "" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(pages[r.URL.Query().Get("continue")])
			return
		}
		f.serve(w, r)
	}))
	defer upstream.Close()
	s.Cluster.Base = upstream.URL
	fileSize := func() int64 {
		info, err := os.Stat(db)
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	before := fileSize()
	for _, readers := range []int{1, 5} {
		calls.Store(0)
		type result struct {
			elapsed time.Duration
			size    int
			ok      bool
		}
		done := make(chan result, readers)
		var durations []time.Duration
		total := 0
		for range 5 {
			for range readers {
				go func() {
					req := httptest.NewRequest("GET", "/api/v1/operations/evacuations/preview?node=source&uid=source-uid", nil)
					w := httptest.NewRecorder()
					start := time.Now()
					err := s.evacuationPreview(w, req, upstream.Client())
					var out client.EvacuationPreview
					ok := err == nil && w.Code == 200 && json.Unmarshal(w.Body.Bytes(), &out) == nil && out.Eligible && len(out.Groups) == 1
					done <- result{time.Since(start), w.Body.Len(), ok}
				}()
			}
			for range readers {
				x := <-done
				if !x.ok || x.size > 512<<10 {
					t.Errorf("unexpected placement or oversized preview (%d bytes)", x.size)
				}
				durations = append(durations, x.elapsed)
				total += x.size
			}
		}
		slices.Sort(durations)
		count := int64(len(durations))
		if calls.Load() > 20*count {
			t.Errorf("excessive upstream calls: %d per preview", calls.Load()/count)
		}
		t.Logf("500 pods · %d readers · %d calls · %d bytes per preview · median %v · p95 %v", readers, calls.Load()/count, total/len(durations), durations[len(durations)/2], durations[(95*len(durations)-1)/100])
	}
	if delta := fileSize() - before; delta != 0 {
		t.Errorf("preview grew the journal by %d bytes", delta)
	}
}
