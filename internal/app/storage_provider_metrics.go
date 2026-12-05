package app

import (
	"cmp"
	"context"
	"math"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	prom "github.com/prometheus/client_golang/api"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

const (
	longhornMetricsTimeout = 4 * time.Second
	longhornMetricsBytes   = 384 << 10
	longhornMetricNodes    = 12
	longhornMetricSamples  = 400
)

type longhornMetrics struct {
	api         promv1.API
	unavailable string
}

type longhornMetricsTransport struct{ next *http.Transport }

func (t longhornMetricsTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := t.next.RoundTrip(r)
	if err == nil {
		res.Body = http.MaxBytesReader(nil, res.Body, longhornMetricsBytes)
	}
	return res, err
}

func newLonghornMetrics(address string) longhornMetrics {
	if address == "" {
		return longhornMetrics{unavailable: "disabled"}
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || strings.Contains(address, "#") {
		return longhornMetrics{unavailable: "unavailable"}
	}
	transport := &http.Transport{
		DialContext:       (&net.Dialer{Timeout: longhornMetricsTimeout, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2: true,
		MaxConnsPerHost:   6, MaxIdleConnsPerHost: 6, IdleConnTimeout: 45 * time.Second,
		TLSHandshakeTimeout: longhornMetricsTimeout, MaxResponseHeaderBytes: 32 << 10,
	}
	h, err := prom.NewClient(prom.Config{
		Address: u.String(),
		Client: &http.Client{
			Timeout:       longhornMetricsTimeout,
			Transport:     longhornMetricsTransport{next: transport},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	})
	if err != nil {
		return longhornMetrics{unavailable: "unavailable"}
	}
	return longhornMetrics{api: promv1.NewAPI(h)}
}

type longhornMetric struct{ key, metric string }

var longhornMetricQueries = [...]longhornMetric{
	{"readIops", "longhorn_volume_read_iops"},
	{"writeIops", "longhorn_volume_write_iops"},
	{"readLatency", "longhorn_volume_read_latency"},
	{"writeLatency", "longhorn_volume_write_latency"},
	{"readThroughput", "longhorn_volume_read_throughput"},
	{"writeThroughput", "longhorn_volume_write_throughput"},
}

func longhornHistoryWindow(key string) (time.Duration, time.Duration) {
	switch key {
	case "1h":
		return time.Hour, 15 * time.Second
	case "6h":
		return 6 * time.Hour, time.Minute
	case "24h":
		return 24 * time.Hour, 5 * time.Minute
	}
	return 0, 0
}

func (s *Server) longhornHistory(metrics longhornMetrics) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
		w.Header().Set("Cache-Control", "no-store")
		if !s.longhornMetricsAllowed(r) {
			return kube.E(403, "Longhorn I/O history requires local access or unrestricted managed administration.")
		}
		params, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			return kube.E(400, "Invalid Longhorn history parameters.")
		}
		for key, values := range params {
			if len(values) != 1 || (key != "namespace" && key != "uid" && key != "window") {
				return kube.E(400, "Invalid Longhorn history parameters.")
			}
		}
		uid, window := params.Get("uid"), params.Get("window")
		if window == "" {
			window = "1h"
		}
		duration, step := longhornHistoryWindow(window)
		if uid == "" || len(uid) > 128 || duration == 0 {
			return kube.E(400, "Choose a valid volume identity and history window.")
		}
		q, err := s.longhornRequest(w, r, h)
		if err != nil {
			return err
		}
		item, err := q.volume(r.PathValue("name"))
		if err != nil {
			return err
		}
		volume := projectLonghornVolume(item)
		if q.scope != "" && volume.Namespace != q.scope {
			return kube.E(404, "The Longhorn volume is unavailable in this namespace.")
		}
		if volume.UID != uid || item.GetDeletionTimestamp() != nil {
			return kube.E(409, "The Longhorn volume identity changed. Refresh its details.")
		}
		report := client.LonghornMetrics{Window: window, Series: []client.LonghornMetricSeries{}}
		if metrics.api == nil {
			report.State = metrics.unavailable
			output(w, 200, report)
			return nil
		}
		pvc, pv, err := q.liveBinding(volume)
		if q.ctx.Err() != nil {
			return q.ctx.Err()
		}
		if err != nil && longhornHTTPCode(err) != 404 {
			report.State = "unavailable"
		} else if pvc == nil || item.GetCreationTimestamp().Time.IsZero() || pvc.CreationTimestamp.IsZero() || pv.CreationTimestamp.IsZero() {
			report.State = "unbound"
		} else {
			end := time.Now().UTC().Truncate(step)
			start := end.Add(-duration)
			for _, created := range []time.Time{item.GetCreationTimestamp().Time, pvc.CreationTimestamp.Time, pv.CreationTimestamp.Time} {
				if created.After(start) {
					start = created.UTC().Truncate(step).Add(step)
				}
			}
			report.Start = start.Format(time.RFC3339)
			report.End = end.Format(time.RFC3339)
			seconds := int(step.Seconds())
			report.StepSeconds = &seconds
			report.State = "noSamples"
			if !start.After(end) {
				metrics.query(q.ctx, volume, promv1.Range{Start: start, End: end, Step: step}, &report)
			}
		}
		if q.ctx.Err() != nil {
			return q.ctx.Err()
		}
		output(w, 200, report)
		return nil
	}
}

func (m longhornMetrics) query(ctx context.Context, volume client.LonghornVolume, window promv1.Range, report *client.LonghornMetrics) {
	ctx, cancel := context.WithTimeout(ctx, longhornMetricsTimeout)
	defer cancel()
	match := "{volume=" + strconv.Quote(volume.Name) +
		",pvc=" + strconv.Quote(volume.Claim) + ",pvc_namespace=" + strconv.Quote(volume.Namespace) + "}"
	type result struct {
		series []client.LonghornMetricSeries
		failed bool
	}
	var results [len(longhornMetricQueries)]result
	var work sync.WaitGroup
	for i, metric := range longhornMetricQueries {
		work.Go(func() {
			query := "max by (node) (" + metric.metric + match + ")"
			value, warnings, _, err := m.api.QueryRange(ctx, query, window, promv1.WithTimeout(3*time.Second))
			matrix, ok := value.(model.Matrix)
			if err != nil || !ok || len(matrix) > longhornMetricNodes {
				results[i].failed = true
				return
			}
			results[i].failed = len(warnings) > 0
			seen := make(map[string]bool)
			for _, stream := range matrix {
				series, valid := projectLonghornSeries(metric.key, stream, window)
				if !valid || seen[series.Node] {
					results[i].failed = true
					continue
				}
				seen[series.Node] = true
				if len(series.Samples) != 0 {
					results[i].series = append(results[i].series, series)
				}
			}
		})
	}
	work.Wait()
	failed := false
	for _, res := range results {
		failed = failed || res.failed
		slices.SortFunc(res.series, func(a, b client.LonghornMetricSeries) int { return cmp.Compare(a.Node, b.Node) })
		report.Series = append(report.Series, res.series...)
	}
	switch {
	case failed && len(report.Series) > 0:
		report.State = "partial"
	case failed:
		report.State = "unavailable"
	case len(report.Series) > 0:
		report.State = "available"
	}
}

func projectLonghornSeries(metric string, stream *model.SampleStream, window promv1.Range) (client.LonghornMetricSeries, bool) {
	series := client.LonghornMetricSeries{Metric: metric, Samples: []client.LonghornMetricSample{}}
	if stream == nil || len(stream.Values) > longhornMetricSamples {
		return series, false
	}
	series.Node = string(stream.Metric["node"])
	if series.Node != "" && !kube.Name(series.Node) {
		return series, false
	}
	previous := time.Time{}
	for _, pair := range stream.Values {
		stamp, value := pair.Timestamp.Time().UTC(), float64(pair.Value)
		if !stamp.After(previous) || stamp.Before(window.Start) || stamp.After(window.End) || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			continue
		}
		series.Samples = append(series.Samples, client.LonghornMetricSample{Timestamp: stamp.Format(time.RFC3339Nano), Value: value})
		previous = stamp
	}
	return series, true
}
