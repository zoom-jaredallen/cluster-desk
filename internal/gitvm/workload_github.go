package gitvm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
)

var (
	ErrWorkloadAccess   = errors.New("Check GitHub repository write access and the configured branch.")
	ErrWorkloadConflict = errors.New("The base, draft branch or pull request changed. Inspect GitHub and review again.")
	ErrWorkloadMissing  = errors.New("No pull request was found for this review.")
)

// WorkloadDraft is reconstructed from an authenticated receipt. Patch is
// the digest of the complete reviewed file, never the file itself.
type WorkloadDraft struct {
	Branch, Base, Path, Patch string
}

type WorkloadPull struct {
	URL, State, MergeCommit, Checks, ReviewDecision string
}

type workloadCommit struct {
	OID                     string
	ChangedFilesIfAvailable int
	Parents                 struct{ Nodes []struct{ OID string } }
}
type workloadRepository struct {
	ID, ViewerPermission string
	IsArchived           bool
	DefaultBranchRef     struct{ Name string }
	Base                 struct{ Target workloadCommit }
	Draft                *struct{ Target workloadCommit }
	PullRequests         struct {
		Nodes []struct {
			Number                                      int
			BaseRefName, HeadRefName, HeadRefOid, State string
			ReviewDecision                              string
			HeadRepository                              struct{ ID string }
			MergeCommit                                 struct{ OID string }
			Commits                                     struct {
				Nodes []struct{ Commit workloadCommit }
			}
		}
	}
}

const workloadAccessQuery = `query WorkloadAccess($o:String!,$n:String!,$base:String!){
	repository(owner:$o,name:$n){id viewerPermission isArchived defaultBranchRef{name} base:ref(qualifiedName:$base){target{oid}}}}`

const workloadPullQuery = `query WorkloadPull($o:String!,$n:String!,$base:String!,$draft:String!,$branch:String!){
	repository(owner:$o,name:$n){
		id viewerPermission isArchived defaultBranchRef{name}
		base:ref(qualifiedName:$base){target{oid}}
		draft:ref(qualifiedName:$draft){target{oid ... on Commit{...Proof}}}
		pullRequests(first:2,headRefName:$branch){
			nodes{number baseRefName headRefName headRefOid headRepository{id} state reviewDecision mergeCommit{oid}
				commits(last:1){nodes{commit{oid ...Proof}}}}}
	}}
	fragment Proof on Commit {changedFilesIfAvailable parents(first:2){nodes{oid}}}`

func (g Git) workloadRepository(ctx context.Context, branch string) (*workloadRepository, error) {
	query := workloadAccessQuery
	v := g.vars()
	v["base"] = "refs/heads/" + g.Branch
	if branch != "" {
		query = workloadPullQuery
		v["draft"] = "refs/heads/" + branch
		v["branch"] = branch
	}
	var r struct{ Repository workloadRepository }
	if err := g.call(ctx, query, v, &r); err != nil {
		return nil, err
	}
	repo := &r.Repository
	if repo.ID == "" || !oid.MatchString(repo.Base.Target.OID) || repo.DefaultBranchRef.Name == "" || repo.IsArchived ||
		(repo.ViewerPermission != "WRITE" && repo.ViewerPermission != "ADMIN" && repo.ViewerPermission != "MAINTAIN") {
		return nil, ErrWorkloadAccess
	}
	if branch != "" && (branch == g.Branch || branch == repo.DefaultBranchRef.Name || repo.PullRequests.Nodes == nil || len(repo.PullRequests.Nodes) > 1) {
		return nil, ErrWorkloadConflict
	}
	return repo, nil
}

// WorkloadHead checks the repository's current permission in addition to
// file readability. GitHub enforces the token's finer scopes at each write.
func (g Git) WorkloadHead(ctx context.Context) (string, error) {
	r, err := g.workloadRepository(ctx, "")
	if err != nil {
		return "", err
	}
	return r.Base.Target.OID, nil
}

func (d WorkloadDraft) valid() bool {
	return strings.HasPrefix(d.Branch, "clusterdesk/workload-") && SafePath(d.Branch) && oid.MatchString(d.Base) && workloadPath(d.Path) && len(d.Patch) == 64
}

func WorkloadPatch(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func (g Git) verifyWorkloadCommit(ctx context.Context, d WorkloadDraft, c workloadCommit) error {
	if !oid.MatchString(c.OID) || c.ChangedFilesIfAvailable != 1 || len(c.Parents.Nodes) != 1 || c.Parents.Nodes[0].OID != d.Base {
		return ErrWorkloadConflict
	}
	body, err := g.File(ctx, c.OID, d.Path)
	if err != nil {
		return err
	}
	if WorkloadPatch(body) != d.Patch {
		return ErrWorkloadConflict
	}
	return nil
}

func (g Git) workloadPull(ctx context.Context, d WorkloadDraft, repo *workloadRepository) (WorkloadPull, error) {
	var out WorkloadPull
	if len(repo.PullRequests.Nodes) == 0 {
		return out, ErrWorkloadMissing
	}
	p := repo.PullRequests.Nodes[0]
	if p.Number < 1 || p.HeadRepository.ID != repo.ID || p.BaseRefName != g.Branch || p.HeadRefName != d.Branch ||
		len(p.Commits.Nodes) != 1 || p.Commits.Nodes[0].Commit.OID != p.HeadRefOid ||
		(p.State != "OPEN" && p.State != "MERGED" && p.State != "CLOSED") ||
		p.State == "OPEN" && (repo.Draft == nil || repo.Draft.Target.OID != p.HeadRefOid) {
		return out, ErrWorkloadConflict
	}
	if err := g.verifyWorkloadCommit(ctx, d, p.Commits.Nodes[0].Commit); err != nil {
		return out, err
	}
	out.URL = "https://github.com/" + g.Repo + "/pull/" + strconv.Itoa(p.Number)
	out.State = strings.ToLower(p.State)
	switch p.ReviewDecision {
	case "APPROVED":
		out.ReviewDecision = "approved"
	case "CHANGES_REQUESTED":
		out.ReviewDecision = "changes requested"
	case "REVIEW_REQUIRED":
		out.ReviewDecision = "review required"
	default:
		out.ReviewDecision = "unavailable"
	}
	if p.State == "MERGED" && oid.MatchString(p.MergeCommit.OID) {
		out.MergeCommit = p.MergeCommit.OID
	}
	// Checks can require a separate read scope. Keep the PR visible when
	// GitHub cannot supply a rollup.
	out.Checks = "unknown"
	v := g.vars()
	v["head"] = p.HeadRefOid
	var check struct {
		Repository struct {
			Object struct{ StatusCheckRollup struct{ State string } }
		}
	}
	if g.call(ctx, `query WorkloadChecks($o:String!,$n:String!,$head:GitObjectID!){repository(owner:$o,name:$n){object(oid:$head){... on Commit{statusCheckRollup{state}}}}}`, v, &check) == nil {
		switch state := check.Repository.Object.StatusCheckRollup.State; state {
		case "PENDING", "SUCCESS", "ERROR", "FAILURE", "EXPECTED":
			out.Checks = strings.ToLower(state)
		}
	}
	return out, nil
}

func (g Git) WorkloadPull(ctx context.Context, d WorkloadDraft) (WorkloadPull, error) {
	if !d.valid() {
		return WorkloadPull{}, ErrWorkloadConflict
	}
	r, err := g.workloadRepository(ctx, d.Branch)
	if err != nil {
		return WorkloadPull{}, err
	}
	return g.workloadPull(ctx, d, r)
}

// CanResumeWorkload checks the exact request branch without creating or
// changing it. DraftWorkload repeats these checks on an explicit retry.
func (g Git) CanResumeWorkload(ctx context.Context, d WorkloadDraft) bool {
	if !d.valid() {
		return false
	}
	r, err := g.workloadRepository(ctx, d.Branch)
	if err != nil || len(r.PullRequests.Nodes) != 0 || r.Base.Target.OID != d.Base || r.Draft == nil {
		return false
	}
	return r.Draft.Target.OID == d.Base || g.verifyWorkloadCommit(ctx, d, r.Draft.Target) == nil
}

// DraftWorkload resumes a request-specific branch at its exact reviewed
// base or single verified commit. Never update refs, force push or merge.
// Every retry starts with a read, including after an ambiguous timeout.
func (g Git) DraftWorkload(ctx context.Context, d WorkloadDraft, title string, edit Change) (WorkloadPull, error) {
	var empty WorkloadPull
	if !d.valid() || edit.Path != d.Path || WorkloadPatch(edit.Content) != d.Patch {
		return empty, ErrWorkloadConflict
	}
	r, err := g.workloadRepository(ctx, d.Branch)
	if err != nil {
		return empty, err
	}
	if len(r.PullRequests.Nodes) != 0 {
		return g.workloadPull(ctx, d, r)
	}
	if r.Base.Target.OID != d.Base {
		return empty, ErrWorkloadConflict
	}
	if r.Draft == nil {
		input := map[string]any{"repositoryId": r.ID, "name": "refs/heads/" + d.Branch, "oid": d.Base}
		var created struct {
			CreateRef struct{ Ref struct{ Name string } }
		}
		if g.call(ctx, `mutation($input:CreateRefInput!){createRef(input:$input){ref{name}}}`, map[string]any{"input": input}, &created) != nil || created.CreateRef.Ref.Name != d.Branch {
			return empty, networkError
		}
	}
	if r.Draft == nil || r.Draft.Target.OID == d.Base {
		fork := g
		fork.Branch = d.Branch
		if _, err = fork.Commit(ctx, d.Base, title, edit); err != nil {
			return empty, err
		}
	}
	// Confirm the actual branch and its parent, even after our own commit.
	r, err = g.workloadRepository(ctx, d.Branch)
	if err != nil {
		return empty, err
	}
	if len(r.PullRequests.Nodes) != 0 {
		return g.workloadPull(ctx, d, r)
	}
	if r.Base.Target.OID != d.Base || r.Draft == nil {
		return empty, ErrWorkloadConflict
	}
	if err = g.verifyWorkloadCommit(ctx, d, r.Draft.Target); err != nil {
		return empty, err
	}
	input := map[string]any{"repositoryId": r.ID, "baseRefName": g.Branch, "headRefName": d.Branch, "title": title, "draft": true}
	var created struct {
		CreatePullRequest struct{ PullRequest struct{ Number int } }
	}
	if g.call(ctx, `mutation($input:CreatePullRequestInput!){createPullRequest(input:$input){pullRequest{number}}}`, map[string]any{"input": input}, &created) != nil || created.CreatePullRequest.PullRequest.Number < 1 {
		return empty, networkError
	}
	return g.WorkloadPull(ctx, d)
}

// ContainsWorkloadMerge proves descent only when GitHub returns the merge
// among a bounded number of ancestors. A longer history stays unverified.
func (g Git) ContainsWorkloadMerge(ctx context.Context, applied, merge string) bool {
	if !oid.MatchString(applied) || !oid.MatchString(merge) {
		return false
	}
	if applied == merge {
		return true
	}
	v := g.vars()
	v["head"] = applied
	var r struct {
		Repository struct {
			Object struct {
				History struct{ Nodes []struct{ OID string } }
			}
		}
	}
	if g.call(ctx, `query WorkloadHistory($o:String!,$n:String!,$head:GitObjectID!){repository(owner:$o,name:$n){object(oid:$head){... on Commit{history(first:100){nodes{oid}}}}}}`, v, &r) != nil {
		return false
	}
	for _, n := range r.Repository.Object.History.Nodes {
		if n.OID == merge {
			return true
		}
	}
	return false
}
