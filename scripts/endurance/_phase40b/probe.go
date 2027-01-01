// Private Linux diagnostic build only. Copy into cmd/clusterdesk in an
// isolated worktree. No listener, request data, stack strings or heap dump.
package main

import (
	"os"
	"os/signal"
	"runtime"
	"runtime/metrics"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var names = [...]string{
	"/gc/heap/live:bytes", "/memory/classes/heap/objects:bytes",
	"/memory/classes/heap/unused:bytes", "/memory/classes/heap/free:bytes",
	"/memory/classes/heap/released:bytes", "/memory/classes/heap/stacks:bytes",
	"/gc/heap/allocs:bytes", "/gc/heap/frees:bytes", "/gc/cycles/total:gc-cycles",
	"/gc/cycles/forced:gc-cycles", "/gc/heap/goal:bytes", "/gc/heap/objects:objects",
	"/memory/classes/total:bytes", "/memory/classes/profiling/buckets:bytes",
	"/gc/scan/heap:bytes", "/sched/goroutines:goroutines",
}

func init() {
	if len(os.Args) == 2 && (os.Args[1] == "setup-code" || os.Args[1] == "verify-scheduled") {
		return
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGUSR1)
	go observeHeap(sig)
}

func observeHeap(sig <-chan os.Signal) {
	var samples [len(names)]metrics.Sample
	for i, n := range names {
		samples[i].Name = n
	}
	buf := make([]byte, 0, 1024)
	sample := func(kind string) {
		metrics.Read(samples[:])
		buf = append(buf[:0], "P40B "...)
		buf = append(buf, kind...)
		buf = strconv.AppendInt(append(buf, ' '), time.Now().UnixMilli(), 10)
		for _, x := range samples {
			if x.Value.Kind() != metrics.KindUint64 {
				return
			}
			buf = strconv.AppendUint(append(buf, ' '), x.Value.Uint64(), 10)
		}
		_, _ = os.Stderr.Write(append(buf, '\n'))
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	sample("start")
	for {
		select {
		case <-ticker.C:
			sample("tick")
		case <-sig:
			// Only requested after the independent observer has finished.
			sample("before")
			for range 3 {
				runtime.GC()
			}
			sample("collected")
			allocationSites()
			runtime.GC()
			sample("done")
		}
	}
}

// Attribute a sampled stack exactly once, prioritising the probe itself.
// These are raw sample bytes, not scaled estimates of population totals.
func allocationSites() {
	n, _ := runtime.MemProfile(nil, true)
	rows := make([]runtime.MemProfileRecord, n+128)
	n, ok := runtime.MemProfile(rows, true)
	if !ok {
		return
	}
	var totals [10][2]int64
	for _, row := range rows[:n] {
		k := owner(row.Stack())
		totals[k][0] += row.AllocBytes
		totals[k][1] += row.InUseBytes()
	}
	line := []byte("P40B sites")
	for _, r := range totals {
		for _, v := range r {
			line = strconv.AppendInt(append(line, ' '), v, 10)
		}
	}
	_, _ = os.Stderr.Write(append(line, '\n'))
}

func owner(stack []uintptr) int {
	k := 9
	frames := runtime.CallersFrames(stack)
	for {
		f, more := frames.Next()
		switch n := f.Function; {
		case strings.HasPrefix(n, "main.observeHeap"), strings.HasPrefix(n, "main.allocationSites"):
			return 0
		case strings.HasPrefix(n, "regexp."), strings.HasPrefix(n, "regexp/"):
			k = min(k, 1)
		case strings.Contains(n, "/internal/catalog."), strings.Contains(n, "/sdk/marketplace/"):
			k = min(k, 2)
		case strings.HasPrefix(n, "k8s.io/"), strings.HasPrefix(n, "sigs.k8s.io/"), strings.HasPrefix(n, "kubevirt.io/"):
			k = min(k, 3)
		case strings.HasPrefix(n, "encoding/json."):
			k = min(k, 4)
		case strings.Contains(n, "/internal/app."):
			k = min(k, 5)
		case strings.HasPrefix(n, "crypto/"):
			k = min(k, 6)
		case strings.HasPrefix(n, "net/http."):
			k = min(k, 7)
		case strings.HasPrefix(n, "runtime."):
			k = min(k, 8)
		}
		if !more {
			return k
		}
	}
}
