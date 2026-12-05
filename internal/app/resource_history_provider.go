package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	prom "github.com/prometheus/client_golang/api"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

const (
	historyProviderTimeout = 4 * time.Second
	historyProviderBytes   = 256 << 10
	historyRateWindow      = 5 * time.Minute
)

type historyProvider struct {
	api   promv1.API
	slots chan struct{}
	state string
}

type historyProviderTransport struct{ next *http.Transport }

func (t historyProviderTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := t.next.RoundTrip(r)
	if err == nil {
		res.Body = http.MaxBytesReader(nil, res.Body, historyProviderBytes)
	}
	return res, err
}

func newHistoryProvider(address string) historyProvider {
	if address == "" {
		return historyProvider{state: "disabled"}
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(address, "#") {
		return historyProvider{state: "unavailable"}
	}
	transport := &http.Transport{
		DialContext:       (&net.Dialer{Timeout: historyProviderTimeout, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2: true,
		MaxConnsPerHost:   8, MaxIdleConnsPerHost: 8, IdleConnTimeout: 45 * time.Second,
		TLSHandshakeTimeout: historyProviderTimeout, MaxResponseHeaderBytes: 32 << 10,
	}
	h, err := prom.NewClient(prom.Config{
		Address: u.String(),
		Client: &http.Client{
			Timeout:       historyProviderTimeout,
			Transport:     historyProviderTransport{next: transport},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	})
	if err != nil {
		return historyProvider{state: "unavailable"}
	}
	return historyProvider{api: promv1.NewAPI(h), slots: make(chan struct{}, 8)}
}

type historyQuery struct {
	metric, unit, expression string
}

func historyQueries(selection historySelection, uid string) []historyQuery {
	if selection.scope == "node" || selection.scope == "cluster" {
		match := `job="node-exporter",node!=""`
		if selection.scope == "node" {
			match = `job="node-exporter",node=` + strconv.Quote(selection.name)
		}
		cpu := fmt.Sprintf(`node_cpu_seconds_total{%s,mode="idle"}`, match)
		memory := fmt.Sprintf(`max by (node) (node_memory_MemTotal_bytes{%[1]s}) - max by (node) (node_memory_MemAvailable_bytes{%[1]s})`, match)
		disk := match + `,mountpoint="/",fstype!~"tmpfs|overlay|rootfs"`
		storage := fmt.Sprintf(`max by (node) (node_filesystem_size_bytes{%[1]s} - node_filesystem_free_bytes{%[1]s})`, disk)
		return []historyQuery{
			{"cpu", "cores", fmt.Sprintf("sum(clamp(1 - max by (node, cpu) (rate(%[1]s[5m]) and %[1]s), 0, 1))", cpu)},
			{"memory", "bytes", "sum(" + memory + ")"},
			{"storage", "bytes", "sum(" + storage + ")"},
		}
	}
	match := `namespace=` + strconv.Quote(selection.namespace)
	if selection.scope == "pod" {
		// cgroupfs uses /pod<uid>/ and systemd uses -pod<uid_with_underscores>.slice/.
		// Require a full cgroup segment to avoid prefix matches and name reuse.
		id := ".*/pod" + regexp.QuoteMeta(uid) + "(/.*)?|.*[-/]pod" +
			regexp.QuoteMeta(strings.ReplaceAll(uid, "-", "_")) + `\.slice(/.*)?`
		match += `,pod=` + strconv.Quote(selection.name) + `,id=~` + strconv.Quote(id)
	}
	containerMatch := match + `,job="kubernetes-cadvisor",pod!="",container!="",container!="POD"`
	cpu := "container_cpu_usage_seconds_total{" + containerMatch + "}"
	memory := "container_memory_working_set_bytes{" + containerMatch + "}"
	queries := []historyQuery{
		{"cpu", "cores", fmt.Sprintf("sum(max by (namespace, pod, container, cpu) (rate(%[1]s[5m]) and %[1]s))", cpu)},
		{"memory", "bytes", "sum(max by (namespace, pod, container) (" + memory + "))"},
	}
	if selection.scope == "namespace" {
		storage := `kubelet_volume_stats_used_bytes{` + match + `,job="kubernetes-nodes",persistentvolumeclaim!=""}`
		queries = append(queries, historyQuery{"storage", "bytes", "sum(max by (namespace, persistentvolumeclaim) (" + storage + "))"})
	}
	return queries
}

func (p historyProvider) read(ctx context.Context, selection historySelection, target historyTarget, start, end time.Time, report *client.ResourceHistory) {
	if p.api == nil {
		report.State = p.state
		return
	}
	report.State = "noSamples"
	if target.identity != nil {
		created := target.identity.GetCreationTimestamp().Time
		if created.IsZero() {
			report.State = "unattributed"
			return
		}
		earliest := created.Add(historyRateWindow)
		if earliest.After(start) {
			steps := (earliest.Sub(start) + selection.step - 1) / selection.step
			start = start.Add(steps * selection.step)
		}
	}
	if start.After(end) {
		return
	}
	window := promv1.Range{Start: start, End: end, Step: selection.step}
	ctx, cancel := context.WithTimeout(ctx, historyProviderTimeout)
	defer cancel()
	queries := historyQueries(selection, report.UID)
	series := make([]client.ResourceHistorySeries, len(queries))
	var work sync.WaitGroup
	for i, query := range queries {
		work.Go(func() {
			series[i] = p.query(ctx, query, window)
		})
	}
	work.Wait()
	report.Series = series
	withSamples, degraded := 0, false
	for _, trace := range series {
		if len(trace.Samples) > 0 {
			withSamples++
		}
		degraded = degraded || trace.State == "partial" || trace.State == "unavailable"
	}
	switch {
	case withSamples != 0 && (degraded || withSamples != len(series)):
		report.State = "partial"
	case withSamples != 0:
		report.State = "available"
	case degraded:
		report.State = "unavailable"
	}
}

func (p historyProvider) query(ctx context.Context, q historyQuery, window promv1.Range) client.ResourceHistorySeries {
	series := client.ResourceHistorySeries{
		Metric: q.metric, Unit: q.unit, State: "unavailable", Samples: []client.ResourceHistorySample{},
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return series
	}
	value, warnings, _, err := p.api.QueryRange(ctx, q.expression, window, promv1.WithTimeout(3*time.Second))
	matrix, ok := value.(model.Matrix)
	if err != nil || !ok || len(matrix) > 1 {
		return series
	}
	series.State = "noSamples"
	if len(matrix) == 0 {
		if len(warnings) > 0 {
			series.State = "unavailable"
		}
		return series
	}
	stream := matrix[0]
	maxSamples := int(window.End.Sub(window.Start)/window.Step) + 1
	if stream == nil || len(stream.Values) > maxSamples || len(stream.Histograms) > 0 {
		series.State = "unavailable"
		return series
	}
	var previous time.Time
	for _, pair := range stream.Values {
		stamp, sample := pair.Timestamp.Time().UTC(), float64(pair.Value)
		if !stamp.After(previous) || stamp.Before(window.Start) || stamp.After(window.End) ||
			stamp.Sub(window.Start)%window.Step != 0 || !historyFinite(sample) {
			continue
		}
		series.Samples = append(series.Samples, client.ResourceHistorySample{Timestamp: historyTime(stamp), Value: sample})
		previous = stamp
	}
	switch {
	case len(series.Samples) > 0 && len(warnings) > 0:
		series.State = "partial"
	case len(series.Samples) > 0:
		series.State = "available"
	case len(warnings) > 0:
		series.State = "unavailable"
	}
	return series
}
