package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"reflect"
	"strings"

	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

var healthFields = []string{"livenessProbe", "readinessProbe", "startupProbe"}

// This migration is intentionally specific to the two pinned packages. Only
// probe fields may change. Preserve admission defaults and all other fields.
type probeSet []core.Container

func probesFor(pkg *externaldns.Package, b DNSBinding, m dnsManaged) (probeSet, error) {
	objects, e := pkg.RenderWithConsole(m.Profile.Provider, b.Namespaces[0], b.Zone, b.Labels[dnsOwnerLabel], m.Profile.Host, m.Target, m.Profile.ConsoleId)
	if e != nil {
		return nil, e
	}
	var dep apps.Deployment
	if e = runtime.DefaultUnstructuredConverter.FromUnstructured(objects[3].Object, &dep); e != nil {
		return nil, e
	}
	return dep.Spec.Template.Spec.Containers, nil
}

func (ps probeSet) apply(dep *apps.Deployment, live bool) bool {
	containers := dep.Spec.Template.Spec.Containers
	if len(containers) != len(ps) {
		return false
	}
	for i, src := range ps {
		dst := &containers[i]
		if dst.Image != src.Image || dst.Name != src.Name {
			return false
		}
		dst.StartupProbe = src.StartupProbe.DeepCopy()
		dst.ReadinessProbe = src.ReadinessProbe.DeepCopy()
		dst.LivenessProbe = src.LivenessProbe.DeepCopy()
		if live {
			for _, probe := range []*core.Probe{dst.StartupProbe, dst.ReadinessProbe, dst.LivenessProbe} {
				if probe != nil && probe.HTTPGet != nil && probe.HTTPGet.Scheme == "" {
					probe.HTTPGet.Scheme = core.URISchemeHTTP
				}
			}
		}
	}
	return true
}

func (ps probeSet) matches(dep *apps.Deployment) bool {
	copy := dep.DeepCopy()
	return ps.apply(copy, true) && reflect.DeepEqual(copy.Spec.Template.Spec.Containers, dep.Spec.Template.Spec.Containers)
}

// Change just the Deployment document. Ciphertexts, metadata, RBAC and the
// Kustomization stay byte-identical, including the active Secret reference.
func (ps probeSet) manifest(raw, ns string) (string, error) {
	docs := strings.Split(raw, "\n---\n")
	found := false
	for i, doc := range docs {
		var obj u.Unstructured
		if json.Unmarshal([]byte(doc), &obj) != nil || obj.GetNamespace() != ns {
			return "", versionConflict()
		}
		if obj.GetKind() != "Deployment" {
			continue
		}
		if found || obj.GetName() != "external-dns" {
			return "", versionConflict()
		}
		found = true
		containers, ok, e := u.NestedSlice(obj.Object, "spec", "template", "spec", "containers")
		if e != nil || !ok || len(containers) != len(ps) {
			return "", versionConflict()
		}
		for j, src := range ps {
			dst, ok := containers[j].(map[string]any)
			if !ok || dst["name"] != src.Name || dst["image"] != src.Image {
				return "", versionConflict()
			}
			fields, e := runtime.DefaultUnstructuredConverter.ToUnstructured(&src)
			if e != nil {
				return "", versionConflict()
			}
			for _, field := range healthFields {
				delete(dst, field)
				if value, ok := fields[field]; ok {
					dst[field] = value
				}
			}
		}
		if u.SetNestedSlice(obj.Object, containers, "spec", "template", "spec", "containers") != nil {
			return "", versionConflict()
		}
		out, e := obj.MarshalJSON()
		if e != nil {
			return "", versionConflict()
		}
		// MarshalJSON terminates a document with a newline. The file
		// writer also terminates the stream. Preserve both boundaries.
		suffix := doc[len(strings.TrimRight(doc, "\r\n")):]
		docs[i] = strings.TrimRight(string(out), "\r\n") + suffix
	}
	if !found {
		return "", versionConflict()
	}
	return strings.Join(docs, "\n---\n"), nil
}

func versionConflict() error {
	return kube.E(409, "Check profile ownership, the recorded controller configuration and the reconciled Git revision before changing versions.")
}

type dnsRollout struct {
	git      gitvm.Git
	head     string
	changes  []gitvm.Change
	patches  []func() error
	profiles []dnsManaged
}

func (p *dnsSetupPlan) versionProfiles(ctx context.Context, c *kube.Clients, d dnsRegistry, current, target, other *externaldns.Package) error {
	rollout := dnsRollout{}
	for _, b := range d.added {
		if b.Kind != "external" {
			continue
		}
		m, ok := d.managed(b)
		if !ok || m.Profile.Phase != "" || m.Profile.Previous != "" {
			return kube.E(409, "Finish credential rotation or profile removal before changing ExternalDNS versions. Check ownership of every profile.")
		}
		if len(target.Authentication) == 0 && (m.Profile.ConsoleId != "" || m.Profile.SecretName != "" || m.PreviousSource.Name != "") {
			return kube.E(409, "This version cannot manage the authentication for "+b.ID+". Change the credential source or disconnect the profile first.")
		}
		if _, supported := target.Template.Profile(m.Profile.Provider); !supported {
			return kube.E(409, fmt.Sprintf("ExternalDNS %s cannot run %s. Remove the %s profile before rolling back.", target.Template.Metadata.Version, m.Profile.Provider, b.ID))
		}
		if e := rollout.prepare(ctx, c, p, b, &m, current, target, other, d.cm.Data["pending"] != ""); e != nil {
			return e
		}
		rollout.profiles = append(rollout.profiles, m)
	}
	p.proof = append(p.proof, rollout.head)
	if len(rollout.patches)+len(rollout.changes) == 0 {
		if len(rollout.profiles) > 0 {
			p.result.Warning = "All controllers are ready. Confirm to record this version and unlock provider changes."
		}
		p.apply = func() error {
			for _, m := range rollout.profiles {
				d.remember(m)
			}
			return p.finishVersion(ctx, c, d, target)
		}
		return nil
	}
	p.result.Warning = fmt.Sprintf("Restart %d direct controllers and change %d Git profiles. DNS updates pause during each restart. Credentials and records stay in place. Return here to verify readiness and finish.", len(rollout.patches), len(rollout.changes))
	if rollout.head != "" {
		p.result.Warning += " Git source " + rollout.git.Repo + " @ " + rollout.git.Branch + "."
	}
	p.apply = func() error {
		// Reserve the registry revision before any external write. Keep original
		// fingerprints until all profiles are confirmed. A retry can recognize
		// either exact render even if a patch or commit response was lost.
		d.cm.Data["pending"] = target.Digest
		if e := d.save(ctx, c); e != nil {
			return e
		}
		interrupted := kube.E(409, "Version change pending. Refresh Marketplace and review again to resume or restore the installed version.")
		if len(rollout.changes) != 0 {
			if _, e := rollout.git.Commit(ctx, rollout.head, "ExternalDNS: change version to "+p.result.TargetVersion, rollout.changes...); e != nil {
				return interrupted
			}
		}
		for _, patch := range rollout.patches {
			if patch() != nil {
				return interrupted
			}
		}
		p.result.PendingVersion = p.result.TargetVersion
		p.result.Message = "Wait for the controllers, then review completion in Marketplace."
		return nil
	}
	return nil
}

func (r *dnsRollout) prepare(ctx context.Context, c *kube.Clients, p *dnsSetupPlan, b DNSBinding, m *dnsManaged, current, target, other *externaldns.Package, pending bool) error {
	ns, owner := b.Namespaces[0], b.Labels[dnsOwnerLabel]
	api, e := c.CoreV1()
	if e != nil {
		return e
	}
	n, e := api.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if e != nil || n.UID != m.UIDs["Namespace"] || n.Labels[dnsOwnerLabel] != owner || n.DeletionTimestamp != nil || pkiOwner(n) != "Direct" {
		return versionConflict()
	}
	p.proof = append(p.proof, string(n.UID), n.ResourceVersion)
	a, e := c.AppsV1()
	if e != nil {
		return e
	}
	dep, e := a.Deployments(ns).Get(ctx, "external-dns", meta.GetOptions{})
	if e != nil || dep.UID == "" || dep.ResourceVersion == "" || dep.Labels[dnsOwnerLabel] != owner || dep.DeletionTimestamp != nil || dep.Spec.Strategy.Type != apps.RecreateDeploymentStrategyType || !switchDNSCredential(dep, m.Active, m.Active, m.Profile.Provider) {
		return versionConflict()
	}
	p.proof = append(p.proof, string(dep.UID), dep.ResourceVersion)
	original, e := probesFor(current, b, *m)
	if e != nil {
		return versionConflict()
	}
	alternate, e := probesFor(other, b, *m)
	if e != nil {
		return versionConflict()
	}
	desired := alternate
	if target.Digest == current.Digest {
		desired = original
	}
	if !original.matches(dep) && (!pending || !alternate.matches(dep)) {
		return versionConflict()
	}
	ready := dep.Status.ObservedGeneration == dep.Generation && dep.Status.AvailableReplicas == 1 && dep.Status.ReadyReplicas == 1 && dep.Status.UpdatedReplicas == 1 && dep.Status.Replicas == 1
	if !ready && (desired.matches(dep) || (!pending && target.Digest == externaldns.CurrentDigest)) {
		return kube.E(409, "Wait for "+b.ID+" to finish its rollout, then review again.")
	}
	objects, e := current.RenderWithConsole(m.Profile.Provider, ns, b.Zone, owner, m.Profile.Host, m.Target, m.Profile.ConsoleId)
	if e != nil {
		return versionConflict()
	}
	if m.Profile.Flux != "" {
		return r.gitProfile(ctx, c, p, b, m, objects, dep, original, alternate, desired, pending)
	}
	if m.Source != "" || m.FileHash != "" || dep.UID != m.UIDs["Deployment"] || pkiOwner(dep) != "Direct" {
		return versionConflict()
	}
	md, e := c.Metadata()
	if e != nil {
		return e
	}
	for _, obj := range objects[:3] {
		live, e := md.Resource(dnsObjectGVR(obj)).Namespace(ns).Get(ctx, obj.GetName(), meta.GetOptions{})
		if e != nil || live.UID == "" || live.UID != m.UIDs[obj.GetKind()] || live.Labels[dnsOwnerLabel] != owner || live.DeletionTimestamp != nil || pkiOwner(live) != "Direct" {
			return versionConflict()
		}
		p.proof = append(p.proof, string(live.UID), live.ResourceVersion)
	}
	key, e := md.Resource(core.SchemeGroupVersion.WithResource("secrets")).Namespace(ns).Get(ctx, m.Active, meta.GetOptions{})
	if e != nil || key.UID == "" || key.UID != m.UIDs[m.Active] || key.Labels[dnsOwnerLabel] != owner || key.DeletionTimestamp != nil || pkiOwner(key) != "Direct" {
		return versionConflict()
	}
	p.proof = append(p.proof, string(key.UID), key.ResourceVersion)
	before := dep.DeepCopy()
	if !original.apply(before, true) || dnsSpec(before) != m.SpecHash {
		return versionConflict()
	}
	if desired.matches(dep) {
		m.SpecHash = dnsSpec(dep)
		return nil
	}
	if e := dnsPermissions(ctx, c, auth.ResourceAttributes{Verb: "patch", Group: "apps", Resource: "deployments", Namespace: ns, Name: dep.Name}); e != nil {
		return e
	}
	patch, e := versionPatch(dep, desired)
	if e != nil {
		return e
	}
	r.patches = append(r.patches, func() error {
		_, e := a.Deployments(ns).Patch(ctx, dep.Name, types.JSONPatchType, patch, meta.PatchOptions{})
		return e
	})
	return nil
}

func versionPatch(dep *apps.Deployment, desired probeSet) ([]byte, error) {
	ops := []map[string]any{{"op": "test", "path": "/metadata/uid", "value": dep.UID}, {"op": "test", "path": "/metadata/resourceVersion", "value": dep.ResourceVersion}}
	for i, container := range desired {
		fields, e := runtime.DefaultUnstructuredConverter.ToUnstructured(&container)
		if e != nil {
			return nil, e
		}
		for _, field := range healthFields {
			op := map[string]any{"path": fmt.Sprintf("/spec/template/spec/containers/%d/%s", i, field)}
			if v, ok := fields[field]; ok {
				op["op"] = "add"
				op["value"] = v
			} else {
				op["op"] = "remove"
			}
			ops = append(ops, op)
		}
	}
	return json.Marshal(ops)
}

func (r *dnsRollout) gitProfile(ctx context.Context, c *kube.Clients, p *dnsSetupPlan, b DNSBinding, m *dnsManaged, objects []*u.Unstructured, dep *apps.Deployment, original, alternate, desired probeSet, pending bool) error {
	ns, flux := b.Namespaces[0], m.Profile.Flux
	info, g := gitConfig()
	if !info.Configured || m.FileHash == "" || m.Source == "" || fluxOwner(dep.Labels) != flux {
		return versionConflict()
	}
	required := map[string]string{ns + "_" + m.Active + "_bitnami.com_SealedSecret": "v1alpha1"}
	dyn, e := c.Dynamic()
	if e != nil {
		return e
	}
	for _, o := range objects {
		gv := o.GroupVersionKind()
		required[ns+"_"+o.GetName()+"_"+gv.Group+"_"+gv.Kind] = gv.Version
		if gv.Kind == "Deployment" {
			continue
		}
		live, e := dyn.Resource(dnsObjectGVR(o)).Namespace(ns).Get(ctx, o.GetName(), meta.GetOptions{})
		if e != nil || live.GetUID() == "" || live.GetDeletionTimestamp() != nil || fluxOwner(live.GetLabels()) != flux || live.GetLabels()[dnsOwnerLabel] != b.Labels[dnsOwnerLabel] {
			return versionConflict()
		}
		p.proof = append(p.proof, string(live.GetUID()), live.GetResourceVersion())
	}
	md, e := c.Metadata()
	if e != nil {
		return e
	}
	sealed, e := md.Resource(dnsSealed).Namespace(ns).Get(ctx, m.Active, meta.GetOptions{})
	if e != nil || sealed.UID == "" || sealed.DeletionTimestamp != nil || fluxOwner(sealed.Labels) != flux {
		return versionConflict()
	}
	secret, e := md.Resource(core.SchemeGroupVersion.WithResource("secrets")).Namespace(ns).Get(ctx, m.Active, meta.GetOptions{})
	if e != nil || secret.DeletionTimestamp != nil || len(secret.OwnerReferences) != 1 || secret.OwnerReferences[0].UID != sealed.UID {
		return versionConflict()
	}
	p.proof = append(p.proof, string(sealed.UID), sealed.ResourceVersion, string(secret.UID), secret.ResourceVersion)
	src, e := verifiedFluxSource(ctx, c, flux, true, g, required)
	if e != nil {
		return e
	}
	if src.Root != path.Dir(info.Path) || src.Identity != m.Source {
		return versionConflict()
	}
	if r.head == "" {
		head, e := g.Head(ctx)
		if e != nil || head != src.Revision {
			return versionConflict()
		}
		r.git, r.head = g, head
	}
	if r.head != src.Revision || g.Repo != r.git.Repo || g.Branch != r.git.Branch {
		return versionConflict()
	}
	p.proof = append(p.proof, src.Identity, src.Root, g.Repo, g.Branch)
	file := path.Join(src.Root, ns+".yaml")
	raw, e := g.File(ctx, r.head, file)
	if e != nil {
		return versionConflict()
	}
	originalRaw, e := original.manifest(raw, ns)
	if e != nil || gitvm.DNSHash(originalRaw) != m.FileHash || (!pending && raw != originalRaw) {
		return versionConflict()
	}
	// Reconstruct the exact raw file represented by the live Deployment. A
	// reconciled revision alone does not prove Flux applied the intended probes.
	persisted := originalRaw
	if !original.matches(dep) {
		persisted, e = alternate.manifest(raw, ns)
		if e != nil {
			return versionConflict()
		}
	}
	if raw != persisted {
		return versionConflict()
	}
	changes, _, e := gitvm.DNSFile(func(name string) (string, error) {
		if name == file {
			return raw, nil
		}
		return g.File(ctx, r.head, name)
	}, src.Root, ns, gitvm.DNSHash(raw), false)
	if e != nil || len(changes) != 1 || changes[0].Path != file {
		return versionConflict()
	}
	next, e := desired.manifest(raw, ns)
	if e != nil {
		return e
	}
	if raw == next {
		m.FileHash, m.Profile.Commit = gitvm.DNSHash(next), r.head
		return nil
	}
	changes[0].Content = next
	r.changes = append(r.changes, changes[0])
	return nil
}
