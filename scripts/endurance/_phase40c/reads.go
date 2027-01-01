// Private replay only. Copy into internal/kube alongside the instrumented
// list reader in a disposable build. Never log names, paths or selectors.
package kube

import (
	"context"
	"os"
	"strconv"
	"sync/atomic"
	"time"
)

var Replay atomic.Bool

func MeasureRead(ctx context.Context, kind, namespace string, size *int) func() {
	if !Replay.Load() {
		return func() {}
	}
	code := 0
	for i, name := range [...]string{"Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob", "Pod", "workloads"} {
		if kind == name {
			code = i + 1
			break
		}
	}
	if code == 0 {
		return func() {}
	}
	start := time.Now()
	return func() {
		var scoped, cancelled, n int
		if namespace != "" {
			scoped = 1
		}
		if ctx.Err() != nil {
			cancelled = 1
		}
		if size != nil {
			n = *size
		}
		var raw [128]byte
		b := append(raw[:0], "P40C"...)
		for _, v := range [...]int64{start.UnixMilli(), int64(code), int64(scoped), int64(cancelled), int64(n), time.Since(start).Microseconds()} {
			b = strconv.AppendInt(append(b, ' '), v, 10)
		}
		_, _ = os.Stderr.Write(append(b, '\n'))
	}
}
