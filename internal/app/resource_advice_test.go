package app

import (
	"slices"
	"testing"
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
