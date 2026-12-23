package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	kyaml "k8s.io/apimachinery/pkg/util/yaml"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
	requests "k8s.io/component-helpers/resource"
	"sigs.k8s.io/yaml"
)

func applicationDiscoveryFailure(err error) a.Evidence {
	status, _ := kube.SDKError(err).(*kube.Error)
	if apierrors.IsNotFound(err) || status != nil && status.Code == 404 {
		return a.Evidence{State: a.Missing}
	}
	if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) || status != nil && (status.Code == 403 || status.Code == 401) {
		return a.Evidence{State: a.Denied}
	}
	return a.Evidence{State: a.Unknown}
}

func assessApplication(ctx context.Context, k *kube.Clients, in client.ApplicationIntent, pkg catalog.VerifiedApplication, p a.Profile, grant applicationApproval, raw []byte, prepared *preparedApplication) client.ApplicationAssessment {
	if !grant.permitsAttachments(in, p) {
		return emptyAssessment("blocked", "attachments", "Ask the namespace administrator to approve the required resources.")
	}
	intent := plannerIntent(in, grant, p)
	facts := map[string]a.Evidence{}
	policy := a.Policy{Allow: true, Namespace: grant.Namespace, Revision: a.Digest(grant), PackageDigest: a.Digest(pkg.Template)}
	for _, img := range pkg.Lock.Images {
		policy.RequiredImages = append(policy.RequiredImages, img.Ref)
	}
	sc := a.Scenario{Intent: intent, Policy: policy, Snapshot: a.Snapshot{NamespaceUID: grant.NamespaceUID, Reconciler: grant.Reconciler, Facts: facts, Rendered: pkg.Report.Effects}}
	// Preflight only the form using the declared effects. Discard the digest
	// and all simulated decisions. A live result requires independent inspection.
	draft := a.Evaluate(pkg.Template, sc)
	for _, r := range draft.Reasons {
		if r.State == "input" || r.State == a.Incompatible {
			state := a.NeedsInput
			if draft.Status == a.Blocked {
				state = a.Blocked
			}
			return emptyAssessment(string(state), r.Check, r.Remedy)
		}
	}
	scheduled := len(p.Health.Workloads) == 1 && p.Health.Workloads[0].Kind == "CronJob" && len(p.Networking.Endpoints) == 0 && grant.Reconciler == "k3s"
	paired := grant.Reconciler == "k3s" && privateMQTTPort(p) != 0
	serving := len(p.Health.Workloads) == 1 && slices.Contains([]string{"Deployment", "StatefulSet"}, p.Health.Workloads[0].Kind) && (len(p.Networking.Endpoints) == 1 || paired)
	if len(p.Dependencies) > 0 || (!scheduled && !serving) || p.Health.Workloads[0].Count != 1 {
		return emptyAssessment("unverified", "adapter", "This profile needs additional runtime or attachment checks.")
	}
	for _, f := range p.Configuration.Inputs {
		switch f.Type {
		case "existingFilesystemClaim", "configMapRef":
			// Claims are resolved by UID below.
		case "boolean", "integer", "enum", "quantity":
			// Only typed, declared scalars with a separately approved exact
			// intent and render. Never reinterpret a binding as an override.
			if len(f.EditablePath()) == 0 || in.Answers[f.ID].Name != "" || in.Answers[f.ID].UID != "" {
				return emptyAssessment("blocked", "values", "Use the declared scalar setting.")
			}
		default:
			return emptyAssessment("unverified", "adapter", "This setting needs an approved binding adapter.")
		}
	}
	for _, e := range p.Networking.Endpoints {
		audience := intent.Audiences[e.ID]
		if audience == "" {
			audience = e.DefaultAudience
		}
		if audience != "cluster" {
			return emptyAssessment("unverified", "network", "Verify the audience and certificate with an approved route provider.")
		}
	}
	if a.Digest(intent) != grant.IntentDigest || len(raw) == 0 || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != grant.RenderDigest {
		return emptyAssessment("unverified", "render", "A reviewed render is required for these exact settings.")
	}
	if grant.Reconciler == "flux" && slices.Equal(pkg.Template.Spec.Compatibility.Reconcilers, []string{"flux"}) && pkg.Template.Spec.Distribution.ManifestDigest != "" {
		var filterErr error
		raw, filterErr = a.FluxInstallObjects(raw, pkg.Template.Spec.Distribution)
		if filterErr != nil {
			return emptyAssessment("blocked", "render", "Verify the chart hooks before installing.")
		}
	}
	if grant.Reconciler == "k3s" {
		var e error
		raw, e = a.PrivateInstallObjects(raw)
		if e != nil {
			return emptyAssessment("blocked", "render", "Verify the chart hooks before installing.")
		}
	}
	prepared.installObjects = raw
	templates := map[string]a.TemplateClaim{}
	pod, replicas, services, ok := workloadWithClaims(raw, templates)
	if !ok || !privateReplicaCount(p, intent, grant.Reconciler, pod, replicas) || len(services) != len(p.Networking.Endpoints) {
		return emptyAssessment("unverified", "workload", "Verify placement rules and replica count for this workload.")
	}
	if paired {
		for i, name := range services {
			if p.Networking.Endpoints[i].Service != name {
				return emptyAssessment("blocked", "network", "Check the client and discovery Service names.")
			}
		}
		if pod.Spec.ServiceAccountName != p.Permissions.ExistingServiceAccount || len(pod.Spec.Containers) != 1 || len(pod.Spec.InitContainers) != 0 {
			return emptyAssessment("blocked", "authentication", "Check the approved broker account and workload.")
		}
	} else if serving && p.Networking.Endpoints[0].ApplicationProtocol == "mqtt" {
		return emptyAssessment("blocked", "authentication", "Verify the broker discovery and login configuration.")
	}
	if serving && p.Networking.Endpoints[0].ApplicationProtocol == "tcp" && len(p.Credentials) > 0 && (pkg.Template.Metadata.ID != "valkey" || !authenticatedValkey(pod.Spec, grant.Attachments["acl"])) {
		return emptyAssessment("blocked", "authentication", "Verify the authenticated readiness probe.")
	}
	api, err := k.CoreV1()
	if err != nil {
		return emptyAssessment("unverified", "discovery", "Retry the Kubernetes connection.")
	}
	ns, err := api.Namespaces().Get(ctx, grant.Namespace, meta.GetOptions{})
	if err != nil {
		return emptyAssessment("unverified", "namespace", "Verify access to this namespace.")
	}
	if string(ns.UID) != grant.NamespaceUID || ns.Status.Phase != core.NamespaceActive || ns.DeletionTimestamp != nil {
		return emptyAssessment("blocked", "namespace", "Select an active approved namespace again.")
	}
	facts["scope"] = a.Evidence{State: a.Satisfied, Identity: grant.NamespaceUID}
	facts["images"] = a.Evidence{State: a.Satisfied, Identity: in.Package.Digest}
	if grant.Reconciler == "flux" {
		f := grant.Flux
		dist := pkg.Template.Spec.Distribution
		if f == nil || !kube.Name(f.Source) || !kube.Name(f.Account) || f.Account == "default" || f.AccountUID == "" || f.SourceUID == "" ||
			f.URL != strings.TrimSuffix(dist.Repository, "/")+"/"+dist.Name || !strings.HasPrefix(f.URL, "oci://") || f.Manifest == "" || f.Manifest != dist.ManifestDigest || f.Archive != dist.ArchiveDigest {
			return emptyAssessment("unverified", "flux", "Require an approved immutable OCI chart and a scoped installation account.")
		}
	}
	facts["compatibility"], facts["authorization"] = controllerEvidence(ctx, k, grant, in.Name)
	for id, b := range grant.Attachments {
		facts["binding/"+id+"/"+b.Name] = b.check(ctx, api, grant.Namespace)
	}
	var volumes []core.PersistentVolume
	var writable resource.Quantity
	writableClaims := 0
	seenClaims := map[string]bool{}
	for _, m := range p.Storage {
		// Profile validation guarantees identical claim constraints at every mount.
		if seenClaims[m.Input] {
			continue
		}
		seenClaims[m.Input] = true
		if m.ClaimTemplate != "" {
			rule := grant.TemplateClasses[m.Input]
			if !kube.Name(rule.Class) || grant.Reconciler != "k3s" {
				return emptyAssessment("blocked", "storage", "Approve the exact storage class for this StatefulSet.")
			}
			var name string
			for candidate, descriptor := range templates {
				if descriptor.Template == m.ClaimTemplate && descriptor.Class == rule.Class && descriptor.Size == m.MinimumCapacity {
					name = candidate
				}
			}
			if name == "" {
				return emptyAssessment("blocked", "storage", "Verify the chart's retained claim template.")
			}
			if _, err := api.PersistentVolumeClaims(grant.Namespace).Get(ctx, name, meta.GetOptions{}); err == nil || applicationDiscoveryFailure(err).State != a.Missing {
				return emptyAssessment("blocked", "storage", "Verify the chart will create a new volume without adopting existing data.")
			}
			class, err := rule.class(ctx, k)
			if err != nil || !rule.templateClass(class) {
				return emptyAssessment("unverified", "storage", "Verify the approved provisioner and storage class.")
			}
			if prepared.templates == nil {
				prepared.templates = map[string]observedDelayedClaim{}
			}
			prepared.templates[name] = observedDelayedClaim{rule, m}
			facts["template/"+name] = a.Evidence{State: a.Satisfied, Identity: a.Digest([]any{class.UID, class.ResourceVersion, templates[name]})}
			writableClaims++
			writable.Add(resource.MustParse(m.MinimumCapacity))
			continue
		}
		answer := in.Answers[m.Input]
		if answer.Name == "" || answer.UID == "" {
			return emptyAssessment("needsInput", "storage", "Choose an existing claim and its current identity.")
		}
		if grant.ClaimUIDs[m.Input] != answer.UID {
			return emptyAssessment("blocked", "claim-identity", "Reapprove the selected volume before proceeding.")
		}
		key := "binding/" + m.Input + "/" + answer.Name
		claim, e := api.PersistentVolumeClaims(grant.Namespace).Get(ctx, answer.Name, meta.GetOptions{})
		if e != nil {
			facts[key] = applicationDiscoveryFailure(e)
			continue
		}
		if delayed, ok := grant.Delayed[m.Input]; ok {
			if grant.Reconciler != "k3s" || !kube.Name(delayed.Class) || string(claim.UID) != answer.UID || claim.Name != answer.Name || claim.Namespace != grant.Namespace {
				return emptyAssessment("blocked", "claim-identity", "Check the approved pending claim and namespace.")
			}
			sc, err := delayed.class(ctx, k)
			if err != nil {
				return emptyAssessment("unverified", "storage", "Verify access to the selected storage class.")
			}
			if !delayed.allowed(claim, sc, m) {
				return emptyAssessment("blocked", "storage", "Review the pending claim and delayed storage class again.")
			}
			if prepared.delayed == nil {
				prepared.delayed = map[string]observedDelayedClaim{}
			}
			prepared.delayed[answer.Name] = observedDelayedClaim{delayed, m}
			facts[key] = a.Evidence{State: a.Satisfied, Identity: a.Digest([]any{claim.UID, claim.ResourceVersion, sc.UID, sc.ResourceVersion})}
			writableClaims++
			writable.Add(claim.Spec.Resources.Requests[core.ResourceStorage])
			continue
		}
		if string(claim.UID) != answer.UID || !acceptableClaim(claim, m) {
			facts[key] = a.Evidence{State: a.Incompatible}
			continue
		}
		volume, e := api.PersistentVolumes().Get(ctx, claim.Spec.VolumeName, meta.GetOptions{})
		if e != nil {
			facts[key] = applicationDiscoveryFailure(e)
			continue
		}
		if !validVolume(volume, claim) {
			facts[key] = a.Evidence{State: a.Incompatible}
			continue
		}
		facts[key] = a.Evidence{State: a.Satisfied, Identity: a.Digest([]any{claim.UID, claim.ResourceVersion, volume.UID, volume.ResourceVersion})}
		volumes = append(volumes, *volume)
		if !m.ReadOnly {
			writableClaims++
			writable.Add(claim.Status.Capacity[core.ResourceStorage])
		}
	}
	if len(prepared.templates) != len(templates) || len(templates) != len(grant.TemplateClasses) || len(prepared.delayed) != len(grant.Delayed) {
		return emptyAssessment("blocked", "storage", "Review the approved storage bindings.")
	}
	facts["quota"] = applicationQuotaEvidence(ctx, api, grant.Namespace, pod, replicas)
	claims := make(map[string]bool)
	for name := range prepared.templates {
		claims[name] = true
	}
	for _, m := range p.Storage {
		if name := in.Answers[m.Input].Name; name != "" {
			claims[name] = true
		}
	}
	facts["placement"] = applicationPlacementEvidence(ctx, api, grant.Namespace, claims, volumes, pod, replicas)
	availability := a.Evidence{State: a.Satisfied}
	for _, service := range services {
		_, err = api.Services(grant.Namespace).Get(ctx, service, meta.GetOptions{})
		if err == nil {
			availability.State = a.Incompatible
			break
		}
		if failure := applicationDiscoveryFailure(err); failure.State != a.Missing {
			availability = failure
			break
		}
	}
	if paired {
		facts["combined-exposure"] = availability
	}
	for _, e := range p.Networking.Endpoints {
		for _, o := range e.Options {
			if o.Audience != "cluster" || o.Route != "none" || o.ServiceType != "ClusterIP" {
				continue
			}
			prefix := "network/" + e.ID + "/" + o.ID + "/"
			facts[prefix+"authorization"] = facts["authorization"]
			facts[prefix+"ports-free"] = availability
			for _, k := range []string{"scope", "binding"} {
				facts[prefix+k] = a.Evidence{State: a.Satisfied}
			}
			for _, port := range e.Ports {
				facts[prefix+fmt.Sprintf("%s/%d", port.Transport, port.ServicePort)] = a.Evidence{State: a.Satisfied}
			}
		}
	}
	plan := a.Evaluate(pkg.Template, sc)
	var report a.Report
	if plan.Status == a.Eligible {
		if min := p.Resources.Minimum; min != nil {
			if writableClaims > 1 && min.Storage != "0" {
				return emptyAssessment("unverified", "sizing", "Review the minimum capacity of each writable volume.")
			}
			if !fitsApplicationSize(pod, writable, min) {
				return emptyAssessment("blocked", "sizing", "Select requests and writable capacity that cover the documented minimum.")
			}
		}
		report, err = a.Inspect(raw, pkg.Template, sc)
		if err != nil {
			return emptyAssessment("blocked", "render", "Rendered objects do not match the private profile.")
		}
		proof := installerEvidence(ctx, k, grant, in.Name, report, pkg.Template.Spec.Compatibility)
		if proof.State != a.Satisfied {
			state := "unverified"
			if proof.State == a.Incompatible || proof.State == a.Missing {
				state = "blocked"
			}
			return emptyAssessment(state, "installer", "Check controller role, server versions and resource name conflicts.")
		}
		facts["installer"] = proof
		sc.Snapshot.Rendered = report.Effects
		plan = a.Evaluate(pkg.Template, sc)
		if plan.Status == a.Eligible {
			values, e := a.Values(pkg.Template, sc)
			if e != nil {
				return emptyAssessment("blocked", "values", "Verify approved settings.")
			}
			if !grant.Placement.apply(values, pod.Spec, pkg.Template.Spec.Compatibility.Architectures) {
				return emptyAssessment("blocked", "placement", "Match the approved architecture and reserved node toleration to the rendered workload.")
			}
			prepared.values, e = json.Marshal(values)
			if e != nil {
				return emptyAssessment("blocked", "values", "Verify approved settings.")
			}
			prepared.report = report
			plan.Digest = a.Digest([]any{in.Package, prepared.source, grant, plan.Digest, proof})
		}
	}
	out := assessment(plan, p, report)
	if plan.Status == a.Eligible {
		out.ManifestPreview = applicationPreview(raw)
		// Values are assembled exclusively from the signed public package, typed
		// answers, approved reference names and placement. No live object data.
		if grant.Reconciler == "k3s" {
			out.HelmValuesJson = string(prepared.values)
		}
		if paired {
			out.Warnings = append(out.Warnings, client.ApplicationReason{Check: "mqtt", State: "advisory", Remedy: fmt.Sprintf("Allow trusted clients on TCP %d only. Block other ports on both Services. MQTT has no TLS.", privateMQTTPort(p))})
		}
		if scheduled {
			out.Warnings = append(out.Warnings, client.ApplicationReason{Check: "schedule", State: "advisory", Remedy: "Schedule " + p.Health.Workloads[0].Schedule + " is suspended. Installation will not start a Job."})
		}
		for _, id := range slices.Sorted(maps.Keys(grant.Attachments)) {
			b := grant.Attachments[id]
			out.Warnings = append(out.Warnings, client.ApplicationReason{Check: "attachment/" + id, State: "advisory", Remedy: "Use existing " + b.Kind + " " + b.Name + " in " + grant.Namespace + ". Retained on removal."})
		}
		if r := grant.Placement; r != nil {
			out.Permissions = append(out.Permissions, "Reserved "+r.Architecture+" nodes. Tolerates "+r.TaintKey+"="+r.TaintValue+" (NoSchedule).")
		}
	}
	if plan.Status == a.Eligible {
		if rec := p.Resources.Recommended; rec != nil && !fitsApplicationSize(pod, writable, rec) {
			out.Warnings = append(out.Warnings, client.ApplicationReason{Check: "sizing", State: "advisory", Remedy: "Requests or writable storage fall below the recommended size."})
		}
		if grant.Reconciler == "flux" {
			out.Permissions = append(out.Permissions, "Flux uses "+grant.Namespace+"/"+grant.Flux.Account+" with namespaced Helm storage Secret access.")
			if grant.Flux.Git {
				out.Evidence = append(out.Evidence, "Git handoff only. No direct deployment.")
			}
		} else {
			out.Permissions = append(out.Permissions, "K3s Helm installer Job uses cluster-admin through a controller-managed service account.")
			out.Warnings = append(out.Warnings, client.ApplicationReason{Check: "installer", State: "privileged", Remedy: "Use a trusted namespace. The installer has cluster-wide access."})
		}
	}
	access := "Private ClusterIP. External access has not been verified."
	if scheduled {
		access = "No Service. A suspended schedule is not a successful execution."
	}
	out.Evidence = append(out.Evidence, "Caller-scoped Kubernetes discovery at "+time.Now().UTC().Format(time.RFC3339), access, "Placement is an estimate. Recheck before any change.")
	return out
}

func applicationQuotaEvidence(ctx context.Context, api typed.CoreV1Interface, namespace string, pod core.Pod, replicas int) a.Evidence {
	hasLimits := false
	err := evidencePages(ctx, api.LimitRanges(namespace).List, func(l *core.LimitRangeList) []core.LimitRange { return l.Items }, func(rows []core.LimitRange) {
		hasLimits = hasLimits || len(rows) > 0
	})
	if err != nil {
		return applicationDiscoveryFailure(err)
	}
	if hasLimits {
		return a.Evidence{State: a.Unknown}
	}
	ids := []string{}
	state := a.Satisfied
	err = evidencePages(ctx, api.ResourceQuotas(namespace).List, func(l *core.ResourceQuotaList) []core.ResourceQuota { return l.Items }, func(rows []core.ResourceQuota) {
		for i := range rows {
			q := &rows[i]
			ids = append(ids, string(q.UID)+"/"+q.ResourceVersion)
		}
		if state != a.Satisfied {
			return
		}
		if fits, known := kube.ApplicationQuota(rows, pod, replicas); !known {
			state = a.Unknown
		} else if !fits {
			state = a.Incompatible
		}
	})
	if err != nil {
		return applicationDiscoveryFailure(err)
	}
	if state == a.Unknown {
		return a.Evidence{State: state}
	}
	slices.Sort(ids)
	return a.Evidence{State: state, Identity: a.Digest(ids)}
}

func applicationPlacementEvidence(ctx context.Context, api typed.CoreV1Interface, namespace string, claims map[string]bool, volumes []core.PersistentVolume, pod core.Pod, replicas int) a.Evidence {
	placement := kube.NewApplicationPlacement(pod, volumes)
	err := evidencePages(ctx, api.Nodes().List, func(l *core.NodeList) []core.Node { return l.Items }, placement.AddNodes)
	if err != nil {
		return applicationDiscoveryFailure(err)
	}
	conflict := false
	err = evidencePages(ctx, placementPods(api), func(l *placementPage) []*scheduledPod { return l.Items }, func(rows []*scheduledPod) {
		for _, row := range rows {
			p := row.pod()
			placement.AddPod(&p)
			if p.Namespace != namespace || p.Status.Phase == core.PodSucceeded || p.Status.Phase == core.PodFailed {
				continue
			}
			for _, v := range p.Spec.Volumes {
				if pvc := v.PersistentVolumeClaim; pvc != nil && claims[pvc.ClaimName] {
					conflict = true
				}
			}
		}
	})
	if err != nil {
		return applicationDiscoveryFailure(err)
	}
	if conflict || !placement.Fits(replicas) {
		return a.Evidence{State: a.Incompatible}
	}
	return a.Evidence{State: a.Satisfied}
}

// The signed template names the private listener and a separate discovery
// Service. The reviewed render and attachment identities bind the exact chart
// configuration. Protocol-level login and retention are qualification tests.
func privateMQTTPort(p a.Profile) int {
	endpoints := p.Networking.Endpoints
	if len(endpoints) != 2 || endpoints[0].ApplicationProtocol != "mqtt" || endpoints[1].ApplicationProtocol != "tcp" || endpoints[0].Service == endpoints[1].Service || len(p.Credentials) == 0 || p.Permissions.ExistingServiceAccount == "" {
		return 0
	}
	for _, e := range endpoints {
		if !kube.Label(e.Service) || len(e.Ports) == 0 || len(e.Options) != 1 || e.Options[0].Audience != "cluster" || e.Options[0].ServiceType != "ClusterIP" || e.Options[0].Route != "none" {
			return 0
		}
		for _, port := range e.Ports {
			if port.Transport != "TCP" {
				return 0
			}
		}
	}
	for _, port := range endpoints[0].Ports {
		if port.ServicePortName == "mqtt" {
			return port.ServicePort
		}
	}
	return 0
}

func acceptableClaim(c *core.PersistentVolumeClaim, m a.Mount) bool {
	if c.UID == "" || c.DeletionTimestamp != nil || c.Status.Phase != core.ClaimBound || c.Spec.VolumeName == "" || c.Spec.VolumeMode != nil && *c.Spec.VolumeMode != core.PersistentVolumeFilesystem {
		return false
	}
	return claimResources(c.Status.Capacity, c.Status.AccessModes, m)
}
func claimResources(capacity core.ResourceList, modes []core.PersistentVolumeAccessMode, m a.Mount) bool {
	if m.MinimumCapacity != "" {
		q := capacity[core.ResourceStorage]
		if q.Cmp(resource.MustParse(m.MinimumCapacity)) < 0 {
			return false
		}
	}
	for _, mode := range modes {
		if m.AccessMode != "" && m.AccessMode != string(mode) {
			continue
		}
		if mode == core.ReadWriteMany || mode == core.ReadWriteOnce || mode == core.ReadWriteOncePod || m.ReadOnly && mode == core.ReadOnlyMany {
			return true
		}
	}
	return false
}
func validVolume(v *core.PersistentVolume, c *core.PersistentVolumeClaim) bool {
	ref := v.Spec.ClaimRef
	return v.UID != "" && v.Status.Phase == core.VolumeBound && v.DeletionTimestamp == nil && ref != nil && ref.Namespace == c.Namespace && ref.Name == c.Name && ref.UID == c.UID
}
func controllerEvidence(ctx context.Context, k *kube.Clients, g applicationApproval, name string) (a.Evidence, a.Evidence) {
	gv := schema.GroupVersion{Group: "helm.cattle.io", Version: "v1"}
	kind := "helmcharts"
	if g.Reconciler == "flux" {
		gv = schema.GroupVersion{Group: "helm.toolkit.fluxcd.io", Version: "v2"}
		kind = "helmreleases"
	}
	result := a.Evidence{State: a.Unknown}
	resources, e := k.Discover(ctx, gv)
	if e != nil {
		return applicationDiscoveryFailure(e), result
	}
	if !slices.ContainsFunc(resources.APIResources, func(r meta.APIResource) bool {
		return r.Namespaced && r.Name == kind && slices.Contains(r.Verbs, "create")
	}) {
		return a.Evidence{State: a.Missing}, result
	}
	dyn, e := k.Dynamic()
	if e != nil {
		return result, result
	}
	_, e = dyn.Resource(gv.WithResource(kind)).Namespace(g.Namespace).Get(ctx, name, meta.GetOptions{})
	if e == nil {
		return a.Evidence{State: a.Incompatible}, result
	}
	if applicationDiscoveryFailure(e).State != a.Missing {
		return applicationDiscoveryFailure(e), result
	}
	verified := a.Evidence{State: a.Satisfied, Identity: gv.String()}
	if g.Reconciler == "flux" {
		if g.Flux == nil {
			return result, result
		}
		verified, _ = g.Flux.verify(ctx, k, g.Namespace)
		if verified.State != a.Satisfied {
			return verified, result
		}
	}
	allowed, e := k.Review(ctx, auth.ResourceAttributes{Namespace: g.Namespace, Verb: "create", Group: gv.Group, Version: gv.Version, Resource: kind})
	if e != nil {
		return verified, applicationDiscoveryFailure(e)
	}
	if !allowed {
		return verified, a.Evidence{State: a.Incompatible}
	}
	return verified, a.Evidence{State: a.Satisfied}
}
func privateWorkload(raw []byte) (core.Pod, int, []string, bool) {
	return workloadWithClaims(raw, nil)
}
func workloadWithClaims(raw []byte, templates map[string]a.TemplateClaim) (core.Pod, int, []string, bool) {
	var result core.Pod
	count := 0
	var services []core.Service
	governing := ""
	scheduled := false
	found := false
	reader := kyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(raw)))
	for {
		doc, e := reader.Read()
		if e == io.EOF {
			break
		}
		var head meta.TypeMeta
		if e != nil || yaml.Unmarshal(doc, &head) != nil {
			return core.Pod{}, 0, nil, false
		}
		switch head.Kind {
		case "CronJob":
			var d batch.CronJob
			if found || yaml.UnmarshalStrict(doc, &d) != nil || d.Spec.Suspend == nil || !*d.Spec.Suspend {
				return core.Pod{}, 0, nil, false
			}
			found, scheduled = true, true
			result.Spec = d.Spec.JobTemplate.Spec.Template.Spec
			count = 1
		case "StatefulSet":
			var d apps.StatefulSet
			if found || yaml.UnmarshalStrict(doc, &d) != nil || len(d.Spec.VolumeClaimTemplates) != 0 && templates == nil || d.Spec.ServiceName == "" || d.Spec.Ordinals != nil && d.Spec.Ordinals.Start != 0 {
				return core.Pod{}, 0, nil, false
			}
			expanded, claims, valid := a.StatefulClaims(&d)
			if !valid {
				return core.Pod{}, 0, nil, false
			}
			maps.Copy(templates, claims)
			governing = d.Spec.ServiceName
			found = true
			result.Spec = expanded
			count = 1
			if d.Spec.Replicas != nil {
				count = int(*d.Spec.Replicas)
			}
		case "Deployment":
			var d apps.Deployment
			if found || yaml.UnmarshalStrict(doc, &d) != nil {
				return core.Pod{}, 0, nil, false
			}
			found = true
			result.Spec = d.Spec.Template.Spec
			count = 1
			if d.Spec.Replicas != nil {
				count = int(*d.Spec.Replicas)
			}
		case "Service":
			var s core.Service
			if len(services) >= 2 || yaml.UnmarshalStrict(doc, &s) != nil || !kube.Name(s.Name) {
				return core.Pod{}, 0, nil, false
			}
			services = append(services, s)
		}
	}
	spec := result.Spec
	supported := spec.SchedulerName == "" || spec.SchedulerName == "default-scheduler"
	if spec.Affinity != nil && (spec.Affinity.PodAffinity != nil || spec.Affinity.PodAntiAffinity != nil) {
		supported = false
	}
	// The client Service must be independent of a headless discovery
	// Service, which may publish addresses before readiness.
	var names []string
	switch len(services) {
	case 1:
		names = []string{services[0].Name}
		supported = supported && (governing == "" || governing == names[0])
	case 2:
		client, peer := services[0], services[1]
		if client.Name == governing {
			client, peer = peer, client
		}
		supported = supported && peer.Name == governing && client.Name != governing && peer.Spec.ClusterIP == "None" && client.Spec.ClusterIP == "" && !client.Spec.PublishNotReadyAddresses && peer.Spec.Type == core.ServiceTypeClusterIP && client.Spec.Type == core.ServiceTypeClusterIP
		names = []string{client.Name, peer.Name}
	}
	return result, count, names, found && supported && scheduled == (len(names) == 0) && len(spec.TopologySpreadConstraints) == 0
}

// Sizing is per pod. Quota and placement check the complete replica count.
func fitsApplicationSize(pod core.Pod, storage resource.Quantity, size *a.Size) bool {
	r := requests.PodRequests(&pod, requests.PodResourcesOptions{})
	return r.Cpu().Cmp(resource.MustParse(size.CPU)) >= 0 && r.Memory().Cmp(resource.MustParse(size.Memory)) >= 0 && storage.Cmp(resource.MustParse(size.Storage)) >= 0
}

// applicationPreview projects an already inspected, approved render. Construct
// fresh objects rather than attempting to redact arbitrary Kubernetes fields.
func applicationPreview(raw []byte) string {
	reader := kyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(raw)))
	var result strings.Builder
	for {
		doc, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ""
		}
		if len(bytes.TrimSpace(doc)) == 0 {
			continue
		}
		var safe struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Metadata   struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace,omitempty"`
			} `json:"metadata"`
			Spec *struct {
				Replicas *int32 `json:"replicas,omitempty"`
				Type     string `json:"type,omitempty"`
				Ports    []struct {
					Port     int32  `json:"port"`
					Protocol string `json:"protocol,omitempty"`
				} `json:"ports,omitempty"`
			} `json:"spec,omitempty"`
		}
		if yaml.Unmarshal(doc, &safe) != nil || !kube.Name(safe.Metadata.Name) {
			return ""
		}
		switch safe.APIVersion + "/" + safe.Kind {
		case "batch/v1/CronJob", "apps/v1/Deployment", "apps/v1/StatefulSet", "v1/Service", "v1/ServiceAccount", "v1/ConfigMap":
		default:
			return ""
		}
		b, err := yaml.Marshal(safe)
		if err != nil || result.Len()+len(b)+4 > 64<<10 {
			return ""
		}
		if result.Len() > 0 {
			result.WriteString("---\n")
		}
		result.Write(b)
	}
	return result.String()
}
