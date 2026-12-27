package app

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type timelineHistory func(*http.Request, *kube.Clients, client.WorkloadTimeline, time.Time) ([]client.TimelineObservation, client.TimelineCoverage)

func (s *Server) registerWorkloadTimeline(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error), history ...timelineHistory) {
	route("GET /api/v1/namespaces/{ns}/operations/timeline", false, func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
		return s.workloadTimeline(w, r, h, time.Now().UTC(), history...)
	})
}

type timelineQuery struct {
	name, uid, ns, window, cursor string
	limit, start                  int
	anchor                        time.Time
	since                         time.Time
}

func parseTimeline(r *http.Request, now time.Time) (timelineQuery, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	bad := kube.E(400, "Choose a Deployment name, live UID, supported time window and page size.")
	if err != nil {
		return timelineQuery{}, bad
	}
	for key, values := range q {
		if len(values) != 1 || !slices.Contains([]string{"kind", "name", "uid", "window", "limit", "continue"}, key) {
			return timelineQuery{}, bad
		}
	}
	v := timelineQuery{
		ns: r.PathValue("ns"), name: q.Get("name"), uid: q.Get("uid"),
		window: q.Get("window"), limit: 50, cursor: q.Get("continue"), anchor: now,
	}
	if q.Has("limit") {
		v.limit, err = strconv.Atoi(q.Get("limit"))
	}
	if !kube.Label(v.ns) || !storageValidName(v.name) || !deliveryIdentityToken(v.uid) ||
		q.Get("kind") != "Deployment" || err != nil || v.limit < 1 || v.limit > 100 || len(v.cursor) > 100 {
		return timelineQuery{}, bad
	}
	var duration time.Duration
	switch v.window {
	case "", "1h":
		v.window, duration = "1h", time.Hour
	case "15m":
		duration = 15 * time.Minute
	case "24h":
		duration = 24 * time.Hour
	default:
		return timelineQuery{}, bad
	}
	if v.cursor != "" {
		fields := strings.Split(v.cursor, ".")
		if len(fields) != 3 {
			return timelineQuery{}, timelineChanged
		}
		index, indexErr := strconv.Atoi(fields[0])
		stamp, clockErr := strconv.ParseInt(fields[1], 10, 64)
		anchor := time.Unix(0, stamp).UTC()
		if indexErr != nil || index <= 0 || clockErr != nil || anchor.After(now) || now.Sub(anchor) > 5*time.Minute {
			return timelineQuery{}, timelineChanged
		}
		v.start, v.anchor = index, anchor
	}
	v.since = v.anchor.Add(-duration)
	return v, nil
}

var timelineChanged = kube.E(409, "The timeline changed or the page expired. Refresh the timeline.")

type timelineObservation = client.TimelineObservation

// A missing occurrence time cannot place an event ahead of a known change.
// IDs preserve source identity when Kubernetes compresses repeated events.
func mergeTimeline(rows []timelineObservation) []timelineObservation {
	seen := make(map[string]timelineObservation, len(rows))
	for _, row := range rows {
		key := row.Source + "\x00" + row.Id
		if old, exists := seen[key]; !exists || timelineCompare(row, old) < 0 {
			seen[key] = row
		}
	}
	out := make([]timelineObservation, 0, len(seen))
	for _, row := range seen {
		out = append(out, row)
	}
	slices.SortFunc(out, timelineCompare)
	return out
}

func timelineCompare(a, b timelineObservation) int {
	at, _ := time.Parse(time.RFC3339Nano, a.OccurredAt)
	bt, _ := time.Parse(time.RFC3339Nano, b.OccurredAt)
	if order := bt.Compare(at); order != 0 {
		return order
	}
	if order := strings.Compare(a.Source, b.Source); order != 0 {
		return order
	}
	return strings.Compare(a.Id, b.Id)
}

type timelineRead struct {
	ctx     context.Context
	query   timelineQuery
	now     time.Time
	clients *kube.Clients
	result  client.WorkloadTimeline
	refs    map[types.UID]client.TimelineReference
	logs    bool
}

func timelineRef(o meta.Object, apiVersion, kind string) client.TimelineReference {
	return client.TimelineReference{ApiVersion: apiVersion, Kind: kind, Name: o.GetName(), Namespace: o.GetNamespace(),
		UID: string(o.GetUID()), ResourceVersion: o.GetResourceVersion()}
}

func timelineValid(o meta.Object, ns, name string) bool {
	return diagnosticIdentity(o, ns, name) && deliveryIdentityToken(string(o.GetUID())) && deliveryIdentityToken(o.GetResourceVersion())
}

func timelineLink(view string, ref client.TimelineReference) client.TimelineLink {
	return client.TimelineLink{View: view, Target: ref}
}

func (t *timelineRead) coverage(source, state, reason string) {
	t.result.Sources = append(t.result.Sources, client.TimelineCoverage{Source: source, State: state, Reason: reason})
}

func (t *timelineRead) observed(source, id, state, summary string, target client.TimelineReference, at time.Time, changes []client.TimelineChange, links ...client.TimelineLink) {
	if !at.IsZero() && at.Before(t.query.since) {
		return
	}
	if at.After(t.now) {
		at = time.Time{}
	}
	if links == nil {
		links = []client.TimelineLink{}
	}
	t.result.Observations = append(t.result.Observations, client.TimelineObservation{Id: id, Source: source, Target: target,
		State: state, Summary: summary, OccurredAt: diagnosticStamp(at), Changes: changes, Links: links})
}

func (s *Server) workloadTimeline(w http.ResponseWriter, r *http.Request, h *http.Client, now time.Time, history ...timelineHistory) error {
	query, err := parseTimeline(r, now)
	if err != nil {
		return err
	}
	if _, err := s.operationsAccess(r, query.ns); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	clients := kube.NewClients(s.Cluster.Base, h)
	apps, err := clients.AppsV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the workload timeline.")
	}
	rollout := rolloutRequest{kind: rolloutKinds[0], ns: query.ns, name: query.name, apps: apps, clients: clients}
	object, err := rollout.fetch(ctx, rollout.kind, query.name)
	if err != nil {
		return err
	}
	if string(object.GetUID()) != query.uid {
		return kube.E(409, "The Deployment was replaced. Open the current object to start a new timeline.")
	}
	if !timelineValid(object, query.ns, query.name) {
		return kube.E(502, "The Deployment has an incomplete identity.")
	}
	view, err := rolloutObserve(object)
	if err != nil {
		return err
	}
	data, err := object.MarshalJSON()
	if err != nil {
		return kube.E(502, "The Deployment observation is unavailable.")
	}
	root, err := decodeTraceObject(data, "Deployment", query.ns, query.name)
	if err != nil {
		return kube.E(502, "The Deployment observation is incomplete.")
	}
	target := timelineRef(object, object.GetAPIVersion(), object.GetKind())
	read := timelineRead{ctx: ctx, query: query, now: now, clients: clients,
		result: client.WorkloadTimeline{Target: target, Window: query.window, Health: "unknown", Reason: "Deployment health is unconfirmed.",
			Sources: []client.TimelineCoverage{}, Observations: []timelineObservation{}, Links: []client.TimelineLink{
				timelineLink("rollout", target), timelineLink("incidents", target),
			}},
		refs: map[types.UID]client.TimelineReference{object.GetUID(): target}}

	if _, err := s.logbookPodAccess(r, query.ns); err == nil {
		read.logs, _ = clients.Review(ctx, auth.ResourceAttributes{
			Verb: "get", Group: "", Version: "v1", Resource: "pods", Subresource: "log", Namespace: query.ns,
		})
	}
	rs := rollout.revisions(ctx, view)
	read.revisions(rs)
	graph := read.graph(root, rs)
	read.pods(graph, rs)
	read.network(graph, root, view, s.Modules.Enabled("certificates"))
	read.events()
	read.configuration(view.deployment, s)
	if len(history) == 0 {
		read.coverage("Activity", "partial", "Legacy Activity entries are not bound to a workload UID.")
	}
	for _, load := range history {
		rows, coverage := load(r.WithContext(ctx), clients, read.result, query.since)
		read.result.Sources = append(read.result.Sources, coverage)
		for _, row := range rows {
			at, _ := time.Parse(time.RFC3339Nano, row.OccurredAt)
			read.observed(row.Source, row.Id, row.State, row.Summary, row.Target, at, row.Changes, row.Links...)
		}
	}
	read.delivery(root, s.Modules.Enabled("gitops"))
	if err := r.Context().Err(); err != nil {
		return err
	}
	latest, err := rollout.fetch(ctx, rollout.kind, query.name)
	if err != nil {
		return err
	}
	if latest.GetUID() != object.GetUID() || latest.GetResourceVersion() != object.GetResourceVersion() {
		return timelineChanged
	}
	p := s.principal(r)
	cookie, _ := r.Cookie(sessionCookie)
	session := ""
	if cookie != nil {
		session = cookie.Value
	}
	return read.page(r.Context(), w, []any{"workload-timeline:v1", s.Cluster.Base, s.Mode, p.actor, p.role, s.Sessions.Token(r), session})
}

func (t *timelineRead) page(ctx context.Context, w http.ResponseWriter, identity []any) error {
	out := t.result
	out.Observations = mergeTimeline(out.Observations)
	slices.SortFunc(out.Links, func(a, b client.TimelineLink) int {
		return strings.Compare(a.View+a.Target.Kind+a.Target.Name, b.View+b.Target.Kind+b.Target.Name)
	})
	binding := lbToken([]any{identity, t.query.limit, t.query.anchor.UnixNano(), out})
	cursor := func(i int) string {
		return fmt.Sprintf("%d.%d.%s", i, t.query.anchor.UnixNano(), lbToken([]any{binding, i}))
	}
	start := t.query.start
	if t.query.cursor != "" && (start >= len(out.Observations) || !hmac.Equal([]byte(cursor(start)), []byte(t.query.cursor))) {
		return timelineChanged
	}
	total := len(out.Observations)
	end := min(start+t.query.limit, total)
	out.Observations = out.Observations[start:end]
	out.ObservedAt = diagnosticStamp(t.now)
	for i := range out.Observations {
		out.Observations[i].ObservedAt = out.ObservedAt
	}
	if end < total {
		out.Continue = cursor(end)
	}
	if data, _ := json.Marshal(out); len(data) > 512<<10 {
		return kube.E(413, "Timeline page too large. Choose a smaller page size.")
	}
	return diagnosticOutput(ctx, w, out)
}
