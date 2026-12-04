package app

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"unicode"

	"clusterdesk.local/clusterdesk/api/client"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
)

// An independent workload check publishes measured counts. The server derives
// the verdict and never accepts a caller-supplied success flag or destination.
type sgReport struct {
	Observation string `json:"observation"`
	At          int    `json:"at"`
	Source      string `json:"source"`
	Allowed     *int   `json:"allowed"`
	Denied      *int   `json:"denied"`
	Replies     *int   `json:"replies"`
	Unexpected  *int   `json:"unexpected"`
}

func (r sgReport) evaluate(n client.SGInterface, now int) *client.SGVerification {
	if n.Enforcement != "Policy applied" || len(n.Observation) != 64 || n.Observation != r.Observation ||
		r.At <= 0 || r.At > now || now-r.At >= 900 || strings.TrimSpace(r.Source) == "" || len(r.Source) > 96 || strings.IndexFunc(r.Source, func(c rune) bool { return !unicode.IsPrint(c) }) >= 0 ||
		r.Allowed == nil || r.Denied == nil || r.Replies == nil || r.Unexpected == nil {
		return nil
	}
	a, d, y, x := *r.Allowed, *r.Denied, *r.Replies, *r.Unexpected
	if a < 1 || d < 1 || y < 0 || y > a || x < 0 || x > d {
		return nil
	}
	verdict := r.verdict()
	return &client.SGVerification{Outcome: verdict, At: r.At, Expires: r.At + 900, Source: r.Source, Allowed: a, Denied: d, Replies: y, Unexpected: x}
}
func (r sgReport) verdict() string {
	if *r.Replies == *r.Allowed && *r.Unexpected == 0 {
		return "Verified"
	}
	return "Failed"
}
func sgVerify(ctx context.Context, api typed.CoreV1Interface, state *client.SGState, now int64) {
	defer readSchedule(ctx, api, state, int(now))
	ns := os.Getenv("CLUSTERDESK_VERIFICATION_NAMESPACE")
	if ns == "" {
		return
	}
	cm, err := api.ConfigMaps(ns).Get(ctx, "clusterdesk-traffic-reports", meta.GetOptions{})
	if resourceMissing(err) {
		return
	}
	if err != nil || cm.DeletionTimestamp != nil {
		state.Warnings = append(state.Warnings, "Traffic reports unavailable. Check read access to the verification namespace.")
		return
	}
	for i := range state.Interfaces {
		n := &state.Interfaces[i]
		raw, ok := cm.Data[n.Observation]
		if !ok || n.Observation == "" {
			continue
		}
		var report sgReport
		if json.Unmarshal([]byte(raw), &report) == nil {
			n.Verification = report.evaluate(*n, int(now))
		}
	}
}
