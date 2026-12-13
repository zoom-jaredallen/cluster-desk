//go:build linux || darwin

package main

import (
	"runtime"
	"syscall"
)

func processUsage() (cpuNs, peakBytes int64, ok bool) {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		return 0, 0, false
	}
	peakBytes = int64(r.Maxrss)
	if runtime.GOOS == "linux" {
		peakBytes *= 1024
	}
	return r.Utime.Nano() + r.Stime.Nano(), peakBytes, true
}
