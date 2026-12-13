package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"runtime"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/sdk/viewer"
)

func openProject(dir string) (*os.Root, error) {
	if dir == "" {
		dir = "."
	}
	return os.OpenRoot(dir)
}

func projectManifest(root *os.Root) ([]byte, viewer.Report, error) {
	data, err := draftFile(root, "package/app.json", 64<<10)
	if err != nil {
		return nil, viewer.Report{}, err
	}
	report, err := viewer.Inspect(data)
	if err != nil {
		return nil, viewer.Report{}, fmt.Errorf("package/app.json: %w", err)
	}
	return data, report, nil
}

func runChecks(command string, args []string) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	iterations := 100
	if command == "benchmark" {
		flags.IntVar(&iterations, "iterations", 100, "projection count (1–10000)")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 1 {
		return errors.New("provide at most one viewer directory")
	}
	if iterations < 1 || iterations > 10000 {
		return errors.New("iterations must be between 1 and 10000")
	}
	root, err := openProject(flags.Arg(0))
	if err != nil {
		return err
	}
	defer root.Close()
	data, report, err := projectManifest(root)
	if err != nil {
		return err
	}
	if command == "test" {
		if err := verifyReport(root, data); err != nil {
			return err
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if command == "compatibility" {
		return enc.Encode(report)
	}
	counts := map[string]int{}
	for _, name := range []string{"samples.json", "samples-empty.json", "samples-not-ready.json"} {
		// Existing projects have a single fixture.
		if _, err := root.Lstat(name); name != "samples.json" && os.IsNotExist(err) {
			continue
		}
		fixture, err := draftFile(root, name, 1<<20)
		if err != nil {
			return err
		}
		result, err := viewer.Preview(data, fixture)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if command == "benchmark" {
			return benchmark(enc, report, data, fixture, len(result.Items), iterations)
		}
		counts[name] = len(result.Items)
		if name == "samples-empty.json" && len(result.Items) != 0 {
			return errors.New("samples-empty.json must produce zero rows")
		}
		if name == "samples-not-ready.json" && (len(result.Items) == 0 || result.Items[0].Status != "Not ready") {
			return errors.New("samples-not-ready.json must produce a not-ready first row")
		}
	}
	return enc.Encode(struct {
		viewer.Report
		Rows map[string]int `json:"fixtureRows"`
	}{report, counts})
}

// Measure only the warmed Go projection process. Disk, Kubernetes, browser
// rendering and the controller workload are outside this measurement.
func benchmark(enc *json.Encoder, report viewer.Report, data, fixture []byte, rows, iterations int) error {
	durations := make([]int64, iterations)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	cpuStart, _, startOK := processUsage()
	start := time.Now()
	for i := range durations {
		at := time.Now()
		if _, err := viewer.Preview(data, fixture); err != nil {
			return err
		}
		durations[i] = time.Since(at).Nanoseconds()
	}
	wall := time.Since(start)
	cpu, rss, endOK := processUsage()
	runtime.ReadMemStats(&after)
	slices.Sort(durations)
	metrics := map[string]any{
		"workload": "synthetic viewer projection", "sha256": report.SHA256,
		"os": runtime.GOOS, "arch": runtime.GOARCH, "goVersion": runtime.Version(),
		"iterations": iterations, "sampleRows": rows, "fixtureBytes": len(fixture), "wallNs": wall.Nanoseconds(),
		"p95Ns":          durations[(iterations*95-1)/100],
		"allocatedBytes": after.TotalAlloc - before.TotalAlloc,
		"processCpuNs":   nil, "processPeakRssBytes": nil,
	}
	if startOK && endOK {
		metrics["processCpuNs"] = cpu - cpuStart
		metrics["processPeakRssBytes"] = rss
	}
	return enc.Encode(metrics)
}
