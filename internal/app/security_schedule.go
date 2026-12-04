package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
)

const maxMeasurements = 512 << 10

var fingerprint = regexp.MustCompile("^[a-f0-9]{64}$")

type measurement struct {
	Before string `json:"before"`
	After  string `json:"after"`
	At     int    `json:"at"`
	Source string `json:"source"`
	Checks []struct {
		Expected *bool `json:"expected"`
		Observed *bool `json:"observed"`
	} `json:"checks"`
}

// A scheduled run replaces its own snapshot. Never renew a sample's timestamp,
// merge incomplete runs, or let ordering resolve contradictory duplicates.
func scheduledReports(raw []byte, now int) (map[string]string, client.SGSchedule, error) {
	data := map[string]string{}
	summary := client.SGSchedule{At: now}
	var batch []measurement
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if len(raw) > maxMeasurements || dec.Decode(&batch) != nil || batch == nil || len(batch) > 256 || dec.Decode(new(any)) != io.EOF {
		summary.Rejected = 1
		return data, summary, errors.New("invalid measurement batch")
	}
	seen := map[string]int{}
	for _, m := range batch {
		seen[m.Before]++
	}
	for _, m := range batch {
		if !fingerprint.MatchString(m.Before) || m.Before != m.After || seen[m.Before] != 1 {
			summary.Rejected++
			continue
		}
		a, d, y, x := 0, 0, 0, 0
		complete := true
		for _, c := range m.Checks {
			if c.Expected == nil || c.Observed == nil {
				complete = false
				break
			}
			if *c.Expected {
				a++
				if *c.Observed {
					y++
				}
			} else {
				d++
				if *c.Observed {
					x++
				}
			}
		}
		report := sgReport{Observation: m.Before, At: m.At, Source: m.Source, Allowed: &a, Denied: &d, Replies: &y, Unexpected: &x}
		if !complete || report.evaluate(client.SGInterface{Enforcement: "Policy applied", Observation: m.Before}, now) == nil {
			summary.Rejected++
			continue
		}
		b, _ := json.Marshal(report)
		data[m.Before] = string(b)
		summary.Accepted++
		if report.verdict() == "Failed" {
			summary.Failed++
		}
	}
	return data, summary, nil
}

func readMeasurements() ([]byte, error) {
	return readBatch("/measurements", os.Getenv("CLUSTERDESK_CHECK_MODE") == "inputs")
}
func readBatch(dir string, optional bool) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	const file = "measurements.json"
	info, err := root.Stat(file)
	if errors.Is(err, os.ErrNotExist) && optional {
		return []byte("[]"), nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected regular measurement file")
	}
	f, err := root.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxMeasurements+1))
}

func RunScheduledVerification(ctx context.Context) error {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		return err
	}
	api, err := typed.NewForConfig(cfg)
	if err != nil {
		return err
	}
	maps := api.ConfigMaps(os.Getenv("CLUSTERDESK_CHECK_NAMESPACE"))
	cm, err := maps.Get(ctx, os.Getenv("CLUSTERDESK_CHECK_OUTPUT"), meta.GetOptions{})
	if err != nil {
		return err
	}
	if cm.Labels["security.clusterdesk.io/purpose"] != "verification" || cm.DeletionTimestamp != nil {
		return errors.New("unexpected report destination")
	}
	raw, readErr := readMeasurements()
	if readErr != nil {
		raw = nil
	}
	data, summary, err := scheduledReports(raw, int(time.Now().Unix()))
	if os.Getenv("CLUSTERDESK_CHECK_MODE") == "runner" && summary.Accepted+summary.Rejected == 0 {
		summary.Rejected = 1
		err = errors.New("runner returned no measurements")
	}
	b, _ := json.Marshal(summary)
	data["summary"] = string(b)
	cm.Data = data
	if _, e := maps.Update(ctx, cm, meta.UpdateOptions{}); e != nil {
		return e
	}
	fmt.Printf("accepted=%d failed=%d rejected=%d\n", summary.Accepted, summary.Failed, summary.Rejected)
	if readErr != nil {
		return readErr
	}
	if err != nil {
		return err
	}
	if summary.Failed+summary.Rejected > 0 {
		return errors.New("verification needs attention")
	}
	return nil
}

func readSchedule(ctx context.Context, api typed.CoreV1Interface, state *client.SGState, now int) {
	name := os.Getenv("CLUSTERDESK_CHECK_OUTPUT")
	if name == "" {
		return
	}
	interval, _ := strconv.Atoi(os.Getenv("CLUSTERDESK_CHECK_INTERVAL"))
	s := &client.SGSchedule{Name: name, Namespace: os.Getenv("CLUSTERDESK_CHECK_NAMESPACE"), Interval: interval, Mode: os.Getenv("CLUSTERDESK_CHECK_MODE"), Suspended: os.Getenv("CLUSTERDESK_CHECK_SUSPENDED") == "true", Status: "Waiting for first run"}
	state.Schedule = s
	if s.Suspended {
		s.Status = "Suspended"
		return
	}
	cm, err := api.ConfigMaps(os.Getenv("CLUSTERDESK_CHECK_NAMESPACE")).Get(ctx, name, meta.GetOptions{})
	if err != nil || cm.DeletionTimestamp != nil || cm.Labels["security.clusterdesk.io/purpose"] != "verification" {
		s.Status = "Reports unavailable"
		return
	}
	if cm.Data["summary"] == "" {
		if !cm.CreationTimestamp.IsZero() && int64(now)-cm.CreationTimestamp.Unix() > int64(interval*60+120) {
			s.Status = "Run overdue"
		}
		return
	}
	var last client.SGSchedule
	if json.Unmarshal([]byte(cm.Data["summary"]), &last) != nil || last.At <= 0 || last.At > now || last.Accepted < 0 || last.Accepted > 256 || last.Failed < 0 || last.Failed > last.Accepted || last.Rejected < 0 || last.Rejected > 256 {
		s.Status = "Invalid run summary"
		return
	}
	s.At, s.Accepted, s.Failed, s.Rejected = last.At, last.Accepted, last.Failed, last.Rejected
	switch {
	case now-last.At > interval*60+120:
		s.Status = "Run overdue"
		return
	case s.Rejected+s.Failed > 0:
		s.Status = "Needs attention"
	case s.Accepted == 0:
		s.Status = "Waiting for measurements"
	default:
		s.Status = "Reports processed"
	}
	for i := range state.Interfaces {
		n := &state.Interfaces[i]
		var r sgReport
		if raw := cm.Data[n.Observation]; raw != "" && json.Unmarshal([]byte(raw), &r) == nil {
			v := r.evaluate(*n, now)
			if v != nil && (n.Verification == nil || v.At > n.Verification.At || v.At == n.Verification.At && v.Outcome == "Failed") {
				n.Verification = v
				s.Matched++
			}
		}
	}
}
