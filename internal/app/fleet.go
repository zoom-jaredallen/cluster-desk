package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"clusterdesk.local/clusterdesk/internal/kube"
)

const (
	fleetSelectedPeerLimit = 10
	fleetAggregateAppLimit = 100
	fleetResponseMaxBytes  = 512 << 10
	fleetParallelPeers     = 3
	fleetSiteDeadline      = 3 * time.Second
	fleetPeerPath          = "/api/v1/federation/"
)

type fleetReport struct {
	LocalID string             `json:"localId"`
	Sites   []fleetObservation `json:"sites"`
	Partial bool               `json:"partial"`
}

type fleetObservation struct {
	ID            string             `json:"id"`
	Label         string             `json:"label"`
	Origin        string             `json:"origin"`
	State         string             `json:"state"`
	ObservedAt    string             `json:"observedAt,omitempty"`
	Version       string             `json:"version,omitempty"`
	Architectures []string           `json:"architectures,omitempty"`
	ReadyNodes    *int               `json:"readyNodes,omitempty"`
	Nodes         *int               `json:"nodes,omitempty"`
	CPUPercent    *float64           `json:"cpuPercent,omitempty"`
	FreeMilliCPU  *int64             `json:"freeMilliCPU,omitempty"`
	Partial       bool               `json:"partial,omitempty"`
	Applications  []fleetApplication `json:"applications,omitempty"`
	Cursor        string             `json:"cursor,omitempty"`
	Message       string             `json:"message,omitempty"`
}

type fleetApplication struct {
	Namespace       string `json:"namespace"`
	NamespaceUID    string `json:"namespaceUid"`
	Name            string `json:"name"`
	UID             string `json:"uid"`
	ResourceVersion string `json:"resourceVersion"`
	Image           string `json:"image"`
	Container       string `json:"container"`
	Ready           int32  `json:"ready"`
	Replicas        int32  `json:"replicas"`
	Healthy         bool   `json:"healthy"`
}

type fleetQuery struct {
	peers                []string
	namespace, q, cursor string
}

func parseFleetQuery(r *http.Request, kind string, delegated bool) (fleetQuery, error) {
	var out fleetQuery
	bad := kube.E(400, "Choose up to ten registered peers and valid fleet filters.")
	if len(r.URL.RawQuery) > 2*fleetCursorLimit+1024 {
		return out, bad
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return out, bad
	}
	for key, values := range query {
		if len(values) != 1 || kind == "peers" {
			return out, bad
		}
		v := values[0]
		switch key {
		case "peers":
			if delegated {
				return out, bad
			}
			out.peers = strings.Split(v, ",")
			if len(out.peers) > fleetSelectedPeerLimit+1 {
				return out, bad
			}
			seen := map[string]bool{}
			for _, id := range out.peers {
				if !kube.Label(id) || seen[id] {
					return out, bad
				}
				seen[id] = true
			}
		case "namespace":
			if v != "" && !kube.Label(v) {
				return out, bad
			}
			out.namespace = v
		case "q":
			if kind != "search" || len(v) > 256 || strings.ContainsFunc(v, unicode.IsControl) {
				return out, bad
			}
			out.q = strings.ToLower(strings.TrimSpace(v))
		case "cursor":
			if kind != "search" || len(v) > fleetCursorLimit {
				return out, bad
			}
			out.cursor = v
		default:
			return out, bad
		}
	}
	return out, nil
}

func (s *Server) registerFleet(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	read := &fleetReader{
		peerSlots:      make(chan struct{}, fleetParallelPeers),
		localSlots:     make(chan struct{}, 2),
		delegatedSlots: make(chan struct{}, 2),
	}
	for _, kind := range []string{"peers", "summary", "search"} {
		route("GET /api/v1/fleet/"+kind, false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
			return read.aggregate(s, w, r, c, kind)
		})
		if kind != "peers" {
			route("GET "+fleetPeerPath+kind, false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
				return read.delegate(s, w, r, c, kind)
			})
		}
	}
}

type fleetReader struct {
	codec                                 fleetCursorCodec
	peerSlots, localSlots, delegatedSlots chan struct{}
}

func (f *fleetReader) aggregate(s *Server, w http.ResponseWriter, r *http.Request, c *http.Client, kind string) error {
	query, err := parseFleetQuery(r, kind, false)
	if err != nil {
		return err
	}
	if _, err := s.operationsAccess(r, ""); err != nil {
		return err
	}
	local, err := s.fleetLocal()
	if err != nil {
		return err
	}
	peers, err := s.fleetSites(r)
	if err != nil {
		return err
	}
	sites, err := selectFleetSites(local, peers, query.peers, kind == "peers")
	if err != nil {
		return err
	}
	if kind == "peers" {
		report := fleetReport{LocalID: local.ID, Sites: make([]fleetObservation, 0, len(sites))}
		for _, site := range sites {
			state := "unknown"
			if site.State == "signin" {
				state = "signin"
			}
			report.Sites = append(report.Sites, withFleetSite(fleetObservation{State: state}, site))
		}
		return fleetOutput(r.Context(), w, report)
	}
	if query.cursor != "" {
		if len(sites) != 1 {
			return kube.E(400, "Choose one cluster to continue this search.")
		}
		binding := s.fleetCursorBinding(r, local, sites[0], query, "gateway")
		var cursor string
		if err := f.codec.open(query.cursor, binding, &cursor); err != nil {
			return err
		}
		query.cursor = cursor
	}
	readLocal := func(ctx context.Context) (fleetObservation, error) {
		return withFleetSlot(ctx, f.localSlots, func() (fleetObservation, error) {
			return f.observe(s, r.WithContext(ctx), c, local, kind, query)
		})
	}
	readPeer := func(ctx context.Context, site fleetSite) (fleetObservation, error) {
		if site.State == "signin" {
			return fleetObservation{}, kube.E(401, "Sign in on the peer.")
		}
		return readFleetPeer(s, r.WithContext(ctx), site, kind, query)
	}
	report, err := fleetFanout(r.Context(), sites, local.ID, f.peerSlots, readLocal, readPeer)
	if err != nil {
		return err
	}
	limitFleetReport(&report)
	for i, site := range sites {
		observation := &report.Sites[i]
		if observation.Cursor != "" {
			binding := s.fleetCursorBinding(r, local, site, query, "gateway")
			observation.Cursor, err = f.codec.seal(observation.Cursor, binding)
			if err != nil {
				return err
			}
		}
	}
	return fleetOutput(r.Context(), w, report)
}

func (f *fleetReader) delegate(s *Server, w http.ResponseWriter, r *http.Request, c *http.Client, kind string) error {
	if s.fleetAudience(r) == "" {
		return kube.E(401, "Verified peer access is required.")
	}
	query, err := parseFleetQuery(r, kind, true)
	if err != nil {
		return err
	}
	local, err := s.fleetLocal()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), fleetSiteDeadline)
	defer cancel()
	out, err := withFleetSlot(ctx, f.delegatedSlots, func() (fleetObservation, error) {
		return f.observe(s, r.WithContext(ctx), c, local, kind, query)
	})
	if err != nil {
		var denied *kube.Error
		if !errors.As(kube.SDKError(err), &denied) {
			return err
		}
		out = fleetFailure(err)
		if out.State != "unavailable" {
			return kube.E(denied.Code, out.Message)
		}
		// The federation contract is supported even when an upstream API
		// is missing. Report that evidence gap in the signed projection.
	}
	return fleetOutput(r.Context(), w, withFleetSite(out, local))
}

func fleetOutput(ctx context.Context, w http.ResponseWriter, value any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(body) > fleetResponseMaxBytes {
		return kube.E(422, "The fleet response exceeds the display limit. Select fewer clusters or narrow the namespace or search.")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	jsonFailures.writeBody(w, body)
	return nil
}

// Share a limited page across sites while preserving each site's order. A
// shortened page must not advertise the original continuation because it
// skips rows that were removed from the report.
func limitFleetReport(report *fleetReport) {
	limits := make([]int, len(report.Sites))
	remaining := fleetAggregateAppLimit
	for offset := 0; remaining > 0; offset++ {
		before := remaining
		for i := range report.Sites {
			if len(report.Sites[i].Applications) > offset {
				limits[i]++
				remaining--
				if remaining == 0 {
					break
				}
			}
		}
		if remaining == before {
			break
		}
	}
	for i := range report.Sites {
		site := &report.Sites[i]
		if len(site.Applications) > limits[i] {
			site.Applications = site.Applications[:limits[i]]
			site.Cursor = ""
			site.Message = "More matches are available. Select this cluster alone or use a narrower namespace or search."
			site.Partial, report.Partial = true, true
		}
	}
}

func selectFleetSites(local fleetSite, peers []fleetSite, selected []string, directory bool) ([]fleetSite, error) {
	all := make([]fleetSite, 0, 1+len(peers))
	all = append(all, local)
	all = append(all, peers...)
	var sites []fleetSite
	remoteCount := 0
	for _, site := range all {
		if len(selected) == 0 || slices.Contains(selected, site.ID) {
			sites = append(sites, site)
			if site.ID != local.ID {
				remoteCount++
			}
		}
	}
	if len(selected) != 0 && len(sites) != len(selected) {
		return nil, kube.E(409, "A selected installation is no longer registered. Refresh the cluster list.")
	}
	if !directory && remoteCount > fleetSelectedPeerLimit {
		return nil, kube.E(400, "Choose up to ten remote clusters.")
	}
	return sites, nil
}

func withFleetSite(result fleetObservation, site fleetSite) fleetObservation {
	result.ID, result.Label, result.Origin = site.ID, site.Label, site.Origin
	return result
}

func fleetFanout(ctx context.Context, sites []fleetSite, localID string, slots chan struct{}, local func(context.Context) (fleetObservation, error), remote func(context.Context, fleetSite) (fleetObservation, error)) (fleetReport, error) {
	out := fleetReport{LocalID: localID, Sites: make([]fleetObservation, len(sites))}
	read := func(i int, fn func(context.Context) (fleetObservation, error)) {
		deadline, cancel := context.WithTimeout(ctx, fleetSiteDeadline)
		defer cancel()
		result, err := fn(deadline)
		if err != nil {
			result = fleetFailure(err)
		}
		out.Sites[i] = withFleetSite(result, sites[i])
	}
	var reads sync.WaitGroup
	remoteJobs := make(chan int, len(sites))
	for i, site := range sites {
		if site.ID == localID {
			reads.Go(func() { read(i, local) })
		} else {
			remoteJobs <- i
		}
	}
	close(remoteJobs)
	for range min(fleetParallelPeers, len(remoteJobs)) {
		reads.Go(func() {
			for i := range remoteJobs {
				read(i, func(ctx context.Context) (fleetObservation, error) {
					return withFleetSlot(ctx, slots, func() (fleetObservation, error) { return remote(ctx, sites[i]) })
				})
			}
		})
	}
	reads.Wait()
	for _, site := range out.Sites {
		out.Partial = out.Partial || site.Partial
	}
	return out, ctx.Err()
}

func withFleetSlot(ctx context.Context, slots chan struct{}, read func() (fleetObservation, error)) (fleetObservation, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return fleetObservation{}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return fleetObservation{}, err
	}
	return read()
}

func fleetFailure(err error) fleetObservation {
	state, message := "offline", "This cluster could not be reached."
	var status *kube.Error
	if errors.Is(err, context.DeadlineExceeded) {
		message = "This cluster did not respond within the read limit."
	} else if errors.As(kube.SDKError(err), &status) {
		switch status.Code {
		case 401:
			state, message = "signin", "Sign in on this cluster to view its evidence."
		case 403:
			state, message = "denied", "This identity does not have access to the requested evidence."
		case 409, 410:
			state, message = "changed", "Cluster trust or the selected evidence changed. Refresh to continue."
		case 404, 422, 429, 503:
			state, message = "unavailable", "The requested evidence is currently unavailable."
		case 504:
			message = "This cluster did not respond within the read limit."
		}
	}
	return fleetObservation{State: state, Partial: true, Message: message}
}

func readFleetPeer(s *Server, r *http.Request, site fleetSite, kind string, query fleetQuery) (fleetObservation, error) {
	values := url.Values{}
	for key, value := range map[string]string{"namespace": query.namespace, "q": query.q, "cursor": query.cursor} {
		if value != "" {
			values.Set(key, value)
		}
	}
	path := fleetPeerPath + kind
	if len(values) > 0 {
		path += "?" + values.Encode()
	}
	var out fleetObservation
	if err := s.fleetRemote(r, site.ID, path, &out); err != nil {
		return out, err
	}
	if out.ID != site.ID || !validFleetProjection(out, kind, query) {
		return fleetObservation{}, kube.E(409, "The peer returned incompatible evidence.")
	}
	return out, nil
}

func validFleetProjection(o fleetObservation, kind string, q fleetQuery) bool {
	if !slices.Contains([]string{"ready", "degraded", "offline", "signin", "denied", "changed", "unavailable", "unknown"}, o.State) ||
		o.Version != "" && !validFleetVersion(o.Version) || len(o.ObservedAt) > 40 || len(o.Architectures) > 8 || len(o.Cursor) > fleetInnerCursorLimit || len(o.Message) > 256 ||
		len(o.Applications) > fleetSearchLimit || kind == "summary" && (len(o.Applications) != 0 || o.Cursor != "") {
		return false
	}
	if slices.Contains([]string{"offline", "signin", "denied", "changed", "unavailable"}, o.State) &&
		(o.Version != "" || o.ObservedAt != "" || len(o.Architectures) != 0 || o.Nodes != nil || o.ReadyNodes != nil ||
			o.CPUPercent != nil || o.FreeMilliCPU != nil || len(o.Applications) != 0 || o.Cursor != "") {
		return false
	}
	if o.ObservedAt != "" {
		if _, err := time.Parse(time.RFC3339Nano, o.ObservedAt); err != nil {
			return false
		}
	}
	for _, arch := range o.Architectures {
		if !slices.Contains([]string{"amd64", "arm64", "arm", "386", "ppc64le", "s390x", "riscv64", "unknown"}, arch) {
			return false
		}
	}
	if o.Nodes != nil && (*o.Nodes < 0 || *o.Nodes > diagnosticPageSize*diagnosticPages) ||
		o.ReadyNodes != nil && (o.Nodes == nil || *o.ReadyNodes < 0 || *o.ReadyNodes > *o.Nodes) ||
		o.CPUPercent != nil && (!historyFinite(*o.CPUPercent) || *o.CPUPercent > 100) ||
		o.FreeMilliCPU != nil && (*o.FreeMilliCPU < 0 || *o.FreeMilliCPU >= 1<<53) {
		return false
	}
	if !o.Partial && (!slices.Contains([]string{"ready", "degraded"}, o.State) || o.Cursor != "") {
		return false
	}
	seen := map[[3]string]bool{}
	for _, app := range o.Applications {
		key := [3]string{app.Namespace, app.Name, app.Container}
		if seen[key] || q.namespace != "" && app.Namespace != q.namespace || !validFleetApplication(app) || !matchFleetApplication(app, q.q) {
			return false
		}
		seen[key] = true
	}
	return true
}
