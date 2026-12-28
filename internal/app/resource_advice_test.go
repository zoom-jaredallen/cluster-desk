package app

import (
	"slices"
	"testing"
	"time"

	"github.com/prometheus/common/model"
)

func TestAdviceQuantiles(t *testing.T) {
	mib := float64(1 << 20)
	window := usageWindow{
		cpu:      slices.Repeat([]float64{0.2}, 20),
		memory:   append(slices.Repeat([]float64{256 * mib}, 19), 400*mib),
		expected: 20, riskCovered: true, comparable: true,
		cpuRequest: "500m", memoryRequest: "768Mi", replicas: 2,
	}
	got := recommendRequests(window)
	if got.CPU.P95 != 0.2 || got.CPU.Proposed != "250m" || got.Memory.P95 != 256*mib ||
		got.Memory.Peak != 400*mib || got.Memory.Proposed != "400Mi" ||
		got.CPU.ProjectedDelta != "-500m" || got.Memory.ProjectedDelta != "-736Mi" {
		t.Fatalf("unexpected advice: %+v", got)
	}
}

func TestAdviceGaps(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*usageWindow)
	}{
		{"89 percent", func(w *usageWindow) { w.cpu = w.cpu[:89]; w.memory = w.memory[:89] }},
		{"OOM", func(w *usageWindow) { w.oom = true }},
		{"throttling", func(w *usageWindow) { w.throttled = true }},
		{"missing risk coverage", func(w *usageWindow) { w.riskCovered = false }},
		{"mixed revisions", func(w *usageWindow) { w.comparable = false }},
		{"above limit", func(w *usageWindow) { w.cpuLimit = "20m"; w.memoryLimit = "32Mi" }},
		{"idle", func(w *usageWindow) {
			w.cpu = slices.Repeat([]float64{0}, 100)
			w.memory = slices.Repeat([]float64{0}, 100)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := usageWindow{
				cpu: slices.Repeat([]float64{0.2}, 100), memory: slices.Repeat([]float64{256 << 20}, 100),
				expected: 100, riskCovered: true, comparable: true, cpuRequest: "500m", memoryRequest: "768Mi",
			}
			tc.edit(&w)
			got := recommendRequests(w)
			if got.CPU.Proposed != "" || got.Memory.Proposed != "" || len(got.Reasons) == 0 {
				t.Fatalf("unsafe advice: %+v", got)
			}
		})
	}
}

func TestAdviceClaimForecast(t *testing.T) {
	end := time.Date(2026, 12, 28, 4, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		edit     func([]model.SamplePair, []model.SamplePair)
		estimate bool
	}{
		{"steady growth", func(_, _ []model.SamplePair) {}, true},
		{"capacity changed", func(_, size []model.SamplePair) { size[0].Value -= 40 }, false},
		{"usage shrank", func(used, _ []model.SamplePair) { used[3].Value = 1 }, false},
		{"sample reset", func(used, _ []model.SamplePair) { used[6].Timestamp = used[5].Timestamp }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			used, size := []model.SamplePair{}, []model.SamplePair{}
			for i := range 7 {
				stamp := model.TimeFromUnix(end.Add(time.Duration(i-6) * 24 * time.Hour).Unix())
				used = append(used, model.SamplePair{Timestamp: stamp, Value: model.SampleValue(10 + 5*i)})
				size = append(size, model.SamplePair{Timestamp: stamp, Value: 100})
			}
			tc.edit(used, size)
			out := estimateAdviceClaim(adviceClaim{Name: "data"}, used, size, end)
			if tc.estimate {
				if out.State != "estimated" || out.EarliestDays == nil || out.LatestDays == nil ||
					*out.EarliestDays != 12 || *out.LatestDays != 12 {
					t.Fatalf("unexpected growth estimate: %+v", out)
				}
			} else if out.EarliestDays != nil || out.LatestDays != nil {
				t.Fatalf("incomparable evidence produced a forecast: %+v", out)
			}
		})
	}
}
