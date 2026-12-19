package app

import (
	"context"
	"encoding/json"
	"os"
	"path"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var dnsSealed = schema.GroupVersionResource{Group: "bitnami.com", Version: "v1alpha1", Resource: "sealedsecrets"}

// Git owns the controller, RBAC and strictly scoped SealedSecrets. The host
// creates the dedicated namespace and continues to manage individual endpoints.
func (p *dnsSetupPlan) dnsGit(ctx context.Context, c *kube.Clients, d dnsRegistry, b DNSBinding, m dnsManaged, objects []*u.Unstructured, in client.DNSSetupInput) error {
	info, g := gitConfig()
	return p.planDNSGit(ctx, c, d, b, m, objects, in, info, g)
}

func (p *dnsSetupPlan) planDNSGit(ctx context.Context, c *kube.Clients, d dnsRegistry, b DNSBinding, m dnsManaged, objects []*u.Unstructured, in client.DNSSetupInput, info client.GitConnection, g gitvm.Git) error {
	ns := b.Namespaces[0]
	create, remove := in.Action == "connect", in.Action == "remove"
	deny := kube.E(409, "Check the connected Git repository, Sealed Secrets and Flux ownership. Wait for reconciliation before reviewing again.")
	if !info.Configured {
		return deny
	}
	required := map[string]string{}
	finishing := m.Profile.Phase == "removing"
	if finishing && !remove {
		return deny
	}
	if !create && !finishing {
		for _, o := range objects {
			gv := o.GroupVersionKind()
			required[ns+"_"+o.GetName()+"_"+gv.Group+"_"+gv.Kind] = gv.Version
		}
		required[ns+"_"+m.Active+"_bitnami.com_SealedSecret"] = "v1alpha1"
		if m.Profile.Previous != "" {
			required[ns+"_"+m.Profile.Previous+"_bitnami.com_SealedSecret"] = "v1alpha1"
		}
	}
	src, e := verifiedFluxSource(ctx, c, in.Flux, true, g, required)
	if e != nil {
		return e
	}
	if src.Root != path.Dir(info.Path) || !create && src.Identity != m.Source {
		return deny
	}
	head, e := g.Head(ctx)
	if e != nil || head != src.Revision {
		return deny
	}
	dyn, e := c.Dynamic()
	if e != nil {
		return e
	}
	if _, e := dyn.Resource(dnsCRDs).Get(ctx, "sealedsecrets.bitnami.com", meta.GetOptions{}); e != nil {
		return deny
	}
	if finishing {
		for _, o := range objects {
			if _, e := dyn.Resource(dnsObjectGVR(o)).Namespace(ns).Get(ctx, o.GetName(), meta.GetOptions{}); !coreMissing(e) {
				return deny
			}
		}
		md, e := c.Metadata()
		if e != nil {
			return deny
		}
		for _, name := range []string{m.Active, m.Profile.Previous} {
			if name == "" {
				continue
			}
			for _, gv := range []schema.GroupVersionResource{dnsSealed, core.SchemeGroupVersion.WithResource("secrets")} {
				if _, e := md.Resource(gv).Namespace(ns).Get(ctx, name, meta.GetOptions{}); !coreMissing(e) {
					return deny
				}
			}
		}
		p.proof = append(p.proof, src.Identity, head)
		p.result.Summary = "Flux removed the profile resources. Finish disconnecting " + b.ID + "."
		p.apply = func() error { d.forget(b.ID); return d.save(ctx, c) }
		return nil
	}
	if create {
		if e := dnsPermissions(ctx, c, auth.ResourceAttributes{Verb: "create", Resource: "namespaces"}); e != nil {
			return e
		}
		p.result.Summary = "Connect " + b.ID + " for " + b.Audience + " A records in " + b.Zone + ". Create a dedicated namespace."
		p.result.Warning = "Flux will deploy the controller, access rules and encrypted credentials. DNS records are managed separately in Cluster Desk."
		if b.AllowPublic {
			p.result.Warning = "Public answers can be seen on the internet. " + p.result.Warning
		}
	} else {
		for _, o := range objects {
			live, e := dyn.Resource(dnsObjectGVR(o)).Namespace(ns).Get(ctx, o.GetName(), meta.GetOptions{})
			if e != nil || fluxOwner(live.GetLabels()) != in.Flux || live.GetDeletionTimestamp() != nil || live.GetLabels()[dnsOwnerLabel] != b.Labels[dnsOwnerLabel] {
				return deny
			}
			p.proof = append(p.proof, string(live.GetUID()), live.GetResourceVersion())
		}
		for _, name := range []string{m.Active, m.Profile.Previous} {
			if name == "" {
				continue
			}
			live, e := dyn.Resource(dnsSealed).Namespace(ns).Get(ctx, name, meta.GetOptions{})
			if e != nil || live.GetDeletionTimestamp() != nil || fluxOwner(live.GetLabels()) != in.Flux {
				return deny
			}
			p.proof = append(p.proof, string(live.GetUID()), live.GetResourceVersion())
		}
		if in.Action == "retire" && !readExternalController(ctx, c, b.Controller).ready {
			return deny
		}
	}
	changes, old, e := gitvm.DNSFile(func(file string) (string, error) { return g.File(ctx, head, file) }, src.Root, ns, m.FileHash, remove)
	if e != nil {
		return deny
	}
	cert := os.Getenv("CLUSTERDESK_GIT_CERTIFICATE")
	p.proof = append(p.proof, src.Identity, head, g.Repo, g.Branch, src.Root, gitvm.DNSHash(cert))
	if !remove {
		var previous json.RawMessage
		sealed := map[string]json.RawMessage{}
		if !create {
			for _, doc := range strings.Split(old, "\n---\n") {
				var obj u.Unstructured
				if json.Unmarshal([]byte(doc), &obj) != nil {
					return deny
				}
				if obj.GetKind() == "SealedSecret" {
					sealed[obj.GetName()] = json.RawMessage(doc)
				}
			}
		}
		switch in.Action {
		case "rotate":
			m.Profile.Previous, m.Active = m.Active, "provider-"+d.cm.ResourceVersion
		case "rollback":
			m.Profile.Previous, m.Active = m.Active, m.Profile.Previous
		case "retire":
			m.Profile.Previous = ""
		}
		if create || in.Action == "rotate" {
			ciphertext, e := gitvm.SealDNS(cert, ns, m.Active, dnsCredential(in, m.Active, b.Labels[dnsOwnerLabel]).Data)
			if e != nil {
				return deny
			}
			sealed[m.Active] = ciphertext
		}
		if m.Profile.Previous != "" {
			previous = sealed[m.Profile.Previous]
			if len(previous) == 0 {
				return deny
			}
		}
		if len(sealed[m.Active]) == 0 {
			return deny
		}
		docs := []string{string(sealed[m.Active])}
		if previous != nil {
			docs = append(docs, string(previous))
		}
		for _, o := range objects {
			if o.GetKind() == "Deployment" {
				var deploy apps.Deployment
				if runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &deploy) != nil || !switchDNSCredential(&deploy, "provider", m.Active, in.Provider) {
					return deny
				}
				containers, e := runtime.DefaultUnstructuredConverter.ToUnstructured(&deploy.Spec.Template.Spec)
				if e != nil || u.SetNestedField(o.Object, containers["containers"], "spec", "template", "spec", "containers") != nil {
					return deny
				}
			}
			raw, e := o.MarshalJSON()
			if e != nil {
				return deny
			}
			docs = append(docs, string(raw))
		}
		changes[0].Content = strings.Join(docs, "\n---\n") + "\n"
		m.FileHash = gitvm.DNSHash(changes[0].Content)
	}
	p.result.Summary += " Commit " + changes[0].Path + " to " + info.Repository + " (" + info.Branch + ") via " + in.Flux + "."
	p.apply = func() error {
		if create {
			api, e := c.CoreV1()
			if e != nil {
				return e
			}
			namespace, e := api.Namespaces().Create(ctx, &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: ns, Labels: map[string]string{dnsOwnerLabel: b.Labels[dnsOwnerLabel], "pod-security.kubernetes.io/enforce": "restricted"}}}, meta.CreateOptions{})
			if e != nil || namespace.UID == "" {
				return deny
			}
			m.UIDs["Namespace"] = namespace.UID
			d.added = append(d.added, b)
		}
		commit, e := g.Commit(ctx, head, "ExternalDNS: "+in.Action+" "+b.ID, changes...)
		if e != nil {
			return kube.E(409, "Git did not confirm the commit. Check branch history and the reserved profile namespace.")
		}
		m.Source = src.Identity
		m.Profile.Commit = commit
		if remove {
			m.Profile.Phase = "removing"
		}
		d.remember(m)
		p.result.Message = "Committed " + commit + ". Wait for Flux to reconcile and verify the controller."
		if e := d.save(ctx, c); e != nil {
			return kube.E(409, "Git accepted commit "+commit+". Check the registry and reconcile this revision before retrying.")
		}
		return nil
	}
	return nil
}
