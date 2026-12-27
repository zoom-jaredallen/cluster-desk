package app

import (
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Timeline entries use verified current read visibility. A historic receipt
// with only a name cannot describe a replica or configuration replacement.
func (s *Server) timelineConfigRestartHistory(r *http.Request, k *kube.Clients, report client.WorkloadTimeline, since time.Time) ([]client.TimelineObservation, client.TimelineCoverage) {
	const source = "Activity"
	coverage := client.TimelineCoverage{Source: source, State: "partial", Reason: "Only UID-bound restart receipts visible to the current actor are included."}
	if s.Desk == nil || s.Desk.db == nil {
		coverage.State, coverage.Reason = "disabled", "Persistent restart receipts are disabled."
		return nil, coverage
	}
	links := map[string]client.TimelineLink{}
	target := report.Target
	for _, link := range report.Links {
		if link.View == "configuration" && link.Target.Namespace == target.Namespace {
			links[link.Target.UID] = link
		}
	}
	if len(links) == 0 {
		return nil, coverage
	}
	ctx := r.Context()
	api, err := k.CoreV1()
	if err != nil {
		coverage.State, coverage.Reason = "unavailable", "Namespace identity could not be verified."
		return nil, coverage
	}
	namespace, err := api.Namespaces().Get(ctx, target.Namespace, meta.GetOptions{})
	if err != nil || namespace.Name != target.Namespace || !deliveryIdentityToken(string(namespace.UID)) {
		coverage.State, coverage.Reason = "unavailable", "Namespace identity could not be verified."
		return nil, coverage
	}
	var observations []client.TimelineObservation
	for _, row := range s.configRestartObservations(r, target.Namespace, string(namespace.UID), target.UID) {
		link, ok := links[row.ConfigUID]
		if !ok || link.Target.Kind != row.ConfigKind || link.Target.Name != row.ConfigName || row.At.Before(since) {
			continue
		}
		state, summary := "unknown", "Configuration restart needs verification"
		switch row.State {
		case "verified":
			state, summary = "healthy", "Configuration restart verified"
		case "submitted":
			state, summary = "change", "Configuration restart submitted"
		case "blocked", "failed":
			state, summary = "failed", "Configuration restart was blocked"
		}
		id := "restart:" + lbToken([]any{target.UID, row.ConfigUID, row.ConfigResourceVersion, row.At})
		observations = append(observations, client.TimelineObservation{Id: id, Source: source, Target: target,
			Summary: summary + " · " + row.ConfigName, State: state, OccurredAt: diagnosticStamp(row.At), Links: []client.TimelineLink{link}})
	}
	return observations, coverage
}
