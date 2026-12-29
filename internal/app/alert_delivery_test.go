package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
)

func TestIncidentInboxSilenceLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	var saved []alertSilence
	var notifications []string
	// Local receiver and evaluator simulate the rule interval without sending messages.
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		notifications = append(notifications, r.URL.Path)
	}))
	defer sink.Close()
	alert := managerAlert{Fingerprint: "cafe1234", Labels: map[string]string{"alertname": "DeskPodRestarts", "namespace": "lab", "pod": "web", "uid": "pod-1", "severity": "warning"}, StartsAt: now}
	var firing bool
	evaluate := func(aboveSince time.Time) {
		active := !aboveSince.IsZero() && now.Sub(aboveSince) >= time.Minute
		send := ""
		if active && (len(saved) == 0 || !saved[0].EndsAt.After(now)) {
			send = "firing"
		}
		if !active && firing {
			send = "resolved"
		}
		firing = active
		if send != "" {
			res, err := http.Get(sink.URL + "/" + send)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
		}
	}
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("caller credential forwarded")
		}
		switch r.URL.Path {
		case "/api/v2/alerts":
			json.NewEncoder(w).Encode([]managerAlert{alert})
		case "/api/v2/silences":
			if r.Method == "POST" {
				var in alertSilence
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					t.Error(err)
				}
				in.ID = "saved"
				saved = append(saved, in)
				w.WriteHeader(502) // accepted, reply lost
			} else {
				json.NewEncoder(w).Encode(saved)
			}
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer manager.Close()
	d := newAlertDelivery(manager.URL, "", true)
	d.now = clock
	start := now
	evaluate(start)
	if len(notifications) != 0 {
		t.Fatal("fired before duration")
	}
	now = now.Add(time.Minute)
	evaluate(start)
	in := client.SilenceRequest{Fingerprint: alert.Fingerprint, Minutes: 5, Reason: "maintenance"}
	review, err := d.review(context.Background(), "admin", in)
	if err != nil {
		t.Fatal(err)
	}
	apply := client.SilenceApply{ReviewId: review.ReviewId, Confirm: "DeskPodRestarts"}
	if _, err = d.apply(context.Background(), "someone-else", apply); err == nil {
		t.Fatal("different actor")
	}
	if _, err = d.apply(context.Background(), "admin", client.SilenceApply{ReviewId: review.ReviewId, Confirm: "wrong"}); err == nil {
		t.Fatal("wrong name")
	}
	for range 2 {
		out, err := d.apply(context.Background(), "admin", apply)
		if err != nil || out.State != "accepted" || out.SilenceId != "saved" {
			t.Fatalf("receipt %#v %v", out, err)
		}
	}
	if len(saved) != 1 || len(saved[0].Matchers) != len(alert.Labels) || saved[0].EndsAt.Sub(now) != 5*time.Minute {
		t.Fatalf("wrong request %#v", saved)
	}
	for _, m := range saved[0].Matchers {
		if m.IsRegex || !m.IsEqual || alert.Labels[m.Name] != m.Value {
			t.Fatal("broad matcher")
		}
	}
	evaluate(start)
	now = now.Add(5 * time.Minute)
	evaluate(start)
	evaluate(time.Time{})
	if strings.Join(notifications, ",") != "/firing,/firing,/resolved" {
		t.Fatal(notifications)
	}
}

func TestIncidentInboxDeliveryRestricted(t *testing.T) {
	t.Setenv("CLUSTERDESK_ALERTMANAGER_URL", "http://example.invalid")
	t.Setenv("CLUSTERDESK_ALERT_SILENCES", "true")
	s := &Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	mux := http.NewServeMux()
	s.registerAlertDelivery(func(pattern string, write bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, nil); err != nil {
				fail(w, err)
			}
		})
	})
	for _, role := range []string{"viewer", "operator", "administrator"} {
		get := httptest.NewRequest("GET", alertBase+"/delivery", nil)
		get = get.WithContext(context.WithValue(get.Context(), principalKey{}, principal{actor: "user", role: role}))
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, get)
		if response.Code != 200 || !strings.Contains(response.Body.String(), `"state":"restricted"`) {
			t.Errorf("%s has provider access: %s", role, response.Body.String())
		}
		for _, path := range []string{"/silences/review", "/silences/apply", "/silences/receipt", "/rules/preview"} {
			r := httptest.NewRequest("POST", alertBase+path, strings.NewReader("{}"))
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "user", role: role}))
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Errorf("%s %s %d", role, path, w.Code)
			}
		}
	}
}

func TestIncidentInboxSilenceActivity(t *testing.T) {
	s := &Server{Mode: "local", Activity: &Activity{}}
	for _, state := range []string{"accepted", "uncertain"} {
		route := "POST " + alertBase + "/silences/apply"
		s.audit(&activityWriter{ResponseWriter: httptest.NewRecorder(), scope: "lab", resource: "api", action: state}, httptest.NewRequest("POST", "/", nil), route)
		if e := s.Activity.list("", true)[0]; e.Namespace != "lab" || e.Resource != "api" || e.Action != route+"/"+state {
			t.Fatal(e)
		}
	}
}

func TestIncidentInboxRuleSource(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" || !strings.Contains(r.FormValue("query"), `namespace="lab",uid!="",pod!=""`) {
			t.Error("unexpected metric selector")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	defer provider.Close()
	d := newAlertDelivery("", provider.URL, false)
	in := client.AlertRuleRequest{Namespace: "lab", Threshold: 3, Minutes: 1}
	out, err := d.rule(t.Context(), in)
	if err != nil || out.MetricState != "missing" || !strings.Contains(out.Manifest, "for: 1m") || !strings.Contains(out.Manifest, `namespace="lab"`) {
		t.Fatalf("%+v %v", out, err)
	}
	for _, bad := range []client.AlertRuleRequest{{Namespace: "lab\nother", Threshold: 1, Minutes: 1}, {Namespace: "lab", Threshold: 1, Minutes: 2}, {Namespace: "lab", Threshold: 0, Minutes: 5}} {
		if _, err := d.rule(t.Context(), bad); err == nil {
			t.Fatal("unsafe rule draft")
		}
	}
}

func TestIncidentInboxSilenceRechecksIdentityAndExpiry(t *testing.T) {
	now := time.Now()
	alert := managerAlert{Fingerprint: "abcd", StartsAt: now, Labels: map[string]string{"alertname": "Restarts", "namespace": "lab", "pod": "worker", "uid": "original"}}
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		json.NewEncoder(w).Encode([]managerAlert{alert})
	}))
	defer manager.Close()
	d := newAlertDelivery(manager.URL, "", true)
	d.now = func() time.Time { return now }
	ticket, err := d.review(t.Context(), "admin", client.SilenceRequest{Fingerprint: "abcd", Minutes: 5, Reason: "maintenance"})
	if err != nil {
		t.Fatal(err)
	}
	in := client.SilenceApply{ReviewId: ticket.ReviewId, Confirm: "Restarts"}
	alert.Labels["uid"] = "replacement"
	if _, err := d.apply(t.Context(), "admin", in); err == nil {
		t.Fatal("accepted replacement")
	}
	alert.Labels["uid"] = "original"
	now = now.Add(2 * time.Minute)
	if _, err := d.apply(t.Context(), "admin", in); err == nil {
		t.Fatal("accepted expired ticket")
	}
}

func TestIncidentInboxDeliveryIsolation(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("provider redirect followed")
	}))
	defer target.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/alerts":
			http.Redirect(w, r, target.URL, 307)
		case "/api/v2/silences":
			w.Write([]byte("[" + strings.Repeat(" ", 512<<10) + "]"))
		default:
			t.Error("unexpected provider URL")
		}
	}))
	defer provider.Close()
	for _, origin := range []string{"", provider.URL + "/other", provider.URL + "?token=fixture", strings.Replace(provider.URL, "://", "://fixture@", 1)} {
		if d := newAlertDelivery(origin, "", true); d.enabled || d.origin != "" {
			t.Error("accepted invalid provider origin")
		}
	}
	d := newAlertDelivery(provider.URL, "", false)
	if _, err := d.review(t.Context(), "admin", client.SilenceRequest{Fingerprint: "abcd", Reason: "maintenance", Minutes: 5}); err == nil {
		t.Error("silence review enabled by default")
	}
	var rows []managerAlert
	for _, path := range []string{"alerts", "silences"} {
		if err := d.call(t.Context(), path, nil, &rows); err != alertUnavailable {
			t.Errorf("%s response not rejected", path)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.call(ctx, "alerts", nil, &rows); err != alertUnavailable {
		t.Error("cancelled read accepted")
	}
}

func TestIncidentInboxSilenceUncertainDoesNotReplay(t *testing.T) {
	now := time.Now().UTC()
	alert := managerAlert{Fingerprint: "abcd", StartsAt: now, Labels: map[string]string{"alertname": "Restarts", "namespace": "lab", "pod": "worker", "uid": "one"}}
	var writes atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/alerts" {
			json.NewEncoder(w).Encode([]managerAlert{alert})
			return
		}
		if r.Method == "POST" {
			writes.Add(1)
		}
		w.WriteHeader(http.StatusGatewayTimeout)
	}))
	defer provider.Close()
	d := newAlertDelivery(provider.URL, "", true)
	ticket, err := d.review(t.Context(), "admin", client.SilenceRequest{Fingerprint: "abcd", Minutes: 5, Reason: "maintenance"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		res, err := d.apply(t.Context(), "admin", client.SilenceApply{ReviewId: ticket.ReviewId, Confirm: ticket.Rule})
		if err != nil || res.State != "uncertain" || res.SilenceId != "" {
			t.Fatal(res, err)
		}
	}
	if writes.Load() != 1 {
		t.Fatalf("silence repeated %d times", writes.Load())
	}
}

// CD-BUG-0092. Simulate losing the initial request before it reaches Desk.
// A receipt check must not create a silence or let a late apply race the result.
func TestIncidentInboxReceiptBeforeApply(t *testing.T) {
	var writes atomic.Int32
	alert := managerAlert{Fingerprint: "f123", StartsAt: time.Now(), Labels: map[string]string{"alertname": "Restarts", "namespace": "lab", "pod": "worker", "uid": "one"}}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			writes.Add(1)
		}
		json.NewEncoder(w).Encode([]managerAlert{alert})
	}))
	defer provider.Close()
	t.Setenv("CLUSTERDESK_ALERTMANAGER_URL", provider.URL)
	t.Setenv("CLUSTERDESK_PROMETHEUS_URL", "")
	t.Setenv("CLUSTERDESK_ALERT_SILENCES", "true")
	s := &Server{Mode: "local", Writes: true}
	mux := http.NewServeMux()
	s.registerAlertDelivery(func(pattern string, write bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, nil); err != nil {
				fail(w, err)
			}
		})
	})
	call := func(step, actor string, in any, want int) client.SilenceResult {
		t.Helper()
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", alertBase+"/silences/"+step, strings.NewReader(string(raw)))
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: actor}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", step, w.Code, want)
		}
		var out client.SilenceResult
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	review := call("review", "admin", client.SilenceRequest{Fingerprint: "f123", Minutes: 5, Reason: "maintenance"}, 200)
	in := client.SilenceApply{ReviewId: review.ReviewId, Confirm: review.Rule}
	call("receipt", "other", in, 409)
	out := call("receipt", "admin", in, 200)
	if out.State != "not-submitted" || out.SilenceId != "" {
		t.Fatal(out.State)
	}
	call("apply", "admin", in, 409)
	if writes.Load() != 0 {
		t.Fatalf("unexpected provider writes: %d", writes.Load())
	}
}
