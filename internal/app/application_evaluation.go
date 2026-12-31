package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func assessApplication(ctx context.Context, k *kube.Clients, in client.ApplicationIntent, pkg catalog.VerifiedApplication, p a.Profile, grant applicationApproval, raw []byte, prepared *preparedApplication) client.ApplicationAssessment {
	review := applicationEvaluation{input: in, pkg: pkg, profile: p, grant: grant, prepared: prepared}
	if stop := review.preflight(raw); stop != nil {
		return *stop
	}
	if stop := review.discover(ctx, k); stop != nil {
		return *stop
	}
	if stop := review.inspect(ctx, k); stop != nil {
		return *stop
	}
	return review.result(time.Now().UTC())
}

// Each evaluation belongs to one request. Only preflight can accept a render.
// Live reads contribute evidence, never values for the installer.
type applicationEvaluation struct {
	input             client.ApplicationIntent
	pkg               catalog.VerifiedApplication
	profile           a.Profile
	grant             applicationApproval
	prepared          *preparedApplication
	scenario          a.Scenario
	scheduled, paired bool
	pod               core.Pod
	replicas          int
	services          []string
	templates         map[string]a.TemplateClaim
	storage           applicationStorage
	plan              a.Plan
	report            a.Report
}

func (v *applicationEvaluation) preflight(raw []byte) *client.ApplicationAssessment {
	in, pkg, p, grant := v.input, v.pkg, v.profile, v.grant
	if !grant.permitsAttachments(in, p) {
		return assessmentStop("blocked", "attachments", "Ask the namespace administrator to approve the required resources.")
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
			return assessmentStop(string(state), r.Check, r.Remedy)
		}
	}
	scheduled := len(p.Health.Workloads) == 1 && p.Health.Workloads[0].Kind == "CronJob" && len(p.Networking.Endpoints) == 0 && grant.Reconciler == "k3s"
	paired := grant.Reconciler == "k3s" && privateMQTTPort(p) != 0
	serving := len(p.Health.Workloads) == 1 && slices.Contains([]string{"Deployment", "StatefulSet"}, p.Health.Workloads[0].Kind) && (len(p.Networking.Endpoints) == 1 || paired)
	if len(p.Dependencies) > 0 || (!scheduled && !serving) || p.Health.Workloads[0].Count != 1 {
		return assessmentStop("unverified", "adapter", "This profile needs additional runtime or attachment checks.")
	}
	if stop := checkApplicationInputs(in, p, intent); stop != nil {
		return stop
	}

	v.scenario, v.paired, v.scheduled = sc, paired, scheduled
	return v.verifyRender(raw, serving)
}

func (v *applicationEvaluation) verifyRender(raw []byte, serving bool) *client.ApplicationAssessment {
	pkg, p, grant, prepared := v.pkg, v.profile, v.grant, v.prepared
	intent := v.scenario.Intent
	if a.Digest(intent) != grant.IntentDigest || len(raw) == 0 || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != grant.RenderDigest {
		return assessmentStop("unverified", "render", "A reviewed render is required for these exact settings.")
	}
	if grant.Reconciler == "flux" && slices.Equal(pkg.Template.Spec.Compatibility.Reconcilers, []string{"flux"}) && pkg.Template.Spec.Distribution.ManifestDigest != "" {
		var filterErr error
		raw, filterErr = a.FluxInstallObjects(raw, pkg.Template.Spec.Distribution)
		if filterErr != nil {
			return assessmentStop("blocked", "render", "Verify the chart hooks before installing.")
		}
	}
	if grant.Reconciler == "k3s" {
		var e error
		raw, e = a.PrivateInstallObjects(raw)
		if e != nil {
			return assessmentStop("blocked", "render", "Verify the chart hooks before installing.")
		}
	}
	prepared.installObjects = raw
	templates := map[string]a.TemplateClaim{}
	pod, replicas, services, ok := workloadWithClaims(raw, templates)
	if !ok || !privateReplicaCount(p, intent, grant.Reconciler, pod, replicas) || len(services) != len(p.Networking.Endpoints) {
		return assessmentStop("unverified", "workload", "Verify placement rules and replica count for this workload.")
	}

	if stop := checkApplicationProtocol(pkg.Template.Metadata.ID, p, grant, pod, services, v.paired, serving); stop != nil {
		return stop
	}
	v.pod, v.replicas, v.services, v.templates = pod, replicas, services, templates
	return nil
}

func checkApplicationProtocol(packageID string, p a.Profile, grant applicationApproval, pod core.Pod, services []string, paired, serving bool) *client.ApplicationAssessment {
	if paired {
		for i, name := range services {
			if p.Networking.Endpoints[i].Service != name {
				return assessmentStop("blocked", "network", "Check the client and discovery Service names.")
			}
		}
		if pod.Spec.ServiceAccountName != p.Permissions.ExistingServiceAccount || len(pod.Spec.Containers) != 1 || len(pod.Spec.InitContainers) != 0 {
			return assessmentStop("blocked", "authentication", "Check the approved broker account and workload.")
		}
	} else if serving && p.Networking.Endpoints[0].ApplicationProtocol == "mqtt" {
		return assessmentStop("blocked", "authentication", "Verify the broker discovery and login configuration.")
	}
	if serving && p.Networking.Endpoints[0].ApplicationProtocol == "tcp" && len(p.Credentials) > 0 && (packageID != "valkey" || !authenticatedValkey(pod.Spec, grant.Attachments["acl"])) {
		return assessmentStop("blocked", "authentication", "Verify the authenticated readiness probe.")
	}

	return nil
}

func (v *applicationEvaluation) discover(ctx context.Context, k *kube.Clients) *client.ApplicationAssessment {
	in, pkg, p, grant, prepared := v.input, v.pkg, v.profile, v.grant, v.prepared
	facts := v.scenario.Snapshot.Facts
	pod, replicas := v.pod, v.replicas
	api, err := k.CoreV1()
	if err != nil {
		return assessmentStop("unverified", "discovery", "Retry the Kubernetes connection.")
	}
	ns, err := api.Namespaces().Get(ctx, grant.Namespace, meta.GetOptions{})
	if err != nil {
		return assessmentStop("unverified", "namespace", "Verify access to this namespace.")
	}
	if string(ns.UID) != grant.NamespaceUID || ns.Status.Phase != core.NamespaceActive || ns.DeletionTimestamp != nil {
		return assessmentStop("blocked", "namespace", "Select an active approved namespace again.")
	}
	facts["scope"] = a.Evidence{State: a.Satisfied, Identity: grant.NamespaceUID}
	facts["images"] = a.Evidence{State: a.Satisfied, Identity: in.Package.Digest}
	if grant.Reconciler == "flux" {
		f := grant.Flux
		dist := pkg.Template.Spec.Distribution
		if f == nil || !kube.Name(f.Source) || !kube.Name(f.Account) || f.Account == "default" || f.AccountUID == "" || f.SourceUID == "" ||
			f.URL != strings.TrimSuffix(dist.Repository, "/")+"/"+dist.Name || !strings.HasPrefix(f.URL, "oci://") || f.Manifest == "" || f.Manifest != dist.ManifestDigest || f.Archive != dist.ArchiveDigest {
			return assessmentStop("unverified", "flux", "Require an approved immutable OCI chart and a scoped installation account.")
		}
	}
	facts["compatibility"], facts["authorization"] = controllerEvidence(ctx, k, grant, in.Name)
	for id, b := range grant.Attachments {
		facts["binding/"+id+"/"+b.Name] = b.check(ctx, api, grant.Namespace)
	}
	storage := applicationStorage{grant: grant, facts: facts, prepared: prepared}
	if stop := storage.assess(ctx, k, api, in, p.Storage, v.templates); stop != nil {
		return stop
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
	facts["placement"] = applicationPlacementEvidence(ctx, api, grant.Namespace, claims, storage.volumes, pod, replicas)
	applicationServiceEvidence(ctx, api, grant.Namespace, v.services, v.paired, p, facts)

	v.storage = storage
	return nil
}

func (v *applicationEvaluation) inspect(ctx context.Context, k *kube.Clients) *client.ApplicationAssessment {
	pkg, p, grant, storage := v.pkg, v.profile, v.grant, v.storage
	sc := v.scenario
	v.plan = a.Evaluate(pkg.Template, sc)
	if v.plan.Status != a.Eligible {
		return nil
	}
	if min := p.Resources.Minimum; min != nil {
		if storage.writableClaims > 1 && min.Storage != "0" {
			return assessmentStop("unverified", "sizing", "Review the minimum capacity of each writable volume.")
		}
		if !fitsApplicationSize(v.pod, storage.writable, min) {
			return assessmentStop("blocked", "sizing", "Select requests and writable capacity that cover the documented minimum.")
		}
	}
	report, err := a.Inspect(v.prepared.installObjects, pkg.Template, sc)
	if err != nil {
		return assessmentStop("blocked", "render", "Rendered objects do not match the private profile.")
	}
	proof := installerEvidence(ctx, k, grant, v.input.Name, report, pkg.Template.Spec.Compatibility)
	if proof.State != a.Satisfied {
		state := "unverified"
		if proof.State == a.Incompatible || proof.State == a.Missing {
			state = "blocked"
		}
		return assessmentStop(state, "installer", "Check controller role, server versions and resource name conflicts.")
	}
	sc.Snapshot.Facts["installer"] = proof
	sc.Snapshot.Rendered = report.Effects
	v.report = report
	v.plan = a.Evaluate(pkg.Template, sc)

	if v.plan.Status != a.Eligible {
		return nil
	}
	return v.prepareValues(sc, proof)
}

func (v *applicationEvaluation) prepareValues(sc a.Scenario, proof a.Evidence) *client.ApplicationAssessment {
	pkg, grant, prepared := v.pkg, v.grant, v.prepared
	values, e := a.Values(pkg.Template, sc)
	if e != nil {
		return assessmentStop("blocked", "values", "Verify approved settings.")
	}
	if !grant.Placement.apply(values, v.pod.Spec, pkg.Template.Spec.Compatibility.Architectures) {
		return assessmentStop("blocked", "placement", "Match the approved architecture and reserved node toleration to the rendered workload.")
	}
	prepared.values, e = json.Marshal(values)
	if e != nil {
		return assessmentStop("blocked", "values", "Verify approved settings.")
	}
	prepared.report = v.report
	v.plan.Digest = a.Digest([]any{v.input.Package, prepared.source, grant, v.plan.Digest, proof})
	return nil
}

func (v *applicationEvaluation) result(now time.Time) client.ApplicationAssessment {
	plan, p, report, grant, prepared := v.plan, v.profile, v.report, v.grant, v.prepared
	paired, scheduled := v.paired, v.scheduled
	out := assessment(plan, p, report)
	if plan.Status == a.Eligible {
		out.ManifestPreview = applicationPreview(prepared.installObjects)
		// Values are assembled exclusively from the signed public package, typed
		// answers, approved reference names and placement. No live object data.
		if grant.Reconciler == "k3s" {
			out.HelmValuesJson = string(prepared.values)
		}
		appendApplicationGuidance(&out, grant, p, paired, scheduled)
		if rec := p.Resources.Recommended; rec != nil && !fitsApplicationSize(v.pod, v.storage.writable, rec) {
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
	out.Evidence = append(out.Evidence, "Caller-scoped Kubernetes discovery at "+now.Format(time.RFC3339), access, "Placement is an estimate. Recheck before any change.")
	return out
}
