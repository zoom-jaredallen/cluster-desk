package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func (s *Server) imageUpdateScope(r *http.Request, namespace, namespaceUID string) string {
	actor := s.principal(r)
	return sgDigest([]string{s.Cluster.Base, s.ClusterName, s.Mode, actor.actor, actor.role, namespace, namespaceUID})
}

// F11 has already verified current Deployment visibility and UID before
// invoking the history readers. Recheck namespace identity to scope the
// operation journal, then project only the reviewed image field.
func (s *Server) timelineImageUpdateHistory(r *http.Request, k *kube.Clients, report client.WorkloadTimeline, since time.Time) ([]client.TimelineObservation, client.TimelineCoverage) {
	coverage := client.TimelineCoverage{Source: "Image updates", State: "partial", Reason: "Image update receipts for the current actor and workload UID."}
	if s.Desk == nil || s.Desk.db == nil {
		coverage.State, coverage.Reason = "disabled", "Image update receipts are unavailable."
		return nil, coverage
	}
	// The default installation has no image update operations. Skip
	// namespace I/O until the durable journal contains at least one.
	present := errors.New("image update receipt present")
	err := s.Desk.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, imageUpdatePrefix, func(_ string, _ []byte) error { return present })
	})
	if err == nil {
		return nil, coverage
	}
	if !errors.Is(err, present) {
		coverage.State, coverage.Reason = "unavailable", "Image update history could not be read."
		return nil, coverage
	}
	target, ctx := report.Target, r.Context()
	api, err := k.CoreV1()
	if err != nil {
		coverage.State = "unavailable"
		return nil, coverage
	}
	ns, err := api.Namespaces().Get(ctx, target.Namespace, meta.GetOptions{})
	if err != nil || !storageIdentity(ns, "", target.Namespace) || ns.Status.Phase != core.NamespaceActive || ns.DeletionTimestamp != nil {
		coverage.State, coverage.Reason = "unavailable", "Namespace identity could not be verified."
		return nil, coverage
	}
	prefix := imageUpdatePrefix + s.imageUpdateScope(r, ns.Name, string(ns.UID)) + "/"
	var observations []client.TimelineObservation
	err = s.Desk.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, prefix, func(_ string, raw []byte) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			var rec imageUpdateRecord
			if err := json.Unmarshal(raw, &rec); err != nil {
				return err
			}
			for _, step := range rec.Steps {
				item := step.Item
				at := step.ObservedAt
				if at.IsZero() {
					at = rec.Updated
				}
				if !step.Attempted || item.Target.UID != target.UID || item.Target.Name != target.Name || at.Before(since) {
					continue
				}
				status, summary := "change", "Image update submitted"
				switch item.State {
				case "verified":
					status, summary = "healthy", "Image update verified"
					if item.Change == "restore" {
						summary = "Previous image digest restored"
					}
				case "blocked":
					status, summary = "failed", "Image update needs recovery"
				case "waiting-for-git":
					status, summary = "pending", "Image draft awaiting review or Flux"
				}
				observations = append(observations, client.TimelineObservation{
					Id:     "image-update:" + sgDigest([]string{step.Manager, item.Target.UID, item.Target.Container, item.CandidateDigest}),
					Source: coverage.Source, Target: target, Summary: summary, State: status, OccurredAt: diagnosticStamp(at),
					Changes: []client.TimelineChange{{Field: item.Target.Container + " image", Before: item.Component.Image, After: item.CandidateImage}},
					Links:   []client.TimelineLink{timelineLink("rollout", target)},
				})
			}
			return nil
		})
	})
	if err != nil {
		coverage.State, coverage.Reason = "unavailable", "Image update history could not be read completely."
	}
	slices.SortFunc(observations, timelineCompare)
	return observations[:min(len(observations), 20)], coverage
}
