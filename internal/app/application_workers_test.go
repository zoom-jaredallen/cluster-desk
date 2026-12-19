package app

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
)

func TestBoundedLaunchChecks(t *testing.T) {
	for _, n := range []int{1, 10, 50} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			var running, peak atomic.Int32
			second := make(chan struct{})
			results := checkLaunchRoutes(ctx, n, func(i int) client.LauncherApp {
				count := running.Add(1)
				defer running.Add(-1)
				if count > peak.Load() {
					peak.CompareAndSwap(count-1, count)
				}
				if i == 0 && n > 1 {
					select {
					case <-second:
					case <-ctx.Done():
					}
				}
				if i == 1 {
					close(second)
				}
				return client.LauncherApp{Name: fmt.Sprint(i)}
			})
			if ctx.Err() != nil || len(results) != n || peak.Load() > 2 {
				t.Fatal("unexpected concurrency", peak.Load(), ctx.Err())
			}
			for i, row := range results {
				if row.Name != fmt.Sprint(i) {
					t.Fatal("unstable order")
				}
			}
			cancel()
			checkLaunchRoutes(ctx, n, func(int) client.LauncherApp { t.Error("request after cancellation"); return client.LauncherApp{} })
		})
	}
}
