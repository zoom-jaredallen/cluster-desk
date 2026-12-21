package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	su "clusterdesk.local/clusterdesk/internal/selfupdate"
)

func (s *Server) consoleProposal(w http.ResponseWriter, r *http.Request, u *consoleUpdates, out client.ConsoleUpdate, review client.ConsoleReview, apply client.ConsoleApply) error {
	ctx := r.Context()
	conflict := kube.E(409, "Check the Flux source, repository permissions and release pins. Review again before creating a draft.")
	cfg, g := gitConfig()
	if !cfg.Configured || cfg.Namespace != u.namespace || !s.gitAdmin(r) || out.State != "proposal" {
		return conflict
	}
	if apply.ReviewId != "" {
		if u.cache.Revalidate(ctx) != nil {
			return conflict
		}
		out = u.view()
		if out.State != "proposal" {
			return conflict
		}
	} else if review.Target != out.Target {
		return conflict
	}
	snap := u.cache.Snapshot()
	var current su.Release
	for _, v := range snap.Feed.Releases {
		if v.Version == su.Current && v.Index == u.image && !v.Withdrawn {
			current = v
		}
	}
	head, e := g.Head(ctx)
	if e != nil {
		return conflict
	}
	dir := os.Getenv("CLUSTERDESK_GIT_DIRECTORY")
	source, e := g.File(ctx, head, path.Join(dir, "gitrepository.yaml"))
	if e != nil {
		return conflict
	}
	helm, e := g.File(ctx, head, path.Join(dir, "helmrelease.yaml"))
	if e != nil {
		return conflict
	}
	pins := gitvm.ConsolePins{Directory: dir, Name: u.release, Namespace: u.namespace, Commit: current.Commit, Digest: u.image, NextCommit: out.Commit, NextDigest: out.Digest}
	edits, e := pins.Changes(source, helm)
	if e != nil {
		return conflict
	}
	out.Repository = g.Repo
	out.Base = g.Branch + " @ " + head
	raw, _ := json.Marshal([]any{"draft", s.profileKey(r), g.Repo, g.Branch, head, pins, snap.Feed.Revision, out.Target})
	binding := deskDigest(raw)
	if apply.ReviewId == "" {
		out.ReviewId, e = u.reviews.issue(binding, time.Now())
		if e != nil {
			return e
		}
		output(w, 200, out)
		return nil
	}
	if !u.reviews.consume(apply.ReviewId, binding, time.Now()) {
		return conflict
	}
	out.PullUrl, e = g.DraftConsoleChange(ctx, head, "Update Cluster Desk to "+out.Target, edits)
	if e != nil {
		return kube.E(502, "Check GitHub for an existing draft or branch before retrying. No merge was requested.")
	}
	out.State = "draft"
	out.Reason = "Draft created. Review and merge in GitHub, then check Flux reconciliation."
	output(w, 202, out)
	return nil
}
