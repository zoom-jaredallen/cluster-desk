package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// Exercise the complete HTTP handler against pre-encoded loopback pages.
// Copy this file to an older release to compare identical work and list counts.
func BenchmarkInventoryReaders(b *testing.B) {
	pages := map[string]string{}
	for kind, count := range map[string]int{"virtualmachines": 100, "persistentvolumeclaims": 300} {
		for offset := 0; offset < count; offset += 100 {
			var items []any
			for i := offset; i < offset+100; i++ {
				id := fmt.Sprintf("%s-%d", kind, i)
				items = append(items, map[string]any{
					"metadata": map[string]string{"namespace": "lab", "name": id, "uid": id},
					"spec":     map[string]any{"storageClassName": "fast", "resources": map[string]any{"requests": map[string]string{"storage": "1Gi"}}},
					"status":   map[string]string{"phase": "Bound", "printableStatus": "Running"},
				})
			}
			next := ""
			if offset+100 < count {
				next = strconv.Itoa(offset + 100)
			}
			raw, _ := json.Marshal(map[string]any{"metadata": map[string]string{"continue": next}, "items": items})
			pages[kind+strconv.Itoa(offset)] = string(raw)
		}
	}
	var lists atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lists.Add(1)
		offset, _ := strconv.Atoi(r.URL.Query().Get("continue"))
		kind := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		page := pages[kind+strconv.Itoa(offset)]
		if page == "" {
			page = `{"items":[]}`
		}
		io.WriteString(w, page)
	}))
	defer up.Close()
	// Keep one HTTP/1.1 connection per concurrent fixture list. With five
	// independent readers the default idle pool exhausts loopback ports in
	// sustained runs. This is a benchmark setting, not a cluster tuning knob.
	up.Client().Transport.(*http.Transport).MaxIdleConnsPerHost = 5 * 6
	api := httptest.NewServer((&Server{Mode: "cluster", Cluster: &kube.Connection{Base: up.URL, Transport: up.Client().Transport}}).Handler())
	defer api.Close()
	api.Client().Transport.(*http.Transport).MaxIdleConnsPerHost = 5
	for _, tc := range []struct {
		name     string
		readers  int
		distinct bool
		section  string
	}{
		{"solo", 1, false, ""}, {"shared", 5, false, ""}, {"distinct", 5, true, ""},
		{"compute", 1, false, "&section=compute"}, {"disks", 1, false, "&section=disks"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			lists.Store(0)
			b.ReportAllocs()
			for range b.N {
				var wg sync.WaitGroup
				for i := range tc.readers {
					wg.Go(func() {
						req, _ := http.NewRequestWithContext(b.Context(), "GET", api.URL+"/api/v1/inventory?namespace=lab"+tc.section, nil)
						token := "fixture"
						if tc.distinct {
							token += strconv.Itoa(i)
						}
						req.Header.Set("Authorization", "Bearer "+token)
						resp, err := api.Client().Do(req)
						if err != nil {
							b.Error(err)
							return
						}
						defer resp.Body.Close()
						n, err := io.Copy(io.Discard, resp.Body)
						if resp.StatusCode != 200 || n < 100 || (tc.section == "" && n < 10000) || err != nil {
							b.Errorf("inventory: %d %d %v", resp.StatusCode, n, err)
						}
					})
				}
				wg.Wait()
			}
			b.ReportMetric(float64(lists.Load())/float64(b.N), "lists/op")
		})
	}
}
