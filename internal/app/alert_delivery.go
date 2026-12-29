package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"github.com/prometheus/common/model"
)

// This adapter uses a trusted, single-cluster Alertmanager v2 origin. It never
// forwards Kubernetes credentials, user-selected URLs or arbitrary matchers.
const alertBase = "/api/v1/operations/alerts"

type managerAlert struct {
	Fingerprint string            `json:"fingerprint"`
	Labels      map[string]string `json:"labels"`
	StartsAt    time.Time         `json:"startsAt"`
	Status      struct {
		SilencedBy []string `json:"silencedBy"`
	} `json:"status"`
	Receivers []struct {
		Name string `json:"name"`
	} `json:"receivers"`
}
type alertMatcher struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	IsRegex bool   `json:"isRegex"`
	IsEqual bool   `json:"isEqual"`
}
type alertSilence struct {
	ID        string         `json:"id,omitempty"`
	Matchers  []alertMatcher `json:"matchers"`
	StartsAt  time.Time      `json:"startsAt"`
	EndsAt    time.Time      `json:"endsAt"`
	CreatedBy string         `json:"createdBy"`
	Comment   string         `json:"comment"`
}

type silenceTicket struct {
	result  client.SilenceResult
	alert   managerAlert
	body    alertSilence
	expires time.Time
	busy    bool
}
type alertDelivery struct {
	origin  string
	enabled bool
	prom    historyProvider
	now     func() time.Time
	http    *http.Client
	mu      sync.Mutex
	tickets map[string]*silenceTicket
}

func newAlertDelivery(origin, prometheus string, enabled bool) *alertDelivery {
	d := &alertDelivery{now: time.Now, prom: newHistoryProvider(prometheus), tickets: map[string]*silenceTicket{}}
	u, err := url.Parse(origin)
	if err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil && (u.Path == "" || u.Path == "/") && !strings.ContainsAny(origin, "?#") {
		d.origin = strings.TrimSuffix(origin, "/")
		d.enabled = enabled
		d.http = &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{MaxConnsPerHost: 4, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 32 << 10}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return d
}

var alertUnavailable = kube.E(502, "Alertmanager is unavailable. Check the provider and refresh.")
var alertConflict = kube.E(409, "The alert or review changed. Refresh before reviewing again.")

func (d *alertDelivery) call(ctx context.Context, path string, in, out any) error {
	if d.origin == "" {
		return alertUnavailable
	}
	method := http.MethodGet
	var body io.Reader
	if in != nil {
		method = http.MethodPost
		raw, err := json.Marshal(in)
		if err != nil {
			return alertUnavailable
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, d.origin+"/api/v2/"+path, body)
	if err != nil {
		return alertUnavailable
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := d.http.Do(req)
	if err != nil {
		return alertUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return alertUnavailable
	}
	raw, err := io.ReadAll(http.MaxBytesReader(nil, res.Body, 512<<10))
	if err != nil || json.Unmarshal(raw, out) != nil {
		return alertUnavailable
	}
	return nil
}

var alertLabelName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]{0,127}$")

func (a managerAlert) projection() (client.DeliveryAlert, bool) {
	l := a.Labels
	if !alertLabelName.MatchString(l["alertname"]) || !kube.Label(l["namespace"]) || !kube.Name(l["pod"]) ||
		!historyUID.MatchString(l["uid"]) || !historyUID.MatchString(a.Fingerprint) || a.StartsAt.IsZero() {
		return client.DeliveryAlert{}, false
	}
	row := client.DeliveryAlert{Fingerprint: a.Fingerprint, Rule: l["alertname"], Namespace: l["namespace"], Pod: l["pod"], UID: l["uid"], Severity: "warning", StartsAt: a.StartsAt.UTC().Format(time.RFC3339Nano), Silenced: len(a.Status.SilencedBy) > 0}
	if l["severity"] == "critical" || l["severity"] == "info" {
		row.Severity = l["severity"]
	}
	var receivers []string
	for _, r := range a.Receivers {
		if len(receivers) < 8 && len(r.Name) <= 80 {
			receivers = append(receivers, r.Name)
		}
	}
	row.Receiver = strings.Join(receivers, ", ")
	row.CanSilence = !row.Silenced && len(l) <= 32
	for key, value := range l {
		if !alertLabelName.MatchString(key) || value == "" || len(value) > 256 {
			row.CanSilence = false
		}
	}
	return row, true
}

func (d *alertDelivery) current(ctx context.Context, fingerprint string) (managerAlert, error) {
	var alerts []managerAlert
	if err := d.call(ctx, "alerts", nil, &alerts); err != nil {
		return managerAlert{}, err
	}
	var match managerAlert
	for _, a := range alerts {
		if a.Fingerprint != fingerprint {
			continue
		}
		item, ok := a.projection()
		if !ok || !item.CanSilence || match.Fingerprint != "" {
			return managerAlert{}, alertConflict
		}
		match = a
	}
	if match.Fingerprint == "" {
		return managerAlert{}, alertConflict
	}
	return match, nil
}

func (d *alertDelivery) review(ctx context.Context, actor string, in client.SilenceRequest) (client.SilenceResult, error) {
	var empty client.SilenceResult
	if !d.enabled || actor == "" {
		return empty, kube.E(403, "Silencing disabled.")
	}
	if !historyUID.MatchString(in.Fingerprint) || !slices.Contains([]int{5, 15, 60}, in.Minutes) || !slices.Contains([]string{"maintenance", "investigating", "scheduled restart"}, in.Reason) {
		return empty, kube.E(400, "Choose a current alert, reason and duration.")
	}
	a, err := d.current(ctx, in.Fingerprint)
	if err != nil {
		return empty, err
	}
	now := d.now().UTC()
	id := rand.Text()
	end := now.Add(time.Duration(in.Minutes) * time.Minute)
	expires := now.Add(2 * time.Minute)
	res := client.SilenceResult{ReviewId: id, Rule: a.Labels["alertname"], Namespace: a.Labels["namespace"], Pod: a.Labels["pod"], UID: a.Labels["uid"], State: "review", ExpiresAt: expires.Format(time.RFC3339Nano), EndsAt: end.Format(time.RFC3339Nano)}
	body := alertSilence{CreatedBy: actor, Comment: "Cluster Desk " + id + " " + in.Reason, StartsAt: now, EndsAt: end}
	for _, k := range slices.Sorted(maps.Keys(a.Labels)) {
		body.Matchers = append(body.Matchers, alertMatcher{Name: k, Value: a.Labels[k], IsEqual: true})
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for key, t := range d.tickets {
		if !t.busy && !now.Before(t.expires) {
			delete(d.tickets, key)
		}
	}
	if len(d.tickets) >= 128 {
		return empty, kube.E(429, "Too many pending reviews. Wait two minutes.")
	}
	d.tickets[id] = &silenceTicket{result: res, alert: a, body: body, expires: expires}
	return res, nil
}

func (d *alertDelivery) receipt(ctx context.Context, t *silenceTicket) string {
	var existing []alertSilence
	if d.call(ctx, "silences", nil, &existing) != nil {
		return ""
	}
	for _, s := range existing {
		if s.Comment == t.body.Comment && s.CreatedBy == t.body.CreatedBy && s.EndsAt.Unix() == t.body.EndsAt.Unix() && len(s.Matchers) == len(t.body.Matchers) {
			valid := true
			for _, m := range t.body.Matchers {
				valid = valid && slices.Contains(s.Matchers, m)
			}
			if valid && historyUID.MatchString(s.ID) {
				return s.ID
			}
		}
	}
	return ""
}

// Never POST again after an uncertain response, including concurrent retries.
// Reviews are process-local. A restart invalidates outstanding confirmations.
func (d *alertDelivery) apply(ctx context.Context, actor string, in client.SilenceApply) (client.SilenceResult, error) {
	return d.resolveSilence(ctx, actor, in, true)
}

// A receipt lookup never initiates a provider write. Retire an unused ticket
// while holding the lock so a delayed apply cannot overtake "not submitted".
func (d *alertDelivery) resolveSilence(ctx context.Context, actor string, in client.SilenceApply, submit bool) (client.SilenceResult, error) {
	var empty client.SilenceResult
	d.mu.Lock()
	t := d.tickets[in.ReviewId]
	if !d.enabled || t == nil || t.busy || t.body.CreatedBy != actor || t.result.Rule != in.Confirm || !d.now().Before(t.expires) {
		d.mu.Unlock()
		return empty, alertConflict
	}
	if !submit && t.result.State == "review" {
		t.result.State = "not-submitted"
	}
	if t.result.State == "not-submitted" {
		d.mu.Unlock()
		if submit {
			return empty, alertConflict
		}
		return t.result, nil
	}
	t.busy = true
	d.mu.Unlock()
	defer func() { d.mu.Lock(); t.busy = false; d.mu.Unlock() }()
	if t.result.State == "accepted" {
		return t.result, nil
	}
	if t.result.State == "review" {
		a, err := d.current(ctx, t.alert.Fingerprint)
		if err != nil {
			return empty, err
		}
		if !maps.Equal(a.Labels, t.alert.Labels) || !a.StartsAt.Equal(t.alert.StartsAt) || !d.now().Before(t.expires) {
			return empty, alertConflict
		}
		t.result.State = "uncertain"
		var reply struct {
			ID string `json:"silenceID"`
		}
		if d.call(ctx, "silences", t.body, &reply) == nil && historyUID.MatchString(reply.ID) {
			t.result.SilenceId = reply.ID
		}
	}
	if t.result.SilenceId == "" {
		t.result.SilenceId = d.receipt(ctx, t)
	}
	if t.result.SilenceId != "" {
		t.result.State = "accepted"
	}
	return t.result, nil
}

func (d *alertDelivery) rule(ctx context.Context, in client.AlertRuleRequest) (client.AlertRulePreview, error) {
	if !kube.Label(in.Namespace) || !slices.Contains([]int{1, 3, 5}, in.Threshold) || !slices.Contains([]int{1, 5, 15}, in.Minutes) {
		return client.AlertRulePreview{}, kube.E(400, "Choose a namespace, threshold and duration.")
	}
	series := fmt.Sprintf("kube_pod_container_status_restarts_total{namespace=%q,uid!=\"\",pod!=\"\"}", in.Namespace)
	state := d.prom.state
	if d.prom.api != nil {
		ctx, cancel := context.WithTimeout(ctx, historyProviderTimeout)
		defer cancel()
		value, warnings, _, err := d.prom.api.Query(ctx, "count("+series+")", d.now())
		state = "unavailable"
		if v, ok := value.(model.Vector); ok && err == nil && len(warnings) == 0 {
			state = "missing"
			if len(v) == 1 && v[0] != nil && v[0].Value > 0 {
				state = "available"
			}
		}
	}
	manifest := fmt.Sprintf(`apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: desk-pod-restarts
  namespace: %q
spec:
  groups:
    - name: desk-pods
      rules:
        - alert: DeskPodRestarts
          expr: max by (namespace, pod, uid) (increase(%s[10m])) >= %d
          for: %dm
          labels:
            severity: warning
`, in.Namespace, series, in.Threshold, in.Minutes)
	return client.AlertRulePreview{MetricState: state, Manifest: manifest}, nil
}

func (s *Server) registerAlertDelivery(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	d := newAlertDelivery(os.Getenv("CLUSTERDESK_ALERTMANAGER_URL"), os.Getenv("CLUSTERDESK_PROMETHEUS_URL"), os.Getenv("CLUSTERDESK_ALERT_SILENCES") == "true")
	route("GET "+alertBase+"/delivery", false, func(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
		w.Header().Set("Cache-Control", "no-store")
		out := client.AlertDelivery{State: "disabled", Items: []client.DeliveryAlert{}}
		if !s.sharedObservability(r) {
			out.State = "restricted"
		} else if d.origin != "" {
			var alerts []managerAlert
			out.State = "unavailable"
			if d.call(r.Context(), "alerts", nil, &alerts) == nil && alerts != nil {
				out.State = "available"
				out.CanSilence = d.enabled && s.writable(r)
				for _, a := range alerts {
					if item, ok := a.projection(); ok {
						if len(out.Items) >= 100 {
							out.Truncated = true
							break
						}
						item.CanSilence = item.CanSilence && out.CanSilence
						out.Items = append(out.Items, item)
					}
				}
			}
		}
		output(w, 200, out)
		return nil
	})
	route("POST "+alertBase+"/rules/preview", false, func(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
		if !s.sharedObservability(r) {
			return kube.E(403, "Shared monitoring is restricted.")
		}
		var in client.AlertRuleRequest
		if err := decodeLimit(w, r, &in, 4096); err != nil {
			return err
		}
		out, err := d.rule(r.Context(), in)
		if err != nil {
			return err
		}
		output(w, 200, out)
		return nil
	})
	for _, step := range []string{"review", "apply", "receipt"} {
		pattern := "POST " + alertBase + "/silences/" + step
		route(pattern, true, func(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
			w.Header().Set("Cache-Control", "no-store")
			if !d.enabled || !s.permitWrite(r, pattern) {
				return kube.E(403, "Alert silencing is restricted.")
			}
			actor := s.principal(r).actor
			var out client.SilenceResult
			var err error
			if step == "review" {
				var in client.SilenceRequest
				if err = decodeLimit(w, r, &in, 4096); err != nil {
					return err
				}
				out, err = d.review(r.Context(), actor, in)
			} else {
				var in client.SilenceApply
				if err = decodeLimit(w, r, &in, 4096); err != nil {
					return err
				}
				out, err = d.resolveSilence(r.Context(), actor, in, step == "apply")
			}
			if err != nil {
				return err
			}
			if rec, ok := w.(*activityWriter); ok {
				rec.resource = out.Pod
				rec.scope = out.Namespace
				rec.action = out.State
				rec.operation = "alert-silence"
			}
			output(w, 200, out)
			return nil
		})
	}
}
