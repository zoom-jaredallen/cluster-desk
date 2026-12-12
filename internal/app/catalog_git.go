package app

import (
	"context"
	"crypto/hmac"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const catalogGitRoute = "POST /api/v1/catalog/cert-manager/git-change"

func (s *Server) canCatalogGit(r *http.Request) bool {
	return s.gitAdmin(r) && s.Modules != nil && s.Modules.Enabled("certificates") && s.Sessions.Token(r) == ""
}

func (s *Server) catalogGit(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.canCatalogGit(r) {
		return kube.E(403, "Cert-manager Git changes require a cluster administrator and an enabled Certificates module.")
	}
	info, g := gitConfig()
	if !info.Enabled || !info.Configured {
		return kube.E(409, "Configure the sealed GitHub token in Settings and wait for Flux to mount it.")
	}
	return s.reviewCatalogGit(w, r, h, g)
}

type catalogGitTarget struct {
	Source                                                gitSource
	Owner, ReleaseUID, ReleaseVersion, OCIUID, OCIVersion string
}

func catalogGitOwner(ctx context.Context, c *kube.Clients, g gitvm.Git) (catalogGitTarget, error) {
	var t catalogGitTarget
	d, err := c.Dynamic()
	if err != nil {
		return t, err
	}
	inventory := map[string]string{}
	for _, kind := range []string{"HelmRelease", "OCIRepository"} {
		o, e := driftRead(ctx, d, kind, "flux-system", "cert-manager", "")
		if e != nil {
			return t, e
		}
		spec, ok := o.Object["spec"].(map[string]any)
		if !ok || spec["kubeConfig"] != nil {
			return t, kube.E(409, "Review remote or unknown controller destinations in Git.")
		}
		owner := fluxOwner(o.GetLabels())
		const reconcile = "kustomize.toolkit.fluxcd.io/reconcile"
		if owner == "" || t.Owner != "" && t.Owner != owner || !gitReady(o) || o.GetLabels()[reconcile] == "disabled" || o.GetAnnotations()[reconcile] == "disabled" {
			return t, kube.E(409, "Both cert-manager objects must be ready under the same Flux Kustomization.")
		}
		t.Owner = owner
		if kind == "HelmRelease" {
			t.ReleaseUID = string(o.GetUID())
			t.ReleaseVersion = o.GetResourceVersion()
		} else {
			t.OCIUID = string(o.GetUID())
			t.OCIVersion = o.GetResourceVersion()
		}
		gvr := driftResources[kind]
		inventory["flux-system_cert-manager_"+gvr.Group+"_"+kind] = gvr.Version
	}
	t.Source, err = fluxSourceFor(ctx, c, t.Owner, false, g, inventory)
	return t, err
}

func (s *Server) reviewCatalogGit(w http.ResponseWriter, r *http.Request, h *http.Client, g gitvm.Git) error {
	var in client.CatalogGitRequest
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.Action != "upgrade" && in.Action != "rollback" {
		return kube.E(400, "Choose upgrade or rollback for cert-manager.")
	}
	commit := in.Review != "" || in.ConfirmName != ""
	if a, ok := w.(*activityWriter); ok {
		a.operation = in.Action
		a.action = "review"
		if commit {
			a.action = "commit"
		}
	}
	stale := kube.E(409, "The review expired, the confirmation did not match or the source changed. Review the current plan again.")
	ctx := r.Context()
	clients := kube.NewClients(s.Cluster.Base, h)
	target, err := catalogGitOwner(ctx, clients, g)
	if err != nil {
		return err
	}
	head, err := g.Head(ctx)
	if err != nil {
		return kube.E(502, err.Error())
	}
	if head != target.Source.Revision {
		return kube.E(409, "Wait for Flux to apply the current branch head before reviewing.")
	}
	root := target.Source.Root
	k, err := g.File(ctx, head, path.Join(root, "kustomization.yaml"))
	if err != nil || !gitvm.DirectControllerFile(k) {
		return kube.E(409, "Use a dedicated Kustomization referencing only cert-manager.yaml or review the patches manually.")
	}
	file := path.Join(root, "cert-manager.yaml")
	content, err := g.File(ctx, head, file)
	if err != nil {
		return kube.E(409, "Cannot read the curated cert-manager.yaml at this revision.")
	}
	// Re-run discovery, the six dependency checks and exact value/owner
	// checks after Git reads. Bind both live identities across that interval.
	plan, err := catalog.Preview(ctx, h, s.Cluster.Base, "cert-manager")
	if err != nil {
		return err
	}
	if plan.Change != in.Action || plan.Manifest == "" || plan.State != "ready" || plan.Owner != "Flux HelmRelease flux-system/cert-manager" {
		return kube.E(409, "The requested change is unavailable. Refresh controller readiness and dependencies.")
	}
	next, before, after, err := catalog.GitPins(content, in.Action)
	if err != nil {
		return kube.E(409, err.Error())
	}
	ns, name, _ := strings.Cut(target.Owner, "/")
	out := client.CatalogGitChange{Repository: g.Repo, Branch: g.Branch, Base: head, Path: file, Before: before, After: after, KustomizationNamespace: ns, KustomizationName: name}
	actor := s.principal(r)
	expiry := time.Now().Add(5 * time.Minute).Unix()
	if commit {
		raw, _, ok := strings.Cut(in.Review, ".")
		expiry, err = strconv.ParseInt(raw, 10, 64)
		if !ok || err != nil || expiry <= time.Now().Unix() || in.ConfirmName != "cert-manager" {
			return stale
		}
	}
	out.Review = strconv.FormatInt(expiry, 10) + "." + signReview([]any{catalogGitRoute, expiry, actor.actor, actor.role, s.Cluster.Base, in.Action, target, plan, out})
	if commit && !hmac.Equal([]byte(in.Review), []byte(out.Review)) {
		return stale
	}
	latest, err := catalogGitOwner(ctx, clients, g)
	if err != nil || latest != target {
		return stale
	}
	if commit {
		if expiry <= time.Now().Unix() {
			return stale
		}
		out.Commit, err = g.Commit(ctx, head, "Cluster Desk "+in.Action+" cert-manager", gitvm.Change{Path: file, Content: next})
		if err != nil {
			return kube.E(502, err.Error())
		}
	}
	output(w, 200, out)
	return nil
}
