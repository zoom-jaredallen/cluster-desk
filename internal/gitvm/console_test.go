package gitvm

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestConsoleChanges(t *testing.T) {
	sha := strings.Repeat("a", 40)
	image := "sha256:" + strings.Repeat("1", 64)
	next := strings.Repeat("b", 40)
	digest := "sha256:" + strings.Repeat("2", 64)
	source := "apiVersion: source.toolkit.fluxcd.io/v1\nkind: GitRepository\nmetadata: {name: desk, namespace: lab}\nspec:\n  url: https://github.com/zoom-jaredallen/cluster-desk.git\n  ref:\n    commit: " + sha + "\n"
	helm := "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: desk, namespace: lab}\nspec:\n  releaseName: desk\n  chart:\n    spec:\n      chart: ./deploy/chart\n      sourceRef: {kind: GitRepository, name: desk}\n  values:\n    image:\n      repository: ghcr.io/zoom-jaredallen/cluster-desk\n      digest: " + image + "\n    # untouched\n"
	change := ConsolePins{Directory: "apps/desk", Name: "desk", Namespace: "lab", Commit: sha, Digest: image, NextCommit: next, NextDigest: digest}
	edits, err := change.Changes(source, helm)
	if err != nil || len(edits) != 2 || edits[0].Content != strings.Replace(source, sha, next, 1) || edits[1].Content != strings.Replace(helm, image, digest, 1) {
		t.Fatal("unexpected proposal", err)
	}
	for _, s := range []string{strings.Replace(helm, image, digest, 1), strings.Replace(helm, "name: desk", "name: other", 1), helm + "---\nkind: Secret\n", strings.Replace(helm, "  chart:", "  suspend: true\n  chart:", 1)} {
		if _, err := change.Changes(source, s); err == nil {
			t.Fatal("accepted mismatched source")
		}
	}
}

func TestDraftConsoleChange(t *testing.T) {
	head := strings.Repeat("a", 40)
	branch := "codex/console-upgrade-" + head[:12]
	var requests int
	g := Git{Repo: "org/lab", Branch: "main", Token: strings.Repeat("t", 20)}
	g.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		var msg struct {
			Variables struct{ Input map[string]any }
		}
		if e := json.NewDecoder(r.Body).Decode(&msg); e != nil {
			t.Fatal(e)
		}
		input := msg.Variables.Input
		requests++
		var body string
		switch requests {
		case 1:
			body = `{"repository":{"id":"R","ref":{"target":{"oid":"` + head + `"}}}}`
		case 2:
			if input["name"] != "refs/heads/"+branch || input["oid"] != head {
				t.Fatal("wrong branch")
			}
			body = `{"createRef":{"ref":{"name":"` + branch + `"}}}`
		case 3:
			if input["branch"].(map[string]any)["branchName"] != branch || input["expectedHeadOid"] != head {
				t.Fatal("unexpected commit destination")
			}
			body = `{"createCommitOnBranch":{"commit":{"oid":"` + strings.Repeat("b", 40) + `"}}}`
		case 4:
			if input["draft"] != true || input["baseRefName"] != "main" || input["headRefName"] != branch {
				t.Fatal("not a draft")
			}
			body = `{"createPullRequest":{"pullRequest":{"url":"https://github.com/org/lab/pull/42"}}}`
		default:
			t.Fatal("unexpected GitHub write")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":` + body + `}`))}, nil
	})
	edits := []Change{{Path: "gitrepository.yaml"}, {Path: "helmrelease.yaml"}}
	link, err := g.DraftConsoleChange(t.Context(), head, "Update", edits)
	if err != nil || requests != 4 || !strings.HasSuffix(link, "/42") {
		t.Fatal("bad draft", err)
	}
	requests = 0
	if _, err := g.DraftConsoleChange(t.Context(), strings.Repeat("b", 40), "Update", edits); err == nil || requests != 1 {
		t.Fatal("base moved")
	}
}
