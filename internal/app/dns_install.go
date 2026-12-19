package app

import (
	"context"
	"encoding/json"
	"fmt"
	appsAPI "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/types"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var dnsCRDs = schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}

func (p *dnsSetupPlan) install(ctx context.Context, c *kube.Clients, d dnsRegistry, pkg *externaldns.Package) error {
	api, e := c.Dynamic()
	if e != nil {
		return e
	}
	crds := api.Resource(dnsCRDs)
	crd, e := crds.Get(ctx, pkg.CRD.GetName(), meta.GetOptions{})
	create := coreMissing(e)
	p.result.Summary = "Install ExternalDNS " + pkg.Template.Metadata.Version + " and reuse the existing DNSEndpoint API."
	if create {
		if e := dnsPermissions(ctx, c, auth.ResourceAttributes{Verb: "create", Group: dnsCRDs.Group, Resource: dnsCRDs.Resource}); e != nil {
			return e
		}
		p.result.Summary = "Install ExternalDNS " + pkg.Template.Metadata.Version + " and the shared DNSEndpoint custom resource definition."
	} else if e != nil || crd.GetUID() == "" || crd.GetDeletionTimestamp() != nil || !externalDiscovery(ctx, c) {
		return kube.E(409, "Verify access to the namespaced DNSEndpoint API and its status subresource.")
	} else {
		p.proof = append(p.proof, string(crd.GetUID()), crd.GetResourceVersion())
	}
	p.result.Warning = "This registers the signed application in kube-system. Controllers and provider credentials are created only when you connect a profile. No records will be published."
	p.result.Message = "ExternalDNS installed. Connect a provider to start managing records."
	p.apply = func() error {
		if create {
			if _, err := crds.Create(ctx, pkg.CRD.DeepCopy(), meta.CreateOptions{}); err != nil {
				return kube.E(409, "Could not create the DNSEndpoint definition. Check cluster permissions and refresh.")
			}
		}
		d.cm.Data["package"] = pkg.Digest
		return d.save(ctx, c)
	}
	return nil
}

func (p *dnsSetupPlan) connect(ctx context.Context, c *kube.Clients, d dnsRegistry, all []DNSBinding, pkg *externaldns.Package, in client.DNSSetupInput) error {
	owner := profileOwner(string(d.cm.UID), in.Id)
	b, e := dnsProfile(in, p.result.Choices, owner)
	if e != nil {
		return e
	}
	if _, e = joinDNS(all, []DNSBinding{b}); e != nil {
		return e
	}
	if !externalDiscovery(ctx, c) {
		return kube.E(409, "Wait for the DNSEndpoint API and its status subresource, then retry.")
	}
	ns := b.Namespaces[0]
	api, e := c.CoreV1()
	if e != nil {
		return e
	}
	if _, e = api.Namespaces().Get(ctx, ns, meta.GetOptions{}); !coreMissing(e) {
		return kube.E(409, "The profile namespace already exists or cannot be checked. Verify the owner before continuing.")
	}
	apps, e := c.AppsV1()
	if e != nil {
		return e
	}
	list, e := apps.Deployments("").List(ctx, meta.ListOptions{Limit: 100, LabelSelector: "app.kubernetes.io/name=external-dns"})
	if e != nil || list.Continue != "" {
		return kube.E(409, "Cannot verify all ExternalDNS controllers. Check deployment list access.")
	}
	for _, item := range list.Items {
		ref := item.Namespace + "/" + item.Name
		if !slices.ContainsFunc(all, func(v DNSBinding) bool { return v.Controller == ref }) {
			return kube.E(409, "An ExternalDNS controller is outside the enrolled inventory. Verify its scope before adding a writer.")
		}
	}
	for _, v := range all {
		if v.Kind != "external" {
			continue
		}
		peer := readExternalController(ctx, c, v.Controller)
		if !peer.ready || peer.problem != "" || slices.Contains(peer.sources, "crd") && peer.watches(ns, externalLabels(b)) {
			return kube.E(409, "A controller is unavailable or could also select this profile. Check the existing destinations.")
		}
		p.proof = append(p.proof, peer.revision)
	}
	objects, e := pkg.RenderWithConsole(in.Provider, ns, in.Zone, owner, in.Host, in.Target, in.ConsoleId)
	if e != nil {
		return kube.E(409, "Unsupported provider package.")
	}
	m := dnsManaged{Profile: client.DNSManagedProfile{AuthMethod: in.AuthMethod, ConsoleId: in.ConsoleId, SecretName: in.SecretName, SecretNamespace: in.SecretNamespace, Id: b.ID, Zone: b.Zone, Provider: in.Provider, Host: in.Host, Flux: in.Flux}, Account: in.Account, Target: in.Target, Active: "provider", UIDs: map[string]types.UID{}}
	if in.Flux != "" {
		return p.dnsGit(ctx, c, d, b, m, objects, in)
	}
	grants := []auth.ResourceAttributes{
		{Verb: "create", Resource: "namespaces"},
		{Verb: "create", Namespace: ns, Resource: "secrets"},
	}
	for _, o := range objects {
		grants = append(grants, auth.ResourceAttributes{Group: o.GroupVersionKind().Group, Verb: "create", Namespace: ns, Resource: strings.ToLower(o.GetKind()) + "s"})
	}
	for _, verb := range []string{"list", "get", "create", "patch", "delete"} {
		grants = append(grants, auth.ResourceAttributes{Group: externalGVR.Group, Version: externalGVR.Version, Resource: externalGVR.Resource, Namespace: ns, Verb: verb})
	}
	if e := dnsPermissions(ctx, c, grants...); e != nil {
		return e
	}
	p.result.Summary = fmt.Sprintf("Connect %s to %s (%s) for %s A records in %s.", in.Id, in.Zone, in.Target, b.Audience, ns)
	p.result.Warning = "Creates an isolated namespace, credential Secret, service account, role, binding and controller. Only labelled DNSEndpoints in this new namespace are watched. No existing records are imported. Removing a source can leave A and TXT records."
	if b.AllowPublic {
		p.result.Warning = "Public answers can be seen on the internet. " + p.result.Warning
	}
	p.result.Message = "Profile saved. Check the controller in Destinations before creating your first record."
	p.apply = func() error {
		dyn, e := c.Dynamic()
		if e != nil {
			return e
		}
		// Create-only in a fresh namespace. Never replace or adopt a release.
		namespace, e := api.Namespaces().Create(ctx, &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: ns, Labels: map[string]string{"clusterdesk.local/dns-profile": owner, "pod-security.kubernetes.io/enforce": "restricted"}}}, meta.CreateOptions{})
		if e != nil || namespace.UID == "" {
			return kube.E(409, "Could not create the dedicated profile namespace. Refresh before retrying.")
		}
		blocked := func(part string) error {
			return kube.E(409, "Installation stopped at "+part+" in "+ns+". Check permissions and existing resources. No existing objects were replaced.")
		}
		m.UIDs["Namespace"] = namespace.UID
		for _, o := range objects {
			resource := strings.ToLower(o.GetKind()) + "s"
			target := dyn.Resource(o.GroupVersionKind().GroupVersion().WithResource(resource)).Namespace(ns)
			if o.GetKind() == "Deployment" {
				current, e := api.Namespaces().Get(ctx, ns, meta.GetOptions{})
				if e != nil || current.UID != namespace.UID || current.DeletionTimestamp != nil {
					return blocked("namespace verification")
				}
				entries, e := dyn.Resource(externalGVR).Namespace(ns).List(ctx, meta.ListOptions{Limit: 1})
				if e != nil || len(entries.Items) != 0 || entries.GetContinue() != "" {
					return blocked("empty source verification")
				}
				// Validate the final workload against admission before storing credentials.
				if _, e = target.Create(ctx, o, meta.CreateOptions{DryRun: []string{meta.DryRunAll}}); e != nil {
					return blocked("controller admission")
				}
				secret, e := api.Secrets(ns).Create(ctx, dnsCredential(in, "provider", owner), meta.CreateOptions{})
				if e != nil || secret.UID == "" {
					return blocked("credential storage")
				}
				m.UIDs["provider"] = secret.UID
			}
			created, e := target.Create(ctx, o, meta.CreateOptions{})
			if e != nil || created.GetUID() == "" {
				return blocked(o.GetKind())
			}
			m.UIDs[o.GetKind()] = created.GetUID()
			if o.GetKind() == "Deployment" {
				var dep appsAPI.Deployment
				raw, _ := json.Marshal(created)
				if json.Unmarshal(raw, &dep) != nil {
					return blocked("controller verification")
				}
				m.SpecHash = dnsSpec(&dep)
			}
		}
		d.added = append(d.added, b)
		d.remember(m)
		return d.save(ctx, c)
	}
	return nil
}
