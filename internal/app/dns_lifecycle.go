package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

const dnsOwnerLabel = "clusterdesk.local/dns-profile"

// Keep the lifecycle inventory separate from destination configuration. Only
// explicit, installer-created entries can be changed or removed through setup.
type dnsManaged struct {
	PreviousSource                                      dnsCredentialSource
	Profile                                             client.DNSManagedProfile
	Account, Target, Active, SpecHash, FileHash, Source string
	UIDs                                                map[string]types.UID
}

func (d dnsRegistry) managed(b DNSBinding) (dnsManaged, bool) {
	var m dnsManaged
	if b.Kind != "external" || json.Unmarshal([]byte(d.cm.Data["managed."+b.ID]), &m) != nil {
		return m, false
	}
	ns := "cd-dns-" + b.ID
	_, known := dnsProviders[m.Profile.Provider]
	return m, known && m.Profile.Id == b.ID && m.Profile.Zone == b.Zone && m.UIDs["Namespace"] != "" && slices.Equal(b.Namespaces, []string{ns}) && b.Controller == ns+"/external-dns" && b.Labels[dnsOwnerLabel] == profileOwner(string(d.cm.UID), b.ID) && dnsSiteID.MatchString(m.Target) && kube.Label(m.Active)
}

func (d *dnsRegistry) remember(m dnsManaged) {
	raw, _ := json.Marshal(m)
	d.cm.Data["managed."+m.Profile.Id] = string(raw)
}
func (d *dnsRegistry) forget(id string) {
	delete(d.cm.Data, "managed."+id)
	d.added = slices.DeleteFunc(d.added, func(v DNSBinding) bool { return v.ID == id })
}
func dnsCredential(in client.DNSSetupInput, name, owner string) *core.Secret {
	immutable := true
	provider, ok := dnsProviders[in.Provider]
	if !ok {
		return nil
	}
	data := map[string][]byte{provider.secret: []byte(in.Secret)}
	if provider.access != "" {
		data[provider.access] = []byte(in.AccessKey)
	}
	return &core.Secret{ObjectMeta: meta.ObjectMeta{Name: name, Namespace: "cd-dns-" + in.Id, Labels: map[string]string{dnsOwnerLabel: owner}}, Immutable: &immutable, Data: data}
}
func dnsSpec(d *apps.Deployment) string {
	b, _ := json.Marshal(d.Spec.Template)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func dnsObjectGVR(o *u.Unstructured) schema.GroupVersionResource {
	return o.GroupVersionKind().GroupVersion().WithResource(strings.ToLower(o.GetKind()) + "s")
}
func (p *dnsSetupPlan) lifecycle(ctx context.Context, c *kube.Clients, d dnsRegistry, pkg *externaldns.Package, b DNSBinding, m dnsManaged, in client.DNSSetupInput) error {
	ns, owner := b.Namespaces[0], b.Labels[dnsOwnerLabel]
	changed := kube.E(409, "The profile resources or their owner changed. Refresh and check the dedicated namespace.")
	api, e := c.CoreV1()
	if e != nil {
		return e
	}
	n, e := api.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if e != nil || n.UID != m.UIDs["Namespace"] || n.Labels[dnsOwnerLabel] != owner || pkiOwner(n) != "Direct" {
		return changed
	}
	p.proof = append(p.proof, n.ResourceVersion)
	objects, e := pkg.RenderWithConsole(in.Provider, ns, b.Zone, owner, in.Host, m.Target, m.Profile.ConsoleId)
	if e != nil {
		return changed
	}
	switch in.Action {
	case "remove":
		dyn, e := c.Dynamic()
		if e != nil {
			return e
		}
		entries, e := dyn.Resource(externalGVR).Namespace(ns).List(ctx, meta.ListOptions{Limit: 1})
		if e != nil || len(entries.Items) != 0 || entries.GetContinue() != "" {
			return kube.E(409, "Remove the DNSEndpoint sources in this namespace before disconnecting the profile. Check for retained provider records.")
		}
		p.result.Summary = "Remove " + b.ID + " and its controller, access rules and stored credentials."
		p.result.Warning = "The namespace and shared API will remain. Check A and TXT records and revoke the provider keys separately."
		p.result.Message = "Provider profile removed."
	case "rotate":
		if m.Profile.Previous != "" {
			return kube.E(409, "Finish or roll back the pending rotation first.")
		}
		if _, e := dnsProfile(in, p.result.Choices, owner); e != nil {
			return e
		}
		p.result.Summary = "Roll out a new credential for " + b.ID + " on " + b.Zone + "."
		p.result.Warning = "Keep the old key active. Verify publishing with the new key before finishing rotation."
		p.result.Message = "Rotation started. Verify the controller and DNS changes before retiring the previous credential."
	case "retire", "rollback":
		if !kube.Label(m.Profile.Previous) || m.Profile.Previous == m.Active {
			return changed
		}
		p.result.Summary = "Remove the previous credential for " + b.ID + "."
		p.result.Warning = "After removal, revoke the previous credential at the provider."
		p.result.Message = "Previous credential removed."
		if in.Action == "rollback" {
			p.result.Summary = "Restore the previous credential for " + b.ID + "."
			p.result.Warning = "Verify the restored connection before finishing rotation."
			p.result.Message = "Rollback started. Finish rotation when the controller is ready."
		}
	default:
		return changed
	}
	m.changeSource(in)
	if m.Profile.Flux != "" {
		return p.dnsGit(ctx, c, d, b, m, objects, in)
	}
	metadata, e := c.Metadata()
	if e != nil {
		return e
	}
	dyn, e := c.Dynamic()
	if e != nil {
		return e
	}
	var deletes []func() error
	var permissions []auth.ResourceAttributes
	check := func(g schema.GroupVersionResource, key, name string, remove bool) error {
		current, e := metadata.Resource(g).Namespace(ns).Get(ctx, name, meta.GetOptions{})
		if coreMissing(e) && in.Action == "remove" {
			return nil
		}
		if e != nil || current.UID == "" || current.UID != m.UIDs[key] || current.ResourceVersion == "" || current.Labels[dnsOwnerLabel] != owner || pkiOwner(current) != "Direct" {
			return changed
		}
		p.proof = append(p.proof, string(current.UID), current.ResourceVersion)
		if remove {
			permissions = append(permissions, auth.ResourceAttributes{Verb: "delete", Namespace: ns, Group: g.Group, Resource: g.Resource, Name: name})
			deletes = append(deletes, func() error {
				return dyn.Resource(g).Namespace(ns).Delete(ctx, name, meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &current.UID, ResourceVersion: &current.ResourceVersion}})
			})
		}
		return nil
	}
	for _, o := range slices.Backward(objects) {
		if e := check(dnsObjectGVR(o), o.GetKind(), o.GetName(), in.Action == "remove"); e != nil {
			return e
		}
	}
	for _, name := range []string{m.Active, m.Profile.Previous} {
		if name != "" {
			if e := check(core.SchemeGroupVersion.WithResource("secrets"), name, name, in.Action == "remove" || in.Action == "retire" && name == m.Profile.Previous); e != nil {
				return e
			}
		}
	}
	var dep *apps.Deployment
	appsAPI, e := c.AppsV1()
	if e != nil {
		return e
	}
	deployments := appsAPI.Deployments(ns)
	if in.Action != "remove" {
		dep, e = deployments.Get(ctx, "external-dns", meta.GetOptions{})
		if e != nil || dep.UID != m.UIDs["Deployment"] || dnsSpec(dep) != m.SpecHash || pkiOwner(dep) != "Direct" {
			return changed
		}
		p.proof = append(p.proof, dep.ResourceVersion)
		if in.Action == "retire" && (dep.Generation != dep.Status.ObservedGeneration || dep.Status.AvailableReplicas != 1 || dep.Status.UpdatedReplicas != 1 || dep.Status.Replicas != 1 || dep.Status.ReadyReplicas != 1) {
			return kube.E(409, "Wait for the new controller to be ready before removing the previous credential.")
		}
	}
	if in.Action == "rotate" || in.Action == "rollback" {
		permissions = append(permissions, auth.ResourceAttributes{Verb: "update", Group: "apps", Namespace: ns, Resource: "deployments", Name: "external-dns"})
		if in.Action == "rotate" {
			permissions = append(permissions, auth.ResourceAttributes{Verb: "create", Namespace: ns, Resource: "secrets"})
		}
	}
	if e := dnsPermissions(ctx, c, permissions...); e != nil {
		return e
	}
	p.apply = func() error {
		for _, del := range deletes {
			if err := del(); err != nil {
				return kube.E(409, "Removal stopped. Refresh and check the remaining owned resources before retrying.")
			}
		}
		switch in.Action {
		case "remove":
			d.forget(b.ID)
			return d.save(ctx, c)
		case "retire":
			delete(m.UIDs, m.Profile.Previous)
			m.Profile.Previous = ""
		default:
			next := m.Profile.Previous
			if in.Action == "rotate" {
				next = "provider-" + d.cm.ResourceVersion
			}
			if !kube.Label(next) || !switchDNSCredential(dep, m.Active, next, in.Provider) {
				return changed
			}
			if _, e := deployments.Update(ctx, dep, meta.UpdateOptions{DryRun: []string{meta.DryRunAll}}); e != nil {
				return changed
			}
			if in.Action == "rotate" {
				secret, e := api.Secrets(ns).Create(ctx, dnsCredential(in, next, owner), meta.CreateOptions{})
				if e != nil || secret.UID == "" {
					return kube.E(409, "Could not create the new immutable credential. Check permissions and retry.")
				}
				m.UIDs[next] = secret.UID
			}
			updated, e := deployments.Update(ctx, dep, meta.UpdateOptions{})
			if e != nil {
				return kube.E(409, "Controller update was not confirmed. Inspect the new credential and deployment before retrying.")
			}
			m.SpecHash = dnsSpec(updated)
			m.Profile.Previous, m.Active = m.Active, next
		}
		d.remember(m)
		return d.save(ctx, c)
	}
	return nil
}

func switchDNSCredential(dep *apps.Deployment, from, to, provider string) bool {
	spec, ok := dnsProviders[provider]
	if !ok {
		return false
	}
	keys := map[string]bool{spec.secret: true}
	if spec.access != "" {
		keys[spec.access] = true
	}
	for _, container := range dep.Spec.Template.Spec.Containers {
		for _, env := range container.Env {
			if env.ValueFrom == nil || env.ValueFrom.SecretKeyRef == nil {
				continue
			}
			ref := env.ValueFrom.SecretKeyRef
			if ref.Name != from || env.Name != ref.Key || !keys[ref.Key] {
				return false
			}
			delete(keys, ref.Key)
			ref.Name = to
		}
	}
	return len(keys) == 0
}
