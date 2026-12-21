package gitvm

import (
	"context"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ConsolePins accepts two plain manifests at an operator-configured path.
// The browser never supplies a path, branch, repository or replacement value.
type ConsolePins struct {
	Directory, Name, Namespace, Commit, Digest, NextCommit, NextDigest string
}

var indexDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func (p ConsolePins) Changes(source, helm string) ([]Change, error) {
	if !SafePath(p.Directory) || !oid.MatchString(p.Commit) || !oid.MatchString(p.NextCommit) || !indexDigest.MatchString(p.Digest) || !indexDigest.MatchString(p.NextDigest) {
		return nil, unsafe
	}
	src, e := parse(source)
	if e != nil {
		return nil, e
	}
	hr, e := parse(helm)
	if e != nil {
		return nil, e
	}
	for _, n := range []*yaml.Node{src, hr} {
		m := field(n, "metadata")
		s := field(n, "spec")
		if text(m, "name") != p.Name || text(m, "namespace") != p.Namespace || field(s, "kubeConfig").Kind != 0 || text(s, "suspend") == "true" {
			return nil, unsafe
		}
	}
	ss := field(src, "spec")
	ref := field(ss, "ref")
	hs := field(hr, "spec")
	chart := field(field(hs, "chart"), "spec")
	link := field(chart, "sourceRef")
	image := field(field(hs, "values"), "image")
	if text(src, "apiVersion") != "source.toolkit.fluxcd.io/v1" || text(src, "kind") != "GitRepository" || text(ss, "url") != "https://github.com/zoom-jaredallen/cluster-desk.git" || len(ref.Content) != 2 ||
		text(hr, "apiVersion") != "helm.toolkit.fluxcd.io/v2" || text(hr, "kind") != "HelmRelease" || text(hs, "releaseName") != p.Name ||
		text(chart, "chart") != "./deploy/chart" || text(link, "kind") != "GitRepository" || text(link, "name") != p.Name || text(image, "repository") != "ghcr.io/zoom-jaredallen/cluster-desk" {
		return nil, unsafe
	}
	for _, ns := range []string{text(link, "namespace"), text(hs, "targetNamespace"), text(hs, "storageNamespace")} {
		if ns != "" && ns != p.Namespace {
			return nil, unsafe
		}
	}
	var edits []Change
	for _, v := range []struct {
		file, raw, old, next string
		node                 *yaml.Node
	}{
		{"gitrepository.yaml", source, p.Commit, p.NextCommit, field(ref, "commit")},
		{"helmrelease.yaml", helm, p.Digest, p.NextDigest, field(image, "digest")},
	} {
		if v.node.Kind != yaml.ScalarNode || v.node.Value != v.old || strings.Count(v.raw, v.old) != 1 {
			return nil, unsafe
		}
		edits = append(edits, Change{Path: path.Join(p.Directory, v.file), Content: strings.Replace(v.raw, v.old, v.next, 1)})
	}
	return edits, nil
}

// DraftConsoleChange only creates a new deterministic branch. A partial
// failure is left for inspection, never retried against an existing branch.
func (g Git) DraftConsoleChange(ctx context.Context, head, title string, edits []Change) (string, error) {
	if !oid.MatchString(head) || len(edits) != 2 {
		return "", unsafe
	}
	var repo struct {
		Repository struct {
			ID  string
			Ref struct{ Target struct{ OID string } }
		}
	}
	vars := g.vars()
	vars["ref"] = "refs/heads/" + g.Branch
	if g.call(ctx, `query($o:String!,$n:String!,$ref:String!){repository(owner:$o,name:$n){id ref(qualifiedName:$ref){target{oid}}}}`, vars, &repo) != nil || repo.Repository.ID == "" || repo.Repository.Ref.Target.OID != head {
		return "", networkError
	}
	branch := "codex/console-upgrade-" + head[:12]
	if g.Branch == branch {
		return "", unsafe
	}
	input := map[string]any{"repositoryId": repo.Repository.ID, "name": "refs/heads/" + branch, "oid": head}
	var created struct {
		CreateRef struct{ Ref struct{ Name string } }
	}
	if g.call(ctx, `mutation($input:CreateRefInput!){createRef(input:$input){ref{name}}}`, map[string]any{"input": input}, &created) != nil || created.CreateRef.Ref.Name != branch {
		return "", networkError
	}
	fork := g
	fork.Branch = branch
	if _, err := fork.Commit(ctx, head, title, edits...); err != nil {
		return "", networkError
	}
	var pr struct {
		CreatePullRequest struct{ PullRequest struct{ URL string } }
	}
	input = map[string]any{"repositoryId": repo.Repository.ID, "baseRefName": g.Branch, "headRefName": branch, "title": title, "draft": true}
	if g.call(ctx, `mutation($input:CreatePullRequestInput!){createPullRequest(input:$input){pullRequest{url}}}`, map[string]any{"input": input}, &pr) != nil {
		return "", networkError
	}
	link := pr.CreatePullRequest.PullRequest.URL
	if !strings.HasPrefix(link, "https://github.com/"+g.Repo+"/pull/") {
		return "", networkError
	}
	return link, nil
}
