package app

import (
	"context"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const fluxLabel = "kustomize.toolkit.fluxcd.io/"

func pkiOwner(obj meta.Object) string {
	labels := obj.GetLabels()
	if labels[fluxLabel+"name"] != "" || labels[fluxLabel+"namespace"] != "" {
		return "Flux"
	}
	if labels["app.kubernetes.io/managed-by"] == "Helm" || obj.GetAnnotations()["meta.helm.sh/release-name"] != "" {
		return "Helm"
	}
	if refs := obj.GetOwnerReferences(); len(refs) > 0 {
		switch refs[0].Kind {
		case "Ingress", "Gateway", "HTTPRoute":
			return refs[0].Kind
		}
		return "Controller"
	}
	if externallyManaged(meta.ObjectMeta{Labels: labels, Annotations: obj.GetAnnotations(), ManagedFields: obj.GetManagedFields(), DeletionTimestamp: obj.GetDeletionTimestamp()}) {
		return "External"
	}
	return "Direct"
}

var pkiPathSegment = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]*$`)

// Link only to a known browser host and directory. Never forward credentials,
// query strings or a guessed filename from a reconciled Kubernetes object.
func pkiRepoLink(raw, branch, dir string) string {
	repo, err := url.Parse(raw)
	if err != nil || repo.Host != "github.com" || repo.RawQuery != "" || repo.Fragment != "" {
		return ""
	}
	if repo.Scheme == "ssh" {
		if repo.User == nil || repo.User.String() != "git" {
			return ""
		}
	} else if repo.Scheme != "https" || repo.User != nil {
		return ""
	}
	name := strings.TrimSuffix(strings.Trim(repo.Path, "/"), ".git")
	if strings.Count(name, "/") != 1 {
		return ""
	}
	parts := strings.Split(name, "/")
	if branch != "" {
		parts = append(parts, "tree", branch)
		if dir != "" && dir != "." && dir != "./" {
			parts = append(parts, strings.Split(strings.Trim(strings.TrimPrefix(dir, "./"), "/"), "/")...)
		}
	}
	for _, p := range parts {
		if !pkiPathSegment.MatchString(p) {
			return ""
		}
	}
	return "https://github.com/" + path.Join(parts...)
}

func (s *Server) pkiSourceAccess(r *http.Request) func(string) bool {
	return func(ns string) bool {
		if !s.Modules.Enabled("gitops") {
			return false
		}
		_, err := s.operationsAccess(r, ns)
		return err == nil
	}
}
func pkiSource(ctx context.Context, c *kube.Clients, obj meta.Object, allowed func(string) bool) (owner, source, link, revision string) {
	return fluxSourceForObject(ctx, c, obj, allowed, "cert-manager.io", pkiObjectKind(obj))
}

func fluxSourceForObject(ctx context.Context, c *kube.Clients, obj meta.Object, allowed func(string) bool, group, resourceKind string) (owner, source, link, revision string) {
	owner = pkiOwner(obj)
	if owner == "Direct" {
		return
	}
	source = owner + " · Review the owning configuration in its source."
	if refs := obj.GetOwnerReferences(); len(refs) > 0 {
		source = refs[0].Kind + " " + refs[0].Name + " · Change the parent resource."
		return
	}
	if owner != "Flux" {
		return
	}
	ns, name := obj.GetLabels()[fluxLabel+"namespace"], obj.GetLabels()[fluxLabel+"name"]
	if !kube.Label(ns) || !kube.Name(name) || !allowed(ns) {
		return
	}
	source = "Flux Kustomization " + ns + "/" + name + " · Confirm the source file in Git."
	api, err := c.Dynamic()
	if err != nil {
		return
	}
	kind, _ := deliveryKindFor("Kustomization")
	k, err := api.Resource(kind.resource).Namespace(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil || !kind.hasIdentity(k, ns, name) {
		return
	}
	if _, remote, _ := u.NestedFieldNoCopy(k.Object, "spec", "kubeConfig"); remote {
		return
	}
	entries, _, _ := u.NestedSlice(k.Object, "status", "inventory", "entries")
	found := false
	for _, entry := range entries {
		m, _ := entry.(map[string]any)
		id := field(m, "id")
		prefix := obj.GetNamespace() + "_" + obj.GetName() + "_" + group + "_"
		if id == prefix+resourceKind {
			found = true
			break
		}
	}
	if !found {
		return
	}
	revision = deliveryRevisionValue(k.Object, "status", "lastAppliedRevision")
	if certString(k.Object, "spec", "sourceRef", "kind") != "GitRepository" {
		return
	}
	gitNS := certString(k.Object, "spec", "sourceRef", "namespace")
	if gitNS == "" {
		gitNS = ns
	}
	gitName := certString(k.Object, "spec", "sourceRef", "name")
	if !kube.Label(gitNS) || !kube.Name(gitName) || !allowed(gitNS) {
		return
	}
	kind, _ = deliveryKindFor("GitRepository")
	git, err := api.Resource(kind.resource).Namespace(gitNS).Get(ctx, gitName, meta.GetOptions{})
	if err != nil || !kind.hasIdentity(git, gitNS, gitName) {
		return
	}
	link = pkiRepoLink(certString(git.Object, "spec", "url"), certString(git.Object, "spec", "ref", "branch"), certString(k.Object, "spec", "path"))
	return
}

func pkiObjectKind(obj meta.Object) string {
	switch v := obj.(type) {
	case *cm.Certificate:
		return "Certificate"
	case *cm.Issuer:
		return "Issuer"
	case *cm.ClusterIssuer:
		return "ClusterIssuer"
	case *u.Unstructured:
		return v.GetKind()
	}
	return ""
}
