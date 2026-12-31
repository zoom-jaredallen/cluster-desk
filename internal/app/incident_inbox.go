package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Only opaque fingerprints and timestamps survive the request. Each response
// must establish object visibility again, including for resolved incidents.
type incidentHistory struct {
	updated time.Time
	seen    map[string]incidentTime
}
type incidentTime struct{ first, last, severity string }
type incidentInbox struct {
	now     func() time.Time
	mu      sync.Mutex
	history map[readScope]*incidentHistory
}

func newIncidentInbox(now func() time.Time) *incidentInbox {
	return &incidentInbox{now: now, history: make(map[readScope]*incidentHistory)}
}

func (s *Server) registerIncidentInbox(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	inbox := newIncidentInbox(time.Now)
	route("GET /api/v1/operations/incidents", false, func(w http.ResponseWriter, r *http.Request, h *http.Client) error { return inbox.read(s, w, r, h) })
}

type incidentReader struct {
	ctx     context.Context
	c       *kube.Clients
	access  diagnosticAccess
	cluster string
	now     time.Time
}
type incidentCheck struct {
	source string
	run    func() diagnosticList[client.Incident]
}

func (in *incidentInbox) read(s *Server, w http.ResponseWriter, r *http.Request, h *http.Client) error {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["namespace"]) > 1 || len(query["limit"]) > 1 || len(query["continue"]) > 1 {
		return kube.E(400, "Invalid incident query.")
	}
	ns := query.Get("namespace")
	access, err := s.operationsAccess(r, ns)
	if err != nil {
		return err
	}
	limit := 50
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			return kube.E(400, "Choose an incident page size from 1 to 100.")
		}
	}
	token := query.Get("continue")
	if token != "" && len(token) != 64 {
		return kube.E(400, "Invalid incident continuation.")
	}
	scope := s.readKey(r, s.Sessions.Token(r), strings.Join(access.scopes, ","))
	if cookie, e := r.Cookie(sessionCookie); e == nil {
		scope.credential = sha256.Sum256(append(scope.credential[:], cookie.Value...))
	}
	cluster := deskDigest([]byte(s.ClusterName + "\x00" + s.Cluster.Base))[:24]
	now := in.now().UTC()
	q := incidentReader{r.Context(), kube.NewClients(s.Cluster.Base, h), access, cluster, now}
	checks := q.checks(s, w, r, h)
	// A slow optional API must not hold up stock checks indefinitely. The four
	// workers share the caller's cancellation and one bounded result per source.
	results := make([]diagnosticList[client.Incident], len(checks))
	var group sync.WaitGroup
	queue := make(chan int, len(checks))
	for i := range checks {
		queue <- i
	}
	close(queue)
	for range 4 {
		group.Go(func() {
			for i := range queue {
				if r.Context().Err() != nil {
					return
				}
				results[i] = checks[i].run()
			}
		})
	}
	group.Wait()
	if err := r.Context().Err(); err != nil {
		return err
	}
	out := client.IncidentInboxResult{ObservedAt: now.Format(time.RFC3339Nano), ProviderCoverage: "snapshot", Items: []client.Incident{}, Sources: []client.IncidentSource{}}
	for i, result := range results {
		source := checks[i].source
		out.Sources = append(out.Sources, client.IncidentSource{Source: source, State: result.state, Namespace: ns})
		for _, row := range result.items {
			row.Source = source
			row.Affected.Cluster = cluster
			row.Fingerprint = deskDigest([]byte(strings.Join([]string{cluster, source, row.Affected.UID, row.Rule}, "\x00")))
			out.Items = append(out.Items, row)
		}
	}
	in.observe(scope, now, &out)
	// Re-read and reauthorize on every page. Seek only after a matching
	// fingerprint in exactly this caller, scope, page size and result set.
	sortIncidents(out.Items)
	binding := sha256.New()
	fmt.Fprintf(binding, "%q %q %x %q %q %d", scope.actor, scope.role, scope.credential, scope.namespace, scope.section, limit)
	for _, row := range out.Items {
		fmt.Fprint(binding, row.Fingerprint, row.State)
	}
	prefix := binding.Sum(nil)
	cursor := func(i int) string { return deskDigest(append(prefix, strconv.Itoa(i)...)) }
	if token != "" {
		start := 0
		for i := limit; i < len(out.Items); i += limit {
			if cursor(i) == token {
				start = i
				break
			}
		}
		if start == 0 {
			return kube.E(400, "The incident list changed. Refresh to start again.")
		}
		if len(out.Items) > start+limit {
			out.Continue = cursor(start + limit)
		}
		out.Items = out.Items[start:min(len(out.Items), start+limit)]
	} else if len(out.Items) > limit {
		out.Continue = cursor(limit)
		out.Items = out.Items[:limit]
	}
	return diagnosticOutput(r.Context(), w, out)
}

func sortIncidents(items []client.Incident) {
	order := map[string]int{"active": 0, "unknown": 1, "recommendation": 2, "resolved": 3, "critical": 0, "warning": 1, "info": 2}
	slices.SortFunc(items, func(a, b client.Incident) int {
		return cmp.Or(cmp.Compare(order[a.State], order[b.State]), cmp.Compare(order[a.Severity], order[b.Severity]), cmp.Compare(a.Fingerprint, b.Fingerprint))
	})
}

var recoveryReasons = map[string]string{
	"no-ready-endpoints": "Service has a ready endpoint.",
	"pending-pod":        "Pod is running or has completed successfully.",
	"failed-rollout":     "Deployment is ready or has scaled down.",
	"flux-failed":        "Flux reports the current generation is ready.",
	"guest-failed":       "Guest is running and ready.",
	"node-pressure":      "Node reports no memory, disk or PID pressure.",
	"certificate-expiry": "Certificate is ready with more than 30 days remaining.",
	"volume-replicas":    "Longhorn reports a healthy volume.",
	"local-backup":       "The local backup check reports a successful backup.",
	"remote-backup":      "The remote backup check reports a verified backup.",
	"sign-in-delay":      "No sign-in delay is currently active.",
}

func (in *incidentInbox) observe(scope readScope, now time.Time, out *client.IncidentInboxResult) {
	sortIncidents(out.Items)
	in.mu.Lock()
	defer in.mu.Unlock()
	var oldest readScope
	var earliest time.Time
	for key, h := range in.history {
		if now.Sub(h.updated) > 30*time.Minute {
			delete(in.history, key)
			continue
		}
		if earliest.IsZero() || h.updated.Before(earliest) {
			earliest, oldest = h.updated, key
		}
	}
	prev := in.history[scope]
	if prev == nil {
		if len(in.history) >= 16 {
			delete(in.history, oldest)
		}
		prev = &incidentHistory{}
	}
	seen := map[string]incidentTime{}
	rows := out.Items[:0]
	unique := map[string]bool{}
	for _, row := range out.Items {
		key := row.Fingerprint
		if unique[key] {
			continue
		}
		unique[key] = true
		last, known := prev.seen[key]
		// The failed Job is positive evidence even when its successor's receipt is unreadable.
		if !known && row.State == "unknown" && row.Rule == "backup-failed" {
			last = incidentTime{first: out.ObservedAt, last: out.ObservedAt, severity: row.Severity}
			known = true
		}
		switch row.State {
		case "resolved", "unknown":
			if !known {
				continue
			}
			row.FirstObservedAt, row.LastObservedAt, row.Severity = last.first, last.last, last.severity
			if row.State == "unknown" && row.Rule == "backup-failed" {
				row.Reason = "Application backup Job failed. A later recovery could not be verified."
			} else if row.State == "unknown" {
				row.Reason = "Current evidence is incomplete. Recovery is unconfirmed."
			} else if reason, ok := recoveryReasons[row.Rule]; ok {
				row.Reason = reason
			}
		default:
			if !known {
				last.first = out.ObservedAt
			}
			last.last, last.severity = out.ObservedAt, row.Severity
			row.FirstObservedAt, row.LastObservedAt = last.first, last.last
		}
		if len(seen) < 500 {
			seen[key] = last
		}
		rows = append(rows, row)
	}
	// Keep timestamps through outages but never return an unobserved identity.
	for key, value := range prev.seen {
		if len(seen) >= 500 {
			break
		}
		if !unique[key] {
			seen[key] = value
		}
	}
	if !now.Before(prev.updated) {
		in.history[scope] = &incidentHistory{updated: now, seen: seen}
	}
	out.Items = rows
}

func incidentRef(o *u.Unstructured) client.IncidentRef {
	gv := o.GroupVersionKind()
	return client.IncidentRef{Group: gv.Group, Version: gv.Version, Kind: gv.Kind, Namespace: o.GetNamespace(), Name: o.GetName(), UID: string(o.GetUID()), ResourceVersion: o.GetResourceVersion()}
}

func incidentLink(page string, ref client.IncidentRef, keys ...string) string {
	q := url.Values{"uid": {ref.UID}}
	if ref.Namespace != "" {
		q.Set("namespace", ref.Namespace)
	}
	for i := 0; i < len(keys); i += 2 {
		q.Set(keys[i], keys[i+1])
	}
	return "#/" + page + "?" + q.Encode()
}

// Project and discard each page before reading the next. Never retain raw
// workloads, credentials, provider messages or controller annotations.
func (q incidentReader) scan(gvr schema.GroupVersionResource, kind, selector string, visit func(*u.Unstructured)) string {
	ctx, cancel := context.WithTimeout(q.ctx, 4*time.Second)
	defer cancel()
	read := diagnosticRead(ctx, q.access.scopes, meta.ListOptions{LabelSelector: selector}, func(ns string, opts meta.ListOptions) ([]struct{}, string, error) {
		items, next, err := q.c.ObjectPage(ctx, gvr, kind, ns, kube.PageQuery{Limit: opts.Limit, Continue: opts.Continue, LabelSelector: opts.LabelSelector})
		if err != nil {
			return nil, "", err
		}
		for i := range items {
			o := &items[i]
			scoped := kind != "Node"
			if scoped && (!kube.Label(o.GetNamespace()) || ns != "" && ns != o.GetNamespace()) || !scoped && o.GetNamespace() != "" ||
				!storageValidName(o.GetName()) || !deliveryIdentityToken(string(o.GetUID())) || !deliveryIdentityToken(o.GetResourceVersion()) {
				return nil, "", kube.E(502, "Unexpected incident resource identity.")
			}
		}
		for i := range items {
			visit(&items[i])
		}
		return make([]struct{}, len(items)), next, nil
	})
	return read.state
}

func (q incidentReader) check(source string, gv schema.GroupVersion, resource, kind string, project func(*u.Unstructured) client.Incident) incidentCheck {
	return incidentCheck{source, func() diagnosticList[client.Incident] {
		var result diagnosticList[client.Incident]
		result.state = q.scan(gv.WithResource(resource), kind, "", func(o *u.Unstructured) {
			if row := project(o); row.Rule != "" {
				result.items = append(result.items, row)
			}
		})
		return result
	}}
}

func incidentCondition(o *u.Unstructured, key string) string {
	for _, v := range deliverySlice(o.Object, "status", "conditions") {
		c, _ := v.(map[string]any)
		if deliveryString(c, "type") == key {
			return deliveryString(c, "status")
		}
	}
	return ""
}

func incidentState(failed, healthy bool) string {
	if failed {
		return "active"
	}
	if healthy {
		return "resolved"
	}
	return "unknown"
}
