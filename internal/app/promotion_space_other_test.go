//go:build !linux && !darwin

package app

import "testing"

func promotionAvailable(t *testing.T, _ string) uint64 {
	t.Log("free space unavailable on this platform")
	return 0
}
