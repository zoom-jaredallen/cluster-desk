package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const timelineFixturePath = "/api/v1/namespaces/lab/operations/timeline?kind=Deployment&name=fieldnotes-api&uid=d-live"

var timelineFixtureTime = time.Date(2026, 12, 28, 14, 43, 0, 0, time.UTC)

type timelineFixture struct {
	replace, denyEvents, future, healthy bool
	eventCount                           int
}

func (f *timelineFixture) upstream(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	send := func(v any) {
		t.Helper()
		if err := json.NewEncoder(w).Encode(v); err != nil {
			t.Error(err)
		}
	}
	list := func(kind, ver string, meta map[string]any, rows ...any) {
		t.Helper()
		if rows == nil {
			rows = []any{}
		}
		send(map[string]any{"apiVersion": ver, "kind": kind + "List", "metadata": meta, "items": rows})
	}
	if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews") {
		fmt.Fprint(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":true}}`)
		return
	}
	if r.Method != http.MethodGet || !strings.Contains(r.URL.Path, "/namespaces/lab/") {
		t.Errorf("Unexpected request %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
		return
	}
	if strings.Contains(r.URL.Path, "/secrets/") || strings.Contains(r.URL.Path, "/configmaps/") {
		if !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadata") {
			t.Error("Configuration reads must request metadata")
		}
		fmt.Fprint(w, `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"name":"db-access","namespace":"lab","uid":"db-uid","resourceVersion":"18","creationTimestamp":"2026-12-26T12:00:00Z"}}`)
		return
	}
	resource := strings.Split(r.URL.Path, "/namespaces/lab/")[1]
	rootUID := "d-live"
	if f.replace {
		rootUID = "d-new"
	}
	ready, podReady := 0, "False"
	if f.healthy {
		ready, podReady = 1, "True"
	}
	template := func(image string) string {
		return fmt.Sprintf(`{"metadata":{"labels":{"app":"fieldnotes-api"}},"spec":{"containers":[{"name":"api","image":%q,"env":[{"name":"LOCAL","value":"private-environment-value"},{"name":"DB","valueFrom":{"secretKeyRef":{"name":"db-access","key":"private-key-name"}}}],"ports":[{"name":"http","containerPort":8080}]}]}}`, image)
	}
	switch resource {
	case "deployments/fieldnotes-api":
		fmt.Fprintf(w, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"fieldnotes-api","namespace":"lab","uid":%q,"resourceVersion":"3","generation":2,"creationTimestamp":"2026-12-28T14:05:00Z","annotations":{"deployment.kubernetes.io/revision":"2"}},"spec":{"selector":{"matchLabels":{"app":"fieldnotes-api"}},"replicas":1,"template":%s},"status":{"observedGeneration":2,"replicas":1,"updatedReplicas":1,"readyReplicas":%d,"availableReplicas":%d}}`, rootUID, template("example.test/api:2"), ready, ready)
	case "replicasets":
		row := func(name, revision, image, created, owner string) json.RawMessage {
			return json.RawMessage(fmt.Sprintf(`{"apiVersion":"apps/v1","kind":"ReplicaSet","metadata":{"name":%[1]q,"namespace":"lab","uid":%[1]q,"resourceVersion":%[2]q,"creationTimestamp":%[4]q,"labels":{"app":"fieldnotes-api"},"annotations":{"deployment.kubernetes.io/revision":%[2]q},"ownerReferences":[{"apiVersion":"apps/v1","kind":"Deployment","name":"fieldnotes-api","uid":%[5]q,"controller":true}]},"spec":{"template":%[3]s}}`, name, revision, template(image), created, owner))
		}
		list("ReplicaSet", "apps/v1", nil, row("api-old", "1", "example.test/api:1", "2026-12-28T14:09:00Z", rootUID), row("api-new", "2", "example.test/api:2", "2026-12-28T14:32:00Z", rootUID), row("prior-owner", "1", "private-predecessor-image", "2026-12-28T14:08:00Z", "d-stale"))
	case "pods":
		api := json.RawMessage(fmt.Sprintf(`{"apiVersion":"v1","kind":"Pod","metadata":{"name":"api-pod","namespace":"lab","uid":"api-live","resourceVersion":"2","labels":{"app":"fieldnotes-api"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"api-new","uid":"api-new","controller":true}]},"spec":{"containers":[{"name":"api","ports":[{"name":"http","containerPort":8080}]}]},"status":{"podIP":"10.1.0.1","conditions":[{"type":"Ready","status":%s}]}}`, strconv.Quote(podReady)))
		list("Pod", "v1", nil, api, json.RawMessage(tracePod("sibling", "True")))
	case "services":
		list("Service", "v1", nil, json.RawMessage(traceService("fieldnotes-api")), json.RawMessage(traceService("sibling")))
	case "endpointslices":
		api := strings.ReplaceAll(traceSlice("fieldnotes-api", f.healthy), `"name":"fieldnotes-api","uid":"p-fieldnotes-api"`, `"name":"api-pod","uid":"api-live"`)
		list("EndpointSlice", "discovery.k8s.io/v1", nil, json.RawMessage(api), json.RawMessage(traceSlice("sibling", true)))
	case "events":
		if f.denyEvents {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "private-event-error")
			return
		}
		n := max(f.eventCount, 1)
		at := "2026-12-28T14:34:00Z"
		if f.future {
			at = "2026-12-28T15:34:00Z"
		}
		start, _ := strconv.Atoi(r.URL.Query().Get("continue"))
		var rows []any
		var next string
		for i := start; i < min(start+100, n); i++ {
			rows = append(rows, json.RawMessage(fmt.Sprintf(`{"metadata":{"name":"event-%[1]d","namespace":"lab","uid":"event-%[1]d","resourceVersion":"2"},"involvedObject":{"apiVersion":"v1","kind":"Pod","namespace":"lab","uid":"api-live","name":"api-pod"},"lastTimestamp":%[2]q,"type":"Warning","reason":"Unhealthy","message":"private-event-message"}`, i, at)))
		}
		if n == 1 {
			rows = append(rows, rows[0])
		}
		if n > start+100 {
			next = strconv.Itoa(start + 100)
		}
		list("Event", "v1", map[string]any{"continue": next}, rows...)
	case "deployments":
		list("Deployment", "apps/v1", nil)
	case "ingresses":
		list("Ingress", "networking.k8s.io/v1", nil)
	default:
		t.Errorf("Unexpected resource %s", resource)
		http.NotFound(w, r)
	}
}

func (f *timelineFixture) start(t *testing.T) (*Server, *http.Client) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.upstream(t, w, r) }))
	t.Cleanup(up.Close)
	return &Server{Mode: "local", Cluster: &kube.Connection{Base: up.URL}}, up.Client()
}

func timelineFixtureRead(s *Server, h *http.Client, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.SetPathValue("ns", "lab")
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "reader", role: "viewer"}))
	w := httptest.NewRecorder()
	if err := s.workloadTimeline(w, r, h, timelineFixtureTime); err != nil {
		fail(w, err)
	}
	return w
}

func TestTimelineOrder(t *testing.T) {
	f := &timelineFixture{}
	s, h := f.start(t)
	w := timelineFixtureRead(s, h, timelineFixturePath)
	var got client.WorkloadTimeline
	diagnosticDecode(t, w, &got)
	var imageAt, failureAt string
	failures := 0
	for _, event := range got.Observations {
		switch event.Source {
		case "Kubernetes events":
			failures++
			failureAt = event.OccurredAt
		case "ReplicaSets":
			for _, change := range event.Changes {
				if change.Before == "example.test/api:1" && change.After == "example.test/api:2" {
					imageAt = event.OccurredAt
				}
			}
		}
	}
	if imageAt == "" || failureAt <= imageAt || failures != 1 {
		t.Fatalf("Expected one failed event preceded by the image change: %#v", got.Observations)
	}
	if got.Health != "degraded" || got.FirstFailure == nil || got.FirstFailure.Target.Name != "fieldnotes-api" {
		t.Fatalf("Expected a failed Service for the selected workload: %#v", got)
	}
	for _, sentinel := range []string{"private-environment-value", "private-key-name", "private-event-message", "private-predecessor-image", "sibling"} {
		if strings.Contains(w.Body.String(), sentinel) {
			t.Fatalf("Unexpected projection %q", sentinel)
		}
	}
}

func TestTimelineReplacement(t *testing.T) {
	f := &timelineFixture{eventCount: 500}
	s, h := f.start(t)
	var got client.WorkloadTimeline
	diagnosticDecode(t, timelineFixtureRead(s, h, timelineFixturePath), &got)
	if got.Continue == "" || len(got.Observations) != 50 {
		t.Fatalf("Expected first bounded page, got %d rows", len(got.Observations))
	}
	cursor := got.Continue
	seen := make(map[string]bool)
	for _, event := range got.Observations {
		seen[event.Id] = true
	}
	total := len(seen)
	for got.Continue != "" {
		next := got.Continue
		got = client.WorkloadTimeline{}
		diagnosticDecode(t, timelineFixtureRead(s, h, timelineFixturePath+"&continue="+next), &got)
		for _, event := range got.Observations {
			if seen[event.Id] {
				t.Fatalf("Duplicate observation across tied pages: %s", event.Id)
			}
			seen[event.Id] = true
			total++
		}
		if total > 520 {
			t.Fatal("Unexpected number of observations")
		}
	}
	if total < f.eventCount {
		t.Fatalf("Omitted events: %d", total)
	}
	f.denyEvents = true
	if w := timelineFixtureRead(s, h, timelineFixturePath+"&continue="+cursor); w.Code != 409 {
		t.Fatalf("Permission changed mid-page: %d %s", w.Code, w.Body)
	}
	f.replace = true
	if w := timelineFixtureRead(s, h, timelineFixturePath); w.Code != 409 {
		t.Fatalf("Recreated target: %d %s", w.Code, w.Body)
	}
}

func TestTimelinePartial(t *testing.T) {
	f := &timelineFixture{future: true}
	s, h := f.start(t)
	var got client.WorkloadTimeline
	diagnosticDecode(t, timelineFixtureRead(s, h, timelineFixturePath), &got)
	found := false
	for _, event := range got.Observations {
		if event.Source == "Kubernetes events" {
			found = true
			if event.OccurredAt != "" {
				t.Fatal("Skewed time must not establish ordering")
			}
		}
	}
	if !found {
		t.Fatal("Missing event with uncertain occurrence time")
	}
	f.denyEvents = true
	f.healthy = true
	got = client.WorkloadTimeline{}
	w := timelineFixtureRead(s, h, timelineFixturePath)
	diagnosticDecode(t, w, &got)
	if got.Health != "healthy" || got.FirstFailure != nil || strings.Contains(w.Body.String(), "private-event-error") {
		t.Fatalf("Expected recovered health despite denied event history: %s", w.Body)
	}
	denied := false
	for _, source := range got.Sources {
		denied = denied || source.Source == "Kubernetes events" && source.State == "denied"
	}
	if !denied {
		t.Fatal("Denied history is unmarked")
	}
}

// Measure the first page, including the upstream API and conversion cost.
// Count each request, including permission checks and unavailable sources.
func TestTimelineReaderCost(t *testing.T) {
	if testing.Short() {
		t.Skip("concurrent projection exercise")
	}
	for _, readers := range []int{1, 5} {
		t.Run(strconv.Itoa(readers), func(t *testing.T) {
			f := &timelineFixture{eventCount: 500}
			var calls atomic.Int64
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				f.upstream(t, w, r)
			}))
			defer endpoint.Close()
			s := &Server{Mode: "local", Cluster: &kube.Connection{Base: endpoint.URL}}
			type sample struct {
				elapsed time.Duration
				size    int
				code    int
			}
			results := make(chan sample, readers)
			var timings []time.Duration
			bytes := 0
			for round := 0; round < 5; round++ {
				for n := 0; n < readers; n++ {
					go func() {
						start := time.Now()
						w := timelineFixtureRead(s, endpoint.Client(), timelineFixturePath)
						results <- sample{time.Since(start), w.Body.Len(), w.Code}
					}()
				}
				for i := 0; i < readers; i++ {
					result := <-results
					if result.code != 200 || result.size > 512<<10 {
						t.Errorf("unexpected page status %d or size %d", result.code, result.size)
					}
					timings = append(timings, result.elapsed)
					bytes += result.size
				}
			}
			slices.Sort(timings)
			t.Logf("500 events · %d readers · %d HTTP calls per page · %d bytes per page · median %v · p95 %v", readers, calls.Load()/int64(len(timings)), bytes/len(timings), timings[len(timings)/2], timings[(95*len(timings)-1)/100])
		})
	}
}
