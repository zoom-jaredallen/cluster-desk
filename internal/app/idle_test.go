package app

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestIdleRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		snapshot := heapPressure{allocated: 64 << 20, free: 4 << 20}
		idle := newIdleRelease(func() heapPressure { return snapshot }, func() { calls.Add(1) })
		defer idle.stop()
		wait := func(d time.Duration, want int32) {
			t.Helper()
			time.Sleep(d)
			synctest.Wait()
			if got := calls.Load(); got != want {
				t.Fatalf("got %d releases, want %d", got, want)
			}
		}
		idle.begin()
		idle.end(true)
		wait(quietPeriod-time.Second, 0)
		idle.begin()
		wait(quietPeriod, 0)
		idle.end(false)
		wait(quietPeriod-time.Second, 0)
		wait(time.Second, 1)
		wait(3*quietPeriod, 1)
		idle.begin()
		idle.end(false)
		wait(quietPeriod, 1)
		idle.begin()
		idle.end(true)
		wait(quietPeriod, 1) // No substantial new allocation.
		snapshot.allocated += 64 << 20
		snapshot.free = 128 << 10
		idle.begin()
		idle.end(true)
		wait(quietPeriod, 1)
		snapshot.free = 3 << 20
		idle.begin()
		idle.end(true)
		wait(quietPeriod, 2)
		snapshot.allocated += 64 << 20
		idle.begin()
		idle.end(true)
		idle.stop()
		wait(quietPeriod, 2)
	})
}
