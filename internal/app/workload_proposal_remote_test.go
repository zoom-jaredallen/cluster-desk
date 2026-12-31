package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The GraphQL transport feeds the actual reviewed bytes to a disposable
// Git remote. The reviewer and Flux are advanced independently by the test.
func TestWorkloadProposalIsolatedRemote(t *testing.T) {
	f := newProposalFixture(t)
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(fixtureGitEnv(dir), "GIT_ALLOW_PROTOCOL=file")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("local fixture git %s: %v", args[0], err)
		}
		return strings.TrimSuffix(string(out), "\n")
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "apps", path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("init", "-q", "--bare", "-b", "main", "origin.git")
	// The receiving Git process schedules its own maintenance after pushes.
	git("--git-dir=origin.git", "config", "receive.autoGC", "false")
	git("remote", "add", "origin", filepath.Join(dir, "origin.git"))
	if err := os.Mkdir(filepath.Join(dir, "apps"), 0700); err != nil {
		t.Fatal(err)
	}
	write("notes.yaml", f.document)
	write("kustomization.yaml", "resources: [notes.yaml]\n")
	git("add", "apps")
	git("commit", "-qm", "Base")
	git("push", "-q", "origin", "main")
	f.base = git("rev-parse", "main")
	f.head, f.applied = f.base, f.base
	f.commit = func(branch, body string) string {
		git("switch", "-qc", branch, f.base)
		write("notes.yaml", body)
		git("commit", "-qam", "Draft")
		git("push", "-q", "origin", branch)
		return git("rev-parse", "HEAD")
	}
	in := f.review(false)
	draft := f.run("apply", in, 202)
	remote := func(args ...string) string { return git(append([]string{"--git-dir=origin.git"}, args...)...) }
	if remote("rev-parse", "main") != f.base || remote("rev-parse", draft.DraftBranch+"^") != f.base ||
		remote("diff", "--name-only", "main", draft.DraftBranch) != "apps/notes.yaml" ||
		remote("show", draft.DraftBranch+":apps/notes.yaml")+"\n" != proposalYAML(f.next) {
		t.Fatal("draft changed the default branch, parent, path or unrelated bytes")
	}
	git("switch", "-q", "main")
	git("merge", "-q", "--no-ff", "-m", "Fixture reviewer approval", draft.DraftBranch)
	git("push", "-q", "origin", "main")
	f.merge = remote("rev-parse", "main")
	f.pr, f.head = "MERGED", f.merge
	if out := f.run("status", in, 200); out.State != "merged" || out.Reconciliation != "pending" {
		t.Fatal("merged commit reported applied before Flux")
	}
	f.applied, f.document, f.image = f.merge, remote("show", "main:apps/notes.yaml")+"\n", f.next
	if out := f.run("status", in, 200); out.State != "ready" || out.AppliedRevision != f.merge || out.Endpoints != "ready" {
		t.Fatal("applied merge was not verified")
	}
}
