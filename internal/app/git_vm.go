package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func fluxOwner(labels map[string]string) string {
	ns, name := labels["kustomize.toolkit.fluxcd.io/namespace"], labels["kustomize.toolkit.fluxcd.io/name"]
	if ns == "" || name == "" {
		return ""
	}
	return ns + "/" + name
}
func (s *Server) gitAdmin(r *http.Request) bool {
	return s.writable(r) && (s.Mode == "local" || s.allNamespaceAdmin(r))
}
func gitConfig() (client.GitConnection, gitvm.Git) {
	g := gitvm.Git{Repo: os.Getenv("CLUSTERDESK_GIT_REPOSITORY"), Branch: os.Getenv("CLUSTERDESK_GIT_BRANCH")}
	dir, ns := os.Getenv("CLUSTERDESK_GIT_DIRECTORY"), os.Getenv("CLUSTERDESK_GIT_NAMESPACE")
	enabled := g.Valid() && gitvm.SafePath(dir) && kube.Label(ns)
	if enabled {
		if b, err := os.ReadFile("/etc/clusterdesk/github/token"); err == nil {
			g.Token = strings.TrimSpace(string(b))
		}
	}
	return client.GitConnection{Enabled: enabled, Configured: g.Token != "", Repository: g.Repo, Branch: g.Branch, Path: path.Join(dir, gitvm.FileName), Namespace: ns}, g
}
func (s *Server) gitConnection(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.gitAdmin(r) {
		return kube.E(403, "Git credentials require cluster administrator access.")
	}
	info, g := gitConfig()
	if r.Method == "POST" {
		var in client.GitCredential
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if !info.Enabled || in.ConfirmRepository != g.Repo {
			return kube.E(409, "Review the configured repository before saving.")
		}
		g.Token = strings.TrimSpace(in.Token)
		if !strings.HasPrefix(g.Token, "github_pat_") {
			return kube.E(400, "Use a fine-grained GitHub personal access token limited to this repository.")
		}
		sha, err := g.Head(r.Context())
		if err != nil {
			return kube.E(502, err.Error())
		}
		if a, ok := w.(*activityWriter); ok {
			a.action = "seal"
		}
		info.Commit, err = g.Save(r.Context(), sha, path.Dir(info.Path), info.Namespace, os.Getenv("CLUSTERDESK_GIT_CERTIFICATE"))
		if err != nil {
			return kube.E(502, err.Error())
		}
	}
	output(w, 200, info)
	return nil
}

type gitSource struct{ Root, Revision, Identity string }

func gitText(o map[string]any, keys ...string) string {
	v, _, _ := u.NestedString(o, keys...)
	return v
}
func gitFlag(o map[string]any, keys ...string) bool { v, _, _ := u.NestedBool(o, keys...); return v }
func gitReady(o *u.Unstructured) bool {
	if o.GetDeletionTimestamp() != nil || gitFlag(o.Object, "spec", "suspend") {
		return false
	}
	conditions, _, _ := u.NestedSlice(o.Object, "status", "conditions")
	for _, raw := range conditions {
		c, _ := raw.(map[string]any)
		if c["type"] == "Ready" && c["status"] == "True" && c["observedGeneration"] == o.GetGeneration() {
			return true
		}
	}
	return false
}
func gitMatches(raw, repo string) bool {
	for _, prefix := range []string{"https://github.com/", "ssh://git@github.com/", "ssh://git@ssh.github.com:443/", "git@github.com:"} {
		if strings.HasPrefix(raw, prefix) && strings.EqualFold(strings.TrimSuffix(strings.TrimPrefix(raw, prefix), ".git"), repo) {
			return true
		}
	}
	return false
}
func fluxSource(ctx context.Context, c *kube.Clients, owner, ns, name, op string, g gitvm.Git) (gitSource, error) {
	return fluxSourceFor(ctx, c, owner, op == "delete", g, map[string]string{ns + "_" + name + "_kubevirt.io_VirtualMachine": "v1"})
}

// Inventory and branch checks are shared by all Git-backed changes.
func fluxSourceFor(ctx context.Context, c *kube.Clients, owner string, prune bool, g gitvm.Git, required map[string]string) (gitSource, error) {
	if len(required) == 0 {
		return gitSource{}, kube.E(409, "An existing Flux resource is required.")
	}
	return verifiedFluxSource(ctx, c, owner, prune, g, required)
}

func verifiedFluxSource(ctx context.Context, c *kube.Clients, owner string, prune bool, g gitvm.Git, required map[string]string) (gitSource, error) {
	var empty gitSource
	deny := kube.E(409, "Verify Flux ownership, pruning, source and branch. Wait for a ready, reconciled Git revision before reviewing again.")
	kn, km, ok := strings.Cut(owner, "/")
	if !ok {
		return empty, deny
	}
	d, err := c.Dynamic()
	if err != nil {
		return empty, deny
	}
	k, err := driftRead(ctx, d, "Kustomization", kn, km, "")
	if err != nil {
		return empty, err
	}
	if !gitReady(k) || prune && !gitFlag(k.Object, "spec", "prune") {
		return empty, deny
	}
	for _, key := range []string{"kubeConfig", "patches", "components", "postBuild", "namePrefix", "nameSuffix", "targetNamespace"} {
		if _, found, _ := u.NestedFieldNoCopy(k.Object, "spec", key); found {
			return empty, deny
		}
	}
	entries, _, _ := u.NestedSlice(k.Object, "status", "inventory", "entries")
	found := map[string]bool{}
	for _, raw := range entries {
		e, _ := raw.(map[string]any)
		if id, ok := e["id"].(string); ok && required[id] != "" && e["v"] == required[id] {
			found[id] = true
		}
	}
	if len(found) != len(required) || gitText(k.Object, "spec", "sourceRef", "kind") != "GitRepository" {
		return empty, deny
	}
	sn := gitText(k.Object, "spec", "sourceRef", "namespace")
	if sn == "" {
		sn = kn
	}
	src, err := driftRead(ctx, d, "GitRepository", sn, gitText(k.Object, "spec", "sourceRef", "name"), "")
	if err != nil {
		return empty, err
	}
	ref, _, _ := u.NestedMap(src.Object, "spec", "ref")
	if _, included, _ := u.NestedFieldNoCopy(src.Object, "spec", "include"); included || !gitReady(src) || !gitMatches(gitText(src.Object, "spec", "url"), g.Repo) || len(ref) != 1 || ref["branch"] != g.Branch {
		return empty, deny
	}
	rev := gitText(k.Object, "status", "lastAppliedRevision")
	prefix := g.Branch + "@sha1:"
	if !strings.HasPrefix(rev, prefix) || gitText(src.Object, "status", "artifact", "revision") != rev {
		return empty, deny
	}
	root := strings.TrimPrefix(gitText(k.Object, "spec", "path"), "./")
	if root == "" {
		root = "."
	}
	if root != "." && !gitvm.SafePath(root) {
		return empty, deny
	}
	return gitSource{root, strings.TrimPrefix(rev, prefix), string(k.GetUID()) + ":" + strconv.FormatInt(k.GetGeneration(), 10) + "/" + string(src.GetUID()) + ":" + strconv.FormatInt(src.GetGeneration(), 10)}, nil
}

func gitEligible(a *adminReview, op string) error {
	vm, i := a.q.vm, a.q.instance
	st := vm.Status
	if fluxOwner(vm.Labels) == "" || vm.DeletionTimestamp != nil || vm.Spec.Template == nil || meta.GetControllerOf(vm) != nil || len(st.StateChangeRequests)+len(st.VolumeRequests) > 0 || st.SnapshotInProgress != nil || st.RestoreInProgress != nil {
		return kube.E(409, "Review ownership and wait for pending VM changes.")
	}
	if vm.GetLabels()["kustomize.toolkit.fluxcd.io/reconcile"] == "disabled" || vm.GetAnnotations()["kustomize.toolkit.fluxcd.io/reconcile"] == "disabled" {
		return kube.E(409, "Flux reconciliation is disabled for this VM.")
	}
	if op == "stop" {
		if i == nil || !meta.IsControlledBy(i, vm) || i.DeletionTimestamp != nil || i.Status.MigrationState != nil && !i.Status.MigrationState.Completed && !i.Status.MigrationState.Failed {
			return kube.E(409, "Select a guest with a stable, owned instance.")
		}
		return nil
	}
	if !a.stopped() {
		return kube.E(409, "Stop this VM through Git first. Wait for its instance to disappear, then reopen this review.")
	}
	if op == "delete" && a.report.RunStrategy != "Halted" {
		return kube.E(409, "Set the VM run strategy to Halted in Git before removal.")
	}
	if op == "delete" && (vm.Labels["kustomize.toolkit.fluxcd.io/prune"] == "disabled" || vm.Annotations["kustomize.toolkit.fluxcd.io/prune"] == "disabled" || len(vm.Spec.DataVolumeTemplates) > 0) {
		return kube.E(409, "Review pruning and VM-owned disks manually in Git.")
	}
	return nil
}
func (s *Server) vmGit(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.gitAdmin(r) {
		return kube.E(403, "Flux changes require cluster administrator access.")
	}
	info, g := gitConfig()
	if !info.Enabled || !info.Configured {
		return kube.E(409, "Configure the sealed GitHub token in Settings and wait for Flux to mount it.")
	}
	return s.reviewGit(w, r, h, g)
}

func (s *Server) reviewGit(w http.ResponseWriter, r *http.Request, h *http.Client, g gitvm.Git) error {
	var in client.VMGitRequest
	if err := decode(w, r, &in); err != nil {
		return err
	}
	ns, name, uid := r.PathValue("ns"), r.PathValue("name"), r.Header.Get("X-ClusterDesk-VM-UID")
	action := map[string]string{"delete": "vmDelete", "stop": "stop", "start": "start"}[in.Action]
	if uid == "" || action == "" || !gitvm.SafePath(in.File) {
		return kube.E(400, "Choose a VM, operation and relative manifest path.")
	}
	if a, ok := w.(*activityWriter); ok {
		a.operation = in.Action
		a.action = "review"
		if in.Review != "" || in.ConfirmName != "" {
			a.action = "commit"
		}
	}
	c := kube.NewClients(s.Cluster.Base, h)
	ctx := r.Context()
	for _, attr := range reviewAttributes(action, actions[action], ns, name) {
		ok, e := c.Review(ctx, attr)
		if e != nil || !ok {
			return kube.E(403, "Cannot confirm permission for this VM operation.")
		}
	}
	core, err := kube.Core(s.Cluster.Base, h)
	if err != nil {
		return err
	}
	a := &adminReview{}
	q := &a.q
	q.base, q.ns, q.name, q.uid, q.http, q.core = s.Cluster.Base, ns, name, uid, h, core
	if err = a.read(ctx); err != nil {
		return err
	}
	if err = gitEligible(a, in.Action); err != nil {
		return err
	}
	owner := fluxOwner(q.vm.Labels)
	source, err := fluxSource(ctx, c, owner, ns, name, in.Action, g)
	if err != nil {
		return err
	}
	head, err := g.Head(ctx)
	if err != nil {
		return kube.E(502, err.Error())
	}
	if head != source.Revision {
		return kube.E(409, "The branch moved. Wait for Flux to apply the latest commit and review again.")
	}
	change, err := gitvm.Plan(func(p string) (string, error) { return g.File(ctx, head, p) }, source.Root, in.File, ns, name, in.Action)
	if err != nil {
		return kube.E(409, err.Error())
	}
	// Re-read immediately before approval, after repository I/O. Never issue a
	// Kubernetes delete alongside a Git commit.
	a = &adminReview{q: *q}
	if err = a.read(ctx); err != nil {
		return err
	}
	if err = gitEligible(a, in.Action); err != nil {
		return err
	}
	if fluxOwner(a.q.vm.Labels) != owner {
		return kube.E(409, "Flux ownership changed.")
	}
	out := client.VMGitChange{Repository: g.Repo, Branch: g.Branch, Root: source.Root, Base: head, Path: change.Path, Before: change.Before, After: change.After, Disks: []string{}}
	if in.Action == "delete" {
		if err = a.storage(ctx); err != nil {
			return err
		}
		if len(a.report.OwnedDisks) > 0 {
			return kube.E(409, "Flux pruning can delete VM-owned storage. Review this change manually in Git.")
		}
		out.Disks = a.report.RetainedDisks
	}
	b, _ := json.Marshal([]any{uid, ns, name, owner, source, in.Action, in.File, out, a.report.ResourceVersion, a.report.InstanceUID, a.report.DeleteReview})
	digest := sha256.Sum256(b)
	out.Review = hex.EncodeToString(digest[:])
	if in.Review != "" || in.ConfirmName != "" {
		if in.Review != out.Review || in.ConfirmName != name {
			return kube.E(409, "The review changed or the name did not match. Review again.")
		}
		latest, e := fluxSource(ctx, c, owner, ns, name, in.Action, g)
		if e != nil || latest != source {
			return kube.E(409, "Flux changed. Review again.")
		}
		out.Commit, err = g.Commit(ctx, head, "Cluster Desk "+in.Action+" VM "+ns+"/"+name, change)
		if err != nil {
			return kube.E(502, err.Error())
		}
	}
	output(w, 200, out)
	return nil
}
