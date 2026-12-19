package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	strict "sigs.k8s.io/json"
)

const planRoute = "POST /api/v1/namespaces/{ns}/management/app-installs/plan"

// An operator may stage a separately reviewed private render. It is never
// obtained from the publisher mount, the template or the requesting browser.
type applicationApproval struct {
	Variant            bool                               `json:"variant,omitempty"`
	Provision          map[string]applicationResourceRule `json:"provision,omitempty"`
	TemplateClasses    map[string]applicationDelayedClaim `json:"templateClasses,omitempty"`
	HelmTimeoutSeconds int                                `json:"helmTimeoutSeconds,omitempty"`
	Delayed            map[string]applicationDelayedClaim `json:"delayedClaims,omitempty"`
	Attachments        map[string]applicationAttachment   `json:"attachments,omitempty"`
	Placement          *applicationPlacement              `json:"placement,omitempty"`
	Flux               *fluxProfile                       `json:"flux,omitempty"`
	ClaimUIDs          map[string]string                  `json:"claimUIDs"`
	InstallerRole      string                             `json:"installerRole"`
	Pin                client.ApplicationPin              `json:"package"`
	Signer             string                             `json:"signer"`
	Revision           string                             `json:"revision"`
	Profile            string                             `json:"profile"`
	Cluster            string                             `json:"cluster"`
	Namespace          string                             `json:"namespace"`
	NamespaceUID       string                             `json:"namespaceUID"`
	Reconciler         string                             `json:"reconciler"`
	IntentDigest       string                             `json:"intentDigest"`
	RenderDigest       string                             `json:"renderDigest"`
	ValidUntil         string                             `json:"validUntil"`
}

type applicationResolver interface {
	Resolve(context.Context, catalog.ApplicationIdentity) (catalog.VerifiedApplication, catalog.ApplicationSource, error)
}

func parseApplicationIntent(w http.ResponseWriter, r *http.Request) (client.ApplicationIntent, error) {
	var in client.ApplicationIntent
	invalid := kube.E(400, "Invalid application intent")
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		return in, invalid
	}
	problems, err := strict.UnmarshalStrict(data, &in)
	if err != nil || len(problems) > 0 {
		return in, invalid
	}
	return validateApplicationIntent(in)
}
func validateApplicationIntent(in client.ApplicationIntent) (client.ApplicationIntent, error) {
	invalid := kube.E(400, "Invalid application intent")
	if in.Action != "install" || !kube.Label(in.Name) || len(in.Name) > 53 || !kube.Label(in.Profile) || in.Access == nil || in.Answers == nil || len(in.Answers) > 64 || len(in.Access) > 32 {
		return in, invalid
	}
	seen := map[string]bool{}
	for _, endpoint := range in.Access {
		if !kube.Label(endpoint.Endpoint) || seen[endpoint.Endpoint] || !slices.Contains([]string{"cluster", "lan", "vpn", "public"}, endpoint.Audience) || endpoint.Option != "" && !kube.Label(endpoint.Option) {
			return in, invalid
		}
		seen[endpoint.Endpoint] = true
	}
	for id, v := range in.Answers {
		if !kube.Label(id) || v.Name != "" && (!kube.Name(v.Name) || v.UID == "" || v.Value != "") || v.Name == "" && (v.UID != "" || v.Value == "") || len(v.UID) > 128 || len(v.Value) > 256 {
			return in, invalid
		}
	}
	return in, nil
}

func emptyAssessment(status, check, remedy string) client.ApplicationAssessment {
	return client.ApplicationAssessment{State: status, Selected: []client.ApplicationMethod{}, Blockers: []client.ApplicationReason{{Check: check, State: status, Remedy: remedy}}, Warnings: []client.ApplicationReason{}, Alternatives: []client.ApplicationAlternative{}, Pending: []string{}, Permissions: []string{}, Evidence: []string{}}
}

func (s *Server) applicationPlan(resolver applicationResolver) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		ns := r.PathValue("ns")
		if !s.permitWrite(r, planRoute) || reservedNamespace(ns) {
			return kube.E(403, "Choose an authorized application namespace")
		}
		in, err := parseApplicationIntent(w, r)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if ctx.Err() != nil {
			w.Header().Set("Cache-Control", "private, no-store")
			output(w, 200, emptyAssessment("unverified", "timeout", "Retry package verification."))
			return nil
		}
		if s.Mode == "cluster" {
			if err := kube.VerifyCaller(ctx, c, s.Cluster.Base); err != nil {
				return err
			}
		}
		prepared, err := s.prepareApplication(ctx, kube.NewClients(s.Cluster.Base, c), resolver, ns, in)
		w.Header().Set("Cache-Control", "private, no-store")
		if err != nil {
			return err
		}
		output(w, 200, prepared.assessment)
		return nil
	}
}

type preparedApplication struct {
	templates      map[string]observedDelayedClaim
	delayed        map[string]observedDelayedClaim
	previous       *preparedApplication
	httpPort       int
	source         catalog.ApplicationSource
	render         []byte
	installObjects []byte
	assessment     client.ApplicationAssessment
	grant          applicationApproval
	report         a.Report
	values         []byte
	archiveDigest  string
}

func (s *Server) prepareApplication(ctx context.Context, k *kube.Clients, resolver applicationResolver, ns string, in client.ApplicationIntent) (preparedApplication, error) {
	var result preparedApplication
	key := catalog.ApplicationIdentity{Publisher: in.Package.Publisher, Repository: in.Package.Repository, ID: in.Package.Id, Version: in.Package.Version, Digest: in.Package.Digest}
	pkg, source, err := resolver.Resolve(ctx, key)
	if ctx.Err() != nil {
		result.assessment = emptyAssessment("unverified", "timeout", "Retry package verification.")
		return result, nil
	}
	if errors.Is(err, catalog.ErrQuery) {
		return result, kube.E(400, "Invalid package identity")
	}
	if err != nil {
		return result, kube.E(404, "Verified application package unavailable")
	}
	prof, ok := pkg.Template.Profile(in.Profile)
	if !ok {
		return result, kube.E(400, "Unknown application profile")
	}
	approval, render, ok := s.approvedRender(ns, in, source.Signer, prof)
	if update := source.Equivalent; !ok && s.PreviewEquivalent && update != nil && ns == in.Package.Id && in.Name == ns {
		baseline := in
		baseline.Package = update.Pin
		old, raw, allowed := s.approvedRender(ns, baseline, update.Source.Signer, prof)
		if allowed && !old.Variant && old.Reconciler == "k3s" && len(old.Attachments) == 0 && len(old.Provision) == 0 && old.RenderDigest == "sha256:"+deskDigest(raw) &&
			bytes.Equal(bytes.ReplaceAll(raw, []byte(update.OldLabel), []byte(update.NewLabel)), update.Render) {
			result.previous = &preparedApplication{grant: old, source: update.Source, render: raw, archiveDigest: update.BaseArchive}
			approval, render, ok = old, update.Render, true
			approval.Pin = in.Package
			approval.Revision = a.Digest([]string{old.Revision, source.RootDigest, update.Proof})
			approval.Signer = source.Signer
			approval.RenderDigest = "sha256:" + deskDigest(render)
		}
	}
	if !ok {
		result.assessment = emptyAssessment("blocked", "policy", "Ask the administrator to qualify this package and private profile for the namespace.")
		return result, nil
	}
	if len(approval.Provision) > 0 {
		bound, created := s.bindProvisioned(approval)
		if !approval.validProvision(prof) || !created {
			result.assessment = emptyAssessment("needsInput", "resources", "Review and create the approved Secret or volume before planning this install.")
			return result, nil
		}
		approval = bound
	}
	result.source = source
	result.render = render
	result.grant = approval
	result.archiveDigest = pkg.Lock.ArchiveDigest
	result.assessment = assessApplication(ctx, k, in, pkg, prof, approval, render, &result)
	result.httpPort = reviewedHTTPPort(prof, result.assessment.Selected)
	if ctx.Err() != nil {
		result.assessment = emptyAssessment("unverified", "timeout", "Retry discovery when the cluster is available.")
	}
	return result, nil
}

func (s *Server) approvedRender(ns string, in client.ApplicationIntent, signer string, profile a.Profile) (applicationApproval, []byte, bool) {
	var grant applicationApproval
	if s.ApplicationPolicyDir == "" || s.ClusterName == "" || signer == "" {
		return grant, nil, false
	}
	root, err := os.OpenRoot(s.ApplicationPolicyDir)
	if err != nil {
		return grant, nil, false
	}
	defer root.Close()
	// Use only the host-generated, canonical digest in file paths.
	stem := applicationStem(s.ClusterName, ns, in)
	if a.Decode(readApprovalFile(root, stem+".json", 64<<10), &grant) != nil {
		return grant, nil, false
	}
	// An alternate values file has its own render, signature and archive.
	// Derive its suffix only from a canonical typed intent. The default
	// grant supplies the operator-owned reference names used in that intent.
	valid := func(grant applicationApproval) bool {
		until, err := time.Parse(time.RFC3339, grant.ValidUntil)
		if grant.Reconciler == "k3s" && grant.Flux != nil || err != nil || !until.After(time.Now()) || grant.Revision == "" || grant.Signer != signer || grant.Pin != in.Package || grant.Profile != in.Profile || grant.Cluster != s.ClusterName || grant.Namespace != ns || grant.NamespaceUID == "" || !slices.Contains([]string{"k3s", "flux"}, grant.Reconciler) {
			return false
		}
		return true
	}
	if grant.Variant || !valid(grant) {
		return grant, nil, false
	}
	if grant.Reconciler == "k3s" && len(grant.Provision) == 0 {
		digest := a.Digest(plannerIntent(in, grant, profile))
		if digest != grant.IntentDigest {
			path := stem + "." + digest[7:]
			if candidate := readApprovalFile(root, path+".json", 64<<10); len(candidate) > 0 {
				var other applicationApproval
				if a.Decode(candidate, &other) != nil || !other.Variant || !valid(other) || other.IntentDigest != digest || other.Reconciler != "k3s" || len(other.Provision) > 0 || other.NamespaceUID != grant.NamespaceUID || a.Digest(other.Attachments) != a.Digest(grant.Attachments) {
					return grant, nil, false
				}
				grant, stem = other, path
			}
		}
	}
	return grant, readApprovalFile(root, stem+".yaml", 4<<20), true
}

func plannerIntent(in client.ApplicationIntent, grant applicationApproval, p a.Profile) a.Intent {
	i := a.Intent{Cluster: grant.Cluster, Namespace: grant.Namespace, Release: in.Name, Profile: in.Profile, Answers: map[string]any{}, Options: map[string]string{}, Audiences: map[string]string{}}
	for _, e := range p.Networking.Endpoints {
		if e.DefaultAudience == "cluster" {
			i.Audiences[e.ID] = "cluster"
		}
	}
	for _, e := range in.Access {
		i.Audiences[e.Endpoint] = e.Audience
		if e.Option != "" {
			i.Options[e.Endpoint] = e.Option
		}
	}
	for id, b := range grant.Attachments {
		if b.Kind != "ServiceAccount" {
			i.Answers[id] = b.Name
		}
	}
	for k, v := range in.Answers {
		if v.Name != "" {
			i.Answers[k] = v.Name
			continue
		}
		i.Answers[k] = v.Value
		for _, f := range p.Configuration.Inputs {
			if f.ID == k {
				if f.Type == "boolean" {
					var b bool
					if v.Value != "null" && json.Unmarshal([]byte(v.Value), &b) == nil {
						i.Answers[k] = b
					}
				}
				if f.Type == "integer" {
					var n int64
					if v.Value != "null" && json.Unmarshal([]byte(v.Value), &n) == nil {
						i.Answers[k] = n
					}
				}
			}
		}
	}
	return i
}
func reasons(in []a.Reason) []client.ApplicationReason {
	out := []client.ApplicationReason{}
	for _, r := range in {
		out = append(out, client.ApplicationReason{Check: r.Check, State: string(r.State), Remedy: r.Remedy})
	}
	return out
}
func assessment(plan a.Plan, p a.Profile, report a.Report) client.ApplicationAssessment {
	out := client.ApplicationAssessment{State: string(plan.Status), PlanDigest: plan.Digest, Selected: []client.ApplicationMethod{}, Blockers: reasons(plan.Reasons), Warnings: reasons(plan.Warnings), Pending: plan.Pending, Alternatives: []client.ApplicationAlternative{}, Permissions: []string{}, Evidence: []string{}}
	for _, e := range p.Networking.Endpoints {
		for _, o := range e.Options {
			if plan.Selected[e.ID] == o.ID {
				out.Selected = append(out.Selected, client.ApplicationMethod{Endpoint: e.ID, Option: o.ID, ServiceType: o.ServiceType, Audience: o.Audience, Route: o.Route, Tls: o.TLS})
			}
		}
	}
	for _, alt := range plan.Alternatives {
		out.Alternatives = append(out.Alternatives, client.ApplicationAlternative{Endpoint: alt.Endpoint, Option: alt.Option, State: string(alt.Status), Reasons: reasons(alt.Reasons)})
	}
	for _, rule := range report.Installer {
		for _, verb := range rule.Verbs {
			out.Permissions = append(out.Permissions, "installer/"+rule.Scope+"/"+verb+"/"+rule.Resource)
		}
	}
	return out
}
