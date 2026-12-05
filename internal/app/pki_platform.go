package app

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func (s *Server) registerPKIPlatform(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET /api/v1/pki/installation", false, s.pkiInstallation)
	route("POST /api/v1/pki/installation/review", true, s.pkiPlatformReview)
}

type platformAPI struct {
	group, version, plural, kind string
	namespaced                   bool
}

var (
	platformBundle  = platformAPI{"trust.cert-manager.io", "v1alpha1", "bundles", "Bundle", false}
	platformRule    = platformAPI{"monitoring.coreos.com", "v1", "prometheusrules", "PrometheusRule", true}
	platformVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+([-+][a-zA-Z0-9.-]{1,40})?$`)
)

func (a platformAPI) resource() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: a.group, Version: a.version, Resource: a.plural}
}
func (a platformAPI) check(ctx context.Context, c *kube.Clients, verb string) error {
	d, err := c.Discover(ctx, a.resource().GroupVersion())
	if err != nil {
		return err
	}
	for _, r := range d.APIResources {
		if r.Name != a.plural {
			continue
		}
		if r.Kind != a.kind || r.Namespaced != a.namespaced || !slices.Contains(r.Verbs, verb) {
			return kube.E(422, "Unsupported resource scope, kind or verb.")
		}
		return nil
	}
	return kube.E(404, "Resource API missing.")
}
func platformState(err error) string { state, _ := certReadState(err, false); return state }

func (s *Server) pkiInstallation(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if !s.sharedObservability(r) {
		return kube.E(403, "Installation checks require cluster-wide administration.")
	}
	ns := pkiNamespace()
	if !kube.Label(ns) {
		return kube.E(503, "Configure the controller namespace.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	c := kube.NewClients(s.Cluster.Base, h)
	report := client.PKIPlatform{Namespace: ns, Checks: []client.PKIRecord{}, Resources: []client.PKIRecord{}}
	for _, a := range []platformAPI{
		{"helm.toolkit.fluxcd.io", "v2", "helmreleases", "HelmRelease", true},
		{"admissionregistration.k8s.io", "v1", "validatingwebhookconfigurations", "ValidatingWebhookConfiguration", false},
		{"admissionregistration.k8s.io", "v1", "mutatingwebhookconfigurations", "MutatingWebhookConfiguration", false},
		platformBundle, {"policy.cert-manager.io", "v1alpha1", "certificaterequestpolicies", "CertificateRequestPolicy", false},
		platformRule, {"monitoring.coreos.com", "v1", "alertmanagers", "Alertmanager", true},
	} {
		if a.group == "helm.toolkit.fluxcd.io" && !s.Modules.Enabled("gitops") {
			continue
		}
		report.Checks = append(report.Checks, platformInventory(ctx, c, a, &report))
	}
	dyn, err := c.Dynamic()
	if err != nil {
		return err
	}
	crds := dyn.Resource(schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"})
	for _, name := range []string{"certificates.cert-manager.io", "issuers.cert-manager.io", "clusterissuers.cert-manager.io", "certificaterequests.cert-manager.io", "orders.acme.cert-manager.io", "challenges.acme.cert-manager.io"} {
		row := client.PKIRecord{Kind: "CRD", Name: name}
		v, err := crds.Get(ctx, name, meta.GetOptions{})
		if err != nil {
			row.State = platformState(err)
		} else if v.GetName() != name || v.GetKind() != "CustomResourceDefinition" || v.GetUID() == "" {
			row.State = "unavailable"
		} else {
			row.State = "Check v1 and establishment"
			versions, _, _ := u.NestedSlice(v.Object, "spec", "versions")
			for _, entry := range versions {
				ver, _ := entry.(object)
				if ver["name"] == "v1" && ver["served"] == true && platformCondition(v, "Established") == "True" && v.GetDeletionTimestamp() == nil {
					row.State = "Established · v1 served"
				}
			}
			stored, _, _ := u.NestedStringSlice(v.Object, "status", "storedVersions")
			if !slices.Equal(stored, []string{"v1"}) {
				row.Detail = "Verify storage versions before changing CRDs."
			}
		}
		report.Checks = append(report.Checks, row)
	}
	output(w, 200, report)
	return nil
}

func platformCondition(v *u.Unstructured, kind string) string {
	conditions, _, _ := u.NestedSlice(v.Object, "status", "conditions")
	for _, entry := range conditions {
		c, _ := entry.(object)
		if c["type"] == kind {
			return field(c, "status")
		}
	}
	return ""
}

// A single bounded page per optional API keeps large or forbidden installations
// from obscuring core diagnostics. Only return references and selected signals.
func platformInventory(ctx context.Context, c *kube.Clients, a platformAPI, report *client.PKIPlatform) client.PKIRecord {
	gv := a.resource().GroupVersion().String()
	row := client.PKIRecord{Kind: "API", Name: a.kind, Detail: gv}
	if err := a.check(ctx, c, "list"); err != nil {
		row.State = platformState(err)
		return row
	}
	dyn, err := c.Dynamic()
	if err != nil {
		row.State = "unavailable"
		return row
	}
	list, err := dyn.Resource(a.resource()).List(ctx, meta.ListOptions{Limit: 100})
	if err != nil {
		row.State = platformState(err)
		return row
	}
	if list.GetAPIVersion() != gv || list.GetKind() != a.kind+"List" || list.Items == nil || len(list.Items) > 100 {
		row.State = "unavailable"
		return row
	}
	row.State = "available"
	if list.GetContinue() != "" {
		row.State = "partial"
	}
	count := 0
	lookups := 0
	for i := range list.Items {
		v := &list.Items[i]
		if v.GetKind() != a.kind || v.GetAPIVersion() != gv || !kube.Name(v.GetName()) || v.GetUID() == "" || v.GetResourceVersion() == "" || (a.namespaced && !kube.Label(v.GetNamespace())) || (!a.namespaced && v.GetNamespace() != "") {
			row.State = "partial"
			continue
		}
		item := pkiRow(a.kind, v, "Observed")
		item.Parent = ""
		switch a.kind {
		case "HelmRelease":
			if field(v.Object, "spec", "chart", "spec", "chart") != "cert-manager" && field(v.Object, "spec", "chartRef", "name") != "cert-manager" && field(v.Object, "spec", "releaseName") != "cert-manager" && v.GetName() != "cert-manager" {
				continue
			}
			item.State = "Possible release"
			if lookups < 4 && v.GetLabels()[fluxLabel+"name"] != "" {
				lookups++
				if source, ok := platformSource(ctx, c, v); ok {
					report.Sources = append(report.Sources, source)
				}
			}
			if version := field(v.Object, "spec", "chart", "spec", "version"); platformVersion.MatchString(version) {
				item.Detail = "Requested chart " + version
			}
		case "ValidatingWebhookConfiguration", "MutatingWebhookConfiguration":
			hooks, _, _ := u.NestedSlice(v.Object, "webhooks")
			for _, entry := range hooks {
				hook, _ := entry.(object)
				if field(hook, "clientConfig", "service", "namespace") != report.Namespace || !strings.HasSuffix(field(hook, "name"), ".cert-manager.io") {
					continue
				}
				service := field(hook, "clientConfig", "service", "name")
				if !kube.Label(service) {
					continue
				}
				item.Detail = report.Namespace + "/" + service
				item.State = "CA data missing"
				if field(hook, "clientConfig", "caBundle") != "" {
					item.State = "CA data present"
				}
				report.Resources = append(report.Resources, item)
				count++
			}
			continue
		case "Bundle":
			item.State = "Sync unknown"
			if status := platformCondition(v, "Synced"); status == "True" || status == "False" {
				item.State = "Reported Synced " + status
			}
		default:
			count++
			continue
		}
		count++
		report.Resources = append(report.Resources, item)
	}
	row.Detail = fmt.Sprintf("%s · %d observed", gv, count)
	return row
}

// Link only a reconciled local HelmRelease inventory entry to a matching
// Git artifact revision. A directory is evidence for review, never a file guess.
func platformSource(ctx context.Context, c *kube.Clients, release *u.Unstructured) (client.PKIPlatformSource, bool) {
	var none client.PKIPlatformSource
	ns, name := release.GetLabels()[fluxLabel+"namespace"], release.GetLabels()[fluxLabel+"name"]
	if !kube.Label(ns) || !kube.Name(name) || release.GetDeletionTimestamp() != nil {
		return none, false
	}
	if _, remote, _ := u.NestedFieldNoCopy(release.Object, "spec", "kubeConfig"); remote {
		return none, false
	}
	api, err := c.Dynamic()
	if err != nil {
		return none, false
	}
	read := func(kind, ns, name string) *u.Unstructured {
		if !kube.Label(ns) || !kube.Name(name) {
			return nil
		}
		k, _ := deliveryKindFor(kind)
		obj, err := api.Resource(k.resource).Namespace(ns).Get(ctx, name, meta.GetOptions{})
		if err != nil || !k.hasIdentity(obj, ns, name) || obj.GetDeletionTimestamp() != nil || platformCondition(obj, "Ready") != "True" {
			return nil
		}
		generation, _, _ := u.NestedInt64(obj.Object, "status", "observedGeneration")
		suspended, _, _ := u.NestedBool(obj.Object, "spec", "suspend")
		if generation != obj.GetGeneration() || suspended {
			return nil
		}
		return obj
	}
	k := read("Kustomization", ns, name)
	if k == nil {
		return none, false
	}
	if _, remote, _ := u.NestedFieldNoCopy(k.Object, "spec", "kubeConfig"); remote {
		return none, false
	}
	id := release.GetNamespace() + "_" + release.GetName() + "_helm.toolkit.fluxcd.io_HelmRelease"
	found := false
	for _, entry := range deliverySlice(k.Object, "status", "inventory", "entries") {
		m, _ := entry.(object)
		if field(m, "id") == id {
			found = true
			break
		}
	}
	if !found || field(k.Object, "spec", "sourceRef", "kind") != "GitRepository" {
		return none, false
	}
	gitNS := field(k.Object, "spec", "sourceRef", "namespace")
	if gitNS == "" {
		gitNS = ns
	}
	git := read("GitRepository", gitNS, field(k.Object, "spec", "sourceRef", "name"))
	if git == nil {
		return none, false
	}
	revision := deliveryRevisionValue(k.Object, "status", "lastAppliedRevision")
	if revision == "" || revision != deliveryRevisionValue(git.Object, "status", "artifact", "revision") {
		return none, false
	}
	ref, _, _ := u.NestedMap(git.Object, "spec", "ref")
	branch := field(ref, "branch")
	if branch == "" || len(ref) != 1 {
		return none, false
	}
	url := pkiRepoLink(field(git.Object, "spec", "url"), branch, field(k.Object, "spec", "path"))
	if url == "" || !strings.HasPrefix(url, "https://github.com/") {
		return none, false
	}
	source := client.PKIPlatformSource{UID: string(release.GetUID()), Url: url, Revision: revision}
	version := field(release.Object, "spec", "chart", "spec", "version")
	if field(release.Object, "spec", "chart", "spec", "chart") == "cert-manager" && platformVersion.MatchString(version) {
		source.ChartVersion = version
	}
	return source, true
}
