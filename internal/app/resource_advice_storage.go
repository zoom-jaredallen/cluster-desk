package app

import (
	"context"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

type adviceClaim struct {
	Name          string  `json:"name"`
	UID           string  `json:"uid,omitempty"`
	State         string  `json:"state"`
	Samples       int     `json:"samples"`
	UsedBytes     float64 `json:"usedBytes,omitempty"`
	CapacityBytes float64 `json:"capacityBytes,omitempty"`
	EarliestDays  *int    `json:"earliestDays,omitempty"`
	LatestDays    *int    `json:"latestDays,omitempty"`
}

func (a *adviceService) claimHistory(ctx context.Context, k *kube.Clients, s adviceSelection, spec *core.PodSpec, duration time.Duration, now time.Time, state string) []adviceClaim {
	names := []string{}
	for _, v := range spec.Volumes {
		if claim := v.PersistentVolumeClaim; claim != nil && storageValidName(claim.ClaimName) {
			names = append(names, claim.ClaimName)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	out := make([]adviceClaim, len(names))
	for i, name := range names {
		out[i] = adviceClaim{Name: name, State: state}
	}
	if state != "available" || len(names) == 0 {
		return out
	}
	api, err := k.CoreV1()
	if err != nil {
		for i := range out {
			out[i].State = "unavailable"
		}
		return out
	}
	if len(names) > adviceMaxClaims {
		for i := range out {
			out[i].State = "partial"
		}
		return out
	}
	// Compare both gauges at the same UTC evaluation times.
	end := now.UTC().Truncate(time.Minute)
	window := promv1.Range{Start: end.Add(-duration), End: end, Step: 24 * time.Hour}
	ctx, cancel := context.WithTimeout(ctx, historyProviderTimeout)
	defer cancel()
	var work sync.WaitGroup
	for i, name := range names {
		work.Go(func() { out[i] = a.provider.adviceClaim(ctx, api, s.namespace, name, window) })
	}
	work.Wait()
	return out
}

func comparableAdviceClaim(claim *core.PersistentVolumeClaim, ns, name string) bool {
	return diagnosticIdentity(claim, ns, name) && historyUID.MatchString(string(claim.UID)) && !claim.CreationTimestamp.IsZero() &&
		claim.DeletionTimestamp == nil && claim.Status.Phase == core.ClaimBound && storageValidName(claim.Spec.VolumeName) &&
		(claim.Spec.VolumeMode == nil || *claim.Spec.VolumeMode == core.PersistentVolumeFilesystem) &&
		!slices.ContainsFunc(claim.Status.Conditions, func(c core.PersistentVolumeClaimCondition) bool {
			return c.Status == core.ConditionTrue && (c.Type == core.PersistentVolumeClaimResizing || c.Type == core.PersistentVolumeClaimFileSystemResizePending)
		})
}

func (p historyProvider) adviceClaim(ctx context.Context, api coreclient.CoreV1Interface, ns, name string, window promv1.Range) adviceClaim {
	out := adviceClaim{Name: name, State: "incomparable"}
	claims := api.PersistentVolumeClaims(ns)
	claim, err := claims.Get(ctx, name, meta.GetOptions{})
	if err != nil {
		out.State = storageReadState(err, false)
		return out
	}
	if !comparableAdviceClaim(claim, ns, name) {
		return out
	}
	out.UID = string(claim.UID)
	earliest := claim.CreationTimestamp.Time.Add(historyRateWindow)
	if window.Start.Before(earliest) {
		steps := (earliest.Sub(window.Start) + window.Step - 1) / window.Step
		window.Start = window.Start.Add(steps * window.Step)
	}
	if window.Start.After(window.End) {
		out.State = "noSamples"
		return out
	}
	match := `{job="kubernetes-nodes",namespace=` + strconv.Quote(ns) + `,persistentvolumeclaim=` + strconv.Quote(name) + "}"
	expect := map[adviceTraceKey]bool{{pod: name}: true}
	var values [2]adviceTraces
	var work sync.WaitGroup
	for i, metric := range []string{"kubelet_volume_stats_used_bytes", "kubelet_volume_stats_capacity_bytes"} {
		work.Go(func() {
			values[i] = p.adviceRange(ctx, "max by (persistentvolumeclaim) ("+metric+match+")", window, expect, func(m model.Metric) adviceTraceKey {
				return adviceTraceKey{pod: string(m["persistentvolumeclaim"])}
			})
		})
	}
	work.Wait()
	for _, trace := range values {
		if trace.state != "available" {
			out.State = trace.state
			return out
		}
	}
	current, err := claims.Get(ctx, name, meta.GetOptions{})
	if err != nil || !comparableAdviceClaim(current, ns, name) || current.UID != claim.UID || current.ResourceVersion != claim.ResourceVersion {
		out.UID, out.State = "", "incomparable"
		return out
	}
	key := adviceTraceKey{pod: name}
	return estimateAdviceClaim(out, values[0].streams[key], values[1].streams[key], window.End)
}

func estimateAdviceClaim(out adviceClaim, used, capacity []model.SamplePair, end time.Time) adviceClaim {
	out.Samples = min(len(used), len(capacity))
	if out.Samples == 0 {
		out.State = "noSamples"
		return out
	}
	out.State = "incomparable"
	if len(used) != len(capacity) || len(used) < 7 || !used[len(used)-1].Timestamp.Time().Equal(end) {
		return out
	}
	limit := float64(capacity[0].Value)
	low, high := math.Inf(1), float64(0)
	for i, sample := range used {
		v := float64(sample.Value)
		if sample.Timestamp != capacity[i].Timestamp || limit <= 0 || float64(capacity[i].Value) != limit || v < 0 || v > limit {
			return out
		}
		if i > 0 {
			growth := v - float64(used[i-1].Value)
			if sample.Timestamp.Sub(used[i-1].Timestamp) != 24*time.Hour || growth <= 0 {
				return out
			}
			low, high = min(low, growth), max(high, growth)
		}
	}
	out.UsedBytes, out.CapacityBytes = float64(used[len(used)-1].Value), limit
	remaining := limit - out.UsedBytes
	early, late := math.Floor(remaining/high), math.Ceil(remaining/low)
	if late > 3650 {
		out.State = "lowGrowth"
		return out
	}
	first, last := int(early), int(late)
	out.EarliestDays, out.LatestDays, out.State = &first, &last, "estimated"
	return out
}
