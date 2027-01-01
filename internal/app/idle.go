package app

import (
	"runtime/metrics"
	"sync"
	"time"
)

// Give the runtime several minutes to scavenge normally after a burst.
// The timer is one-shot. A quiet server never schedules another collection.
const quietPeriod = 6 * time.Minute

type heapPressure struct{ allocated, free uint64 }

func readHeapPressure() heapPressure {
	samples := [...]metrics.Sample{{Name: "/gc/heap/allocs:bytes"}, {Name: "/memory/classes/heap/free:bytes"}}
	metrics.Read(samples[:])
	for _, s := range samples {
		if s.Value.Kind() != metrics.KindUint64 {
			return heapPressure{}
		}
	}
	return heapPressure{allocated: samples[0].Value.Uint64(), free: samples[1].Value.Uint64()}
}

type idleKey struct{}

type idleRelease struct {
	generation     uint64
	mu             sync.Mutex
	active         int
	armed, stopped bool
	timer          *time.Timer
	previous       uint64
	measure        func() heapPressure
	release        func()
}

func newIdleRelease(measure func() heapPressure, release func()) *idleRelease {
	return &idleRelease{measure: measure, release: release}
}

func (i *idleRelease) begin() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.active++
	if i.timer != nil {
		i.timer.Stop()
		i.timer = nil
	}
}

func (i *idleRelease) end(burst bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.active--
	i.armed = i.armed || burst
	if i.active == 0 && i.armed && !i.stopped {
		i.generation++
		generation := i.generation
		i.timer = time.AfterFunc(quietPeriod, func() { i.check(generation) })
	}
}

func (i *idleRelease) check(generation uint64) {
	i.mu.Lock()
	// Stop may have raced with a fired callback. Only the current timer
	// represents an uninterrupted quiet period.
	if i.generation != generation || i.timer == nil || i.stopped || i.active != 0 {
		i.mu.Unlock()
		return
	}
	i.timer = nil
	i.armed = false
	p := i.measure()
	// Count completely free pages only. Ignore slack in occupied spans.
	eligible := p.free >= 2<<20 && p.allocated >= i.previous+(16<<20)
	if eligible {
		i.previous = p.allocated
	}
	i.mu.Unlock()
	// Never block request admission behind the runtime collection.
	if eligible {
		i.release()
	}
}

func (i *idleRelease) stop() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.stopped = true
	if i.timer != nil {
		i.timer.Stop()
		i.timer = nil
	}
}
