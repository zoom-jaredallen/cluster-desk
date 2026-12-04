package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestScheduledMeasurements(t *testing.T) {
	key := strings.Repeat("a", 64)
	sample := func(after string, at int, observed string) string {
		return fmt.Sprintf(`{"before":%q,"after":%q,"at":%d,"source":"paired guest","checks":[{"expected":true,"observed":true},{"expected":false,"observed":%s}]}`, key, after, at, observed)
	}
	for _, tc := range []struct {
		name, input, outcome string
		rejected             int
	}{
		{"passed", sample(key, 100, "false"), "Verified", 0},
		{"failed", sample(key, 100, "true"), "Failed", 0},
		{"changed", sample("other", 100, "false"), "", 1},
		{"expired", sample(key, 1, "false"), "", 1},
		{"future", sample(key, 1001, "false"), "", 1},
		{"unknown", sample(key, 100, "null"), "", 1},
		{"duplicate", sample(key, 100, "false") + "," + sample(key, 100, "true"), "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, summary, err := scheduledReports([]byte("["+tc.input+"]"), 990)
			if err != nil || summary.Rejected != tc.rejected {
				t.Fatal(summary, err)
			}
			if tc.outcome == "" {
				if data[key] != "" {
					t.Fatal("unexpected evidence")
				}
				return
			}
			var r sgReport
			if json.Unmarshal([]byte(data[key]), &r) != nil || r.At != 100 || r.verdict() != tc.outcome {
				t.Fatal(r)
			}
		})
	}
}

func TestBatchFiles(t *testing.T) {
	dir := t.TempDir()
	if raw, err := readBatch(dir, true); err != nil || string(raw) != "[]" {
		t.Fatal(err)
	}
	if _, err := readBatch(dir, false); err == nil {
		t.Fatal("missing runner result")
	}
	if err := os.Symlink("../outside", dir+"/measurements.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := readBatch(dir, false); err == nil {
		t.Fatal("outside link")
	}
	dir = t.TempDir()
	if err := os.WriteFile(dir+"/data", []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("data", dir+"/measurements.json"); err != nil {
		t.Fatal(err)
	}
	if raw, err := readBatch(dir, true); err != nil || string(raw) != "[]" {
		t.Fatal(err)
	}
	for _, bad := range []string{"null", "[] []", `[{"success":true}]`, strings.Repeat(" ", maxMeasurements) + "[]"} {
		if _, _, err := scheduledReports([]byte(bad), 100); err == nil {
			t.Fatal("accepted invalid batch")
		}
	}
}
