package main

import (
	"strings"
	"testing"
)

func TestGuestResult(t *testing.T) {
	p := pin{Observation: strings.Repeat("a", 64), Reader: "10.246.77.8", Web: "10.246.77.6", Since: 970}
	for _, tc := range []struct {
		value        string
		valid, reply bool
	}{{"web 10.246.77.6", true, true}, {"wget: download timed out", true, false}, {"connection refused", false, false}, {"web 10.246.77.7", false, false}} {
		line := "990 reader=10.246.77.8 primary=web 10.246.77.6 secondary=" + tc.value + " control=web 10.246.77.6"
		m, err := parse(p, line, 1000)
		if (err == nil) != tc.valid || err == nil && (m.Checks[1].Observed != tc.reply || m.At != 990) {
			t.Fatal(tc, m, err)
		}
		if _, err := parse(p, line, 1100); err == nil {
			t.Fatal("stale sample")
		}
		if _, err := parse(p, strings.Replace(line, "control=web", "control=missing", 1), 1000); err == nil {
			t.Fatal("missing control")
		}
	}
}
