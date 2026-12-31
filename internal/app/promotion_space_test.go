//go:build linux || darwin

package app

import (
	"syscall"
	"testing"
)

func promotionAvailable(t *testing.T, file string) uint64 {
	t.Helper()
	var stats syscall.Statfs_t
	if err := syscall.Statfs(file, &stats); err != nil {
		t.Fatal(err)
	}
	return uint64(stats.Bavail) * uint64(stats.Bsize)
}
