package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

// Run the real SDK against fixed-size Pod objects, including 4 KiB annotations.
// Pre-encode both RC85 and current pages outside the timed section.
func networkInventoryFixture(t testing.TB, count int) (*Server, *http.Client, *atomic.Int64) {
	t.Helper()
	rows := make([]string, count)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"metadata":{"namespace":"lab","name":"pod-%d","uid":"uid-%d","annotations":{"fixture":"%s"}},"spec":{"containers":[{"name":"demo","image":"example.invalid/demo"}]},"status":{"phase":"Running"}}`, i, i, strings.Repeat("x", 4096))
	}
	pages := map[[2]int]string{}
	for _, size := range []int{40, 100} {
		for start := 0; start < count; start += size {
			end := min(start+size, count)
			next := ""
			if end < count {
				next = strconv.Itoa(end)
			}
			pages[[2]int{size, start}] = fmt.Sprintf(`{"apiVersion":"v1","kind":"PodList","metadata":{"continue":%q},"items":[%s]}`, next, strings.Join(rows[start:end], ","))
		}
	}
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/namespaces/lab/pods" {
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
			return
		}
		q := r.URL.Query()
		size, _ := strconv.Atoi(q.Get("limit"))
		start, _ := strconv.Atoi(q.Get("continue"))
		raw, ok := pages[[2]int{size, start}]
		if !ok {
			http.Error(w, "unexpected inventory request", 400)
			return
		}
		io.WriteString(w, raw)
	}))
	t.Cleanup(upstream.Close)
	return &Server{Cluster: &kube.Connection{Base: upstream.URL}}, upstream.Client(), &calls
}

func checkNetworkInventory(t testing.TB, s *Server, c *http.Client, count int) {
	t.Helper()
	inv, err := s.lbWorkloadInventory(t.Context(), c, "lab")
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.pods) != count {
		t.Fatalf("got %d pods, want %d", len(inv.pods), count)
	}
	for i, p := range inv.pods {
		if p.Name != "pod-"+strconv.Itoa(i) || string(p.UID) != "uid-"+strconv.Itoa(i) {
			t.Fatalf("unexpected pod at %d", i)
		}
	}
}

func TestNetworkInventoryListBudget(t *testing.T) {
	for _, n := range []int{1, 100, 101, 500} {
		s, c, calls := networkInventoryFixture(t, n)
		checkNetworkInventory(t, s, c, n)
		if got, want := calls.Load(), int64(7+(n+99)/100); got > want {
			t.Errorf("%d pods took %d lists, budget %d", n, got, want)
		}
	}
}

func BenchmarkNetworkInventory(b *testing.B) {
	for _, n := range []int{1, 500} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			s, c, calls := networkInventoryFixture(b, n)
			b.ReportAllocs()
			for b.Loop() {
				checkNetworkInventory(b, s, c, n)
			}
			b.ReportMetric(float64(calls.Load())/float64(b.N), "lists/op")
		})
	}
}

func TestTargetInventoryListBudget(t *testing.T) {
	for _, tc := range []struct {
		disabled string
		want     int64
	}{{"", 15}, {"vms", 12}, {"workloads", 8}} {
		name := "mixed"
		if tc.disabled != "" {
			name = "without-" + tc.disabled
		}
		t.Run(name, func(t *testing.T) {
			s, c, calls := networkInventoryFixture(t, 500)
			reg, err := modules.New("")
			if err != nil {
				t.Fatal(err)
			}
			if tc.disabled != "" {
				if err := reg.Disable(tc.disabled); err != nil {
					t.Fatal(err)
				}
			}
			s.Mode = "cluster"
			s.Writes = true
			s.Modules = reg
			for i := 1; i <= 2; i++ {
				req := httptest.NewRequest("GET", "/api/v1/namespaces/lab/load-balancer-targets", nil)
				req.SetPathValue("ns", "lab")
				out := httptest.NewRecorder()
				if err := s.lbTargets(out, req, c); err != nil || !strings.Contains(out.Body.String(), `"warnings":[]`) {
					t.Fatal(err, out.Body.String())
				}
				if got := calls.Load(); got != int64(i)*tc.want {
					t.Fatalf("read %d: %d LISTs, want %d", i, got, int64(i)*tc.want)
				}
			}
		})
	}
}

func BenchmarkMixedTargets(b *testing.B) {
	s, c, calls := networkInventoryFixture(b, 500)
	var err error
	s.Modules, err = modules.New("")
	if err != nil {
		b.Fatal(err)
	}
	s.Mode = "cluster"
	s.Writes = true
	req := httptest.NewRequest("GET", "/api/v1/namespaces/lab/load-balancer-targets", nil)
	req.SetPathValue("ns", "lab")
	b.ReportAllocs()
	for b.Loop() {
		out := httptest.NewRecorder()
		if err := s.lbTargets(out, req, c); err != nil || !strings.Contains(out.Body.String(), `"warnings":[]`) {
			b.Fatal(err, out.Body.String())
		}
	}
	b.ReportMetric(float64(calls.Load())/float64(b.N), "lists/op")
}
