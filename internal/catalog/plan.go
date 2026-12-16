package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	"sigs.k8s.io/yaml"
)

type Plan struct {
	PublicValues         string   `json:"publicValues,omitempty"`
	InstalledVersion     string   `json:"installedVersion,omitempty"`
	PinnedVersion        string   `json:"pinnedVersion,omitempty"`
	MarkerRevision       string   `json:"-"`
	StandaloneVersion    string   `json:"-"`
	Change               string   `json:"change,omitempty"`
	StandaloneMarkerUID  string   `json:"-"`
	Operation            string   `json:"-"`
	NamespaceUID         string   `json:"-"`
	Package              string   `json:"package"`
	Version              string   `json:"version"`
	Published            string   `json:"published"`
	Owner                string   `json:"owner"`
	State                string   `json:"state"`
	Summary              string   `json:"summary"`
	Checks               []Check  `json:"checks"`
	Effects              []string `json:"effects"`
	Recovery             []string `json:"recovery"`
	Digest               string   `json:"digest"`
	ValuesHash           string   `json:"valuesHash,omitempty"`
	Filename             string   `json:"filename,omitempty"`
	Manifest             string   `json:"manifest,omitempty"`
	Revision             string   `json:"revision,omitempty"`
	StandaloneAvailable  bool     `json:"standaloneAvailable"`
	MaintenanceAvailable bool     `json:"maintenanceAvailable,omitempty"`
}
type condition struct {
	Type, Status, Reason string
	ObservedGeneration   int64
}
type observed struct {
	Metadata struct {
		Name, Namespace string
		Generation      int64
	}
	Spec struct {
		Suspend                   bool
		ReleaseName               string
		Chart                     struct{ Spec struct{ Chart string } }
		ChartRef                  struct{ Name, Kind, Namespace string }
		TargetNamespace, URL      string
		Values                    json.RawMessage
		ValuesFrom, PostRenderers []json.RawMessage
		Ref                       map[string]string
		Unschedulable             bool
	}
	Status struct {
		ObservedGeneration                         int64
		Conditions                                 []condition
		LastAppliedRevision, LastAttemptedRevision string
		Artifact                                   struct{ Revision string }
		NodeInfo                                   struct{ OperatingSystem, Architecture string }
	}
}
type list struct {
	Metadata struct{ Continue string }
	Items    []observed
}
type reader struct {
	ctx    context.Context
	client *http.Client
	base   string
}

func (r reader) get(path string, out any) error {
	return kube.JSON(r.ctx, r.client, "GET", r.base+path, "", nil, out)
}
func notFound(err error) bool {
	var e *kube.Error
	return errors.As(err, &e) && e.Code == 404
}
func (r reader) object(path string) (*observed, error) {
	var obj observed
	if err := r.get(path, &obj); err != nil {
		if notFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if obj.Metadata.Name == "" {
		return nil, errors.New("invalid resource metadata")
	}
	return &obj, nil
}
func statusOf(obj *observed) (state, reason string) {
	if obj == nil {
		return "missing", "Object absent"
	}
	if obj.Spec.Suspend {
		return "suspended", "Reconciliation suspended"
	}
	for _, c := range obj.Status.Conditions {
		if c.Type != "Ready" {
			continue
		}
		generation := c.ObservedGeneration
		if generation == 0 {
			generation = obj.Status.ObservedGeneration
		}
		if generation == 0 || generation != obj.Metadata.Generation {
			return "progressing", "Waiting for the current generation"
		}
		switch c.Status {
		case "True":
			return "ready", c.Reason
		case "False":
			return "failed", c.Reason
		}
	}
	return "progressing", "Waiting for a Ready condition"
}

const fluxSource = "/apis/source.toolkit.fluxcd.io/v1"
const fluxKustomize = "/apis/kustomize.toolkit.fluxcd.io/v1"
const fluxHelm = "/apis/helm.toolkit.fluxcd.io/v2"
const defaultFlux = "/namespaces/flux-system"

func (p *Plan) blocked(summary string) { p.State = "blocked"; p.Summary = summary }
func (p *Plan) inspect(r reader, kind, path string) (*observed, string, error) {
	obj, err := r.object(path)
	if err != nil {
		return nil, "", err
	}
	state, reason := statusOf(obj)
	p.Checks = append(p.Checks, Check{kind, state + " · " + reason})
	return obj, state, nil
}

// Preview reads current owner and compatibility using the requester's Kubernetes identity.
// The caller can export desired state. Flux and Git own all mutations and revisions.
func Preview(ctx context.Context, c *http.Client, base, id string) (Plan, error) {
	if id != "cert-manager" && id != "flux" {
		return Plan{}, kube.E(404, "Unknown catalog package")
	}
	idx, err := currentIndex()
	if err != nil {
		return Plan{}, err
	}
	result, err := discover(ctx, c, base, idx)
	if err != nil {
		return Plan{}, err
	}
	entry := result.Entries[0]
	flux := result.Entries[1]
	if id == "flux" {
		entry = flux
	}
	p := Plan{Package: id, Version: entry.Version, Published: idx.Published, Digest: entry.ArtifactDigest, Owner: "Unconfirmed", Effects: entry.Effects, Checks: entry.Checks}
	r := reader{ctx, c, strings.TrimRight(base, "/")}
	if id == "flux" {
		p.Recovery = []string{"Choose a repository, branch and cluster-specific path with its owner. Use the official Flux bootstrap walkthrough with separately scoped credentials.", "Check the GitRepository and Kustomization at flux-system/flux-system after bootstrap. Both must report Ready at their current generation."}
		switch flux.State {
		case "not-detected":
			p.State = "bootstrap-review"
			p.Summary = "Inspect the cluster for an existing bootstrap and review the upstream bootstrap procedure with the repository owner."
		case "unknown":
			p.blocked("Flux discovery is incomplete. Check access before selecting a bootstrap path.")
		default:
			p.Owner = "Existing Flux installation"
			p.State = "externally-managed"
			p.Summary = "Inspect the existing bootstrap repository before making changes."
			src, srcState, err := p.inspect(r, "GitRepository flux-system/flux-system", fluxSource+defaultFlux+"/gitrepositories/flux-system")
			if err != nil {
				return p, err
			}
			ks, ksState, err := p.inspect(r, "Kustomization flux-system/flux-system", fluxKustomize+defaultFlux+"/kustomizations/flux-system")
			if err != nil {
				return p, err
			}
			if src != nil && ks != nil {
				p.State = ksState
				p.Revision = ks.Status.LastAppliedRevision
				if srcState != "ready" {
					p.State = srcState
				}
				if p.State == "ready" && (p.Revision == "" || p.Revision != src.Status.Artifact.Revision) {
					p.State = "progressing"
				}
			}
		}
		return p, nil
	}
	p.Digest = entry.ChartDigest
	p.ValuesHash = entry.ValuesHash
	// This exact signed input contains only CRD switches and public image pins.
	// Never expose arbitrary values from a mounted index or a running release.
	if entry.ValuesHash == "sha256:7ceb2d06c7aea1910122165fd4977bf738dd753391b1a2dcfca42f7296138bd2" && hash(idx.values) == entry.ValuesHash {
		if text, e := yaml.JSONToYAML(idx.values); e == nil {
			p.PublicValues = string(text)
		}
	}
	p.Recovery = []string{"Inspect the chart source and HelmRelease conditions before retrying. Keep the same release name and namespace.", "For a failed rollout, inspect the webhook Deployment and startup check Job. Restore the previous reviewed values through the existing owner.", "Inventory Certificates, Issuers, ClusterIssuers, CertificateRequests, Orders and Challenges before removal. Retain CRDs and issued Secrets. Disabling the viewer leaves issuance running."}
	if entry.State == "detected" {
		p.retention(r)
	}
	if flux.State == "detected" || flux.State == "partial" {
		rel, st, err := p.inspect(r, "HelmRelease flux-system/cert-manager", fluxHelm+defaultFlux+"/helmreleases/cert-manager")
		if err != nil {
			return p, err
		}
		if rel != nil {
			p.Owner = "Flux HelmRelease flux-system/cert-manager"
			p.State = st
			p.Summary = "Use the Git repository reconciling this HelmRelease. Review its current conditions before another change."
			p.Revision = rel.Status.LastAttemptedRevision
			source, sourceState, err := p.inspect(r, "OCIRepository flux-system/cert-manager", fluxSource+defaultFlux+"/ocirepositories/cert-manager")
			if err != nil {
				return p, err
			}
			if sourceState == "ready" && flux.State == "detected" {
				p.fluxChange(rel, source, idx)
			}
			if rel.Spec.ChartRef.Name == "cert-manager" && sourceState != "ready" && st == "ready" {
				p.State = "progressing"
			}
			return p, nil
		}
	}
	if found, err := p.standaloneOwner(r, entry); found || err != nil {
		if flux.State != "not-detected" {
			p.Change = ""
		}
		return p, err
	}
	if entry.State == "detected" || entry.State == "partial" {
		p.State = "externally-managed"
		p.Owner = "Existing installation"
		p.Summary = "Open the resource viewer and keep the existing lifecycle owner."
		return p, nil
	}
	if entry.State != "not-detected" {
		p.blocked("Certificate API discovery is incomplete.")
		return p, nil
	}
	standalone := flux.State == "not-detected"
	if !standalone {
		if flux.State != "detected" {
			p.blocked("Flux discovery is incomplete. Inspect its lifecycle owner before making changes.")
			return p, nil
		}
		allow, err := p.fluxPreflight(r)
		if err != nil || !allow {
			return p, err
		}
	}
	// The primary API can disappear before the rest of an installation.
	// Match the standalone preflight using only named reads, never a global list.
	const crd = "/apis/apiextensions.k8s.io/v1/customresourcedefinitions/"
	const deploy = "/apis/apps/v1/namespaces/cert-manager/deployments/"
	const admission = "/apis/admissionregistration.k8s.io/v1/"
	for _, path := range []string{
		crd + "certificates.cert-manager.io", crd + "certificaterequests.cert-manager.io",
		crd + "issuers.cert-manager.io", crd + "clusterissuers.cert-manager.io",
		crd + "orders.acme.cert-manager.io", crd + "challenges.acme.cert-manager.io",
		deploy + "cert-manager", deploy + "cert-manager-cainjector", deploy + "cert-manager-webhook",
		admission + "validatingwebhookconfigurations/cert-manager-webhook",
		admission + "mutatingwebhookconfigurations/cert-manager-webhook",
	} {
		obj, err := r.object(path)
		if err != nil {
			return p, err
		}
		if obj != nil {
			p.blocked("Existing cert-manager resources require recovery under their current owner.")
			return p, nil
		}
	}
	var version struct{ Major, Minor string }
	if err := r.get("/version", &version); err != nil {
		return p, err
	}
	minor, err := strconv.Atoi(strings.TrimSuffix(version.Minor, "+"))
	if version.Major != "1" || err != nil || minor < 33 || minor > 36 {
		p.blocked("This catalog release covers Kubernetes 1.33 through 1.36.")
		return p, nil
	}
	var nodes list
	if err := r.get("/api/v1/nodes?limit=200", &nodes); err != nil {
		return p, err
	}
	var eligible int
	if nodes.Metadata.Continue != "" {
		p.blocked("The node inventory is incomplete.")
		return p, nil
	}
	for _, node := range nodes.Items {
		if node.Spec.Unschedulable {
			continue
		}
		eligible++
		platform := node.Status.NodeInfo
		for _, img := range entry.Images {
			if platform.OperatingSystem != "linux" || !slices.Contains(img.Architectures, platform.Architecture) {
				p.blocked("The catalog does not cover every schedulable node's platform.")
				return p, nil
			}
		}
	}
	if eligible == 0 {
		p.blocked("No schedulable node was observed.")
		return p, nil
	}
	p.Checks = append(p.Checks, Check{"Kubernetes compatibility", "1." + strconv.Itoa(minor)}, Check{"Linux node platforms", "All schedulable nodes covered by all five image indexes"})
	if standalone {
		p.State = "standalone-review"
		p.Owner = "Operator-managed standalone profile"
		p.Summary = "Render the verified dry-run Job for separate review. Inspect its report before considering a standalone installation."
		return p, nil
	}
	p.State = "review"
	p.Owner = "Flux after Git review"
	p.Summary = "Save the manifest under the active Flux path, include it in its kustomization, and review the Git diff with the repository owner before merging."
	p.Filename = "cert-manager.yaml"
	p.Manifest = idx.manifest
	return p, nil
}

func (p *Plan) fluxPreflight(r reader) (bool, error) {
	state, err := probe(r.ctx, kube.NewClients(r.base, r.client), "source.toolkit.fluxcd.io/v1/ocirepositories")
	if err != nil {
		return false, err
	}
	if state != "served" {
		p.blocked("Flux OCIRepository v1 is required for the pinned chart.")
		return false, nil
	}
	source, sourceState, err := p.inspect(r, "GitRepository flux-system/flux-system", fluxSource+defaultFlux+"/gitrepositories/flux-system")
	if err != nil {
		return false, err
	}
	ks, ksState, err := p.inspect(r, "Kustomization flux-system/flux-system", fluxKustomize+defaultFlux+"/kustomizations/flux-system")
	if err != nil {
		return false, err
	}
	if sourceState != "ready" || ksState != "ready" || source.Status.Artifact.Revision == "" || source.Status.Artifact.Revision != ks.Status.LastAppliedRevision {
		p.blocked("The default Flux source and Kustomization must both be ready at the same revision.")
		return false, nil
	}
	p.Revision = ks.Status.LastAppliedRevision
	// A partial release can own resources before cert-manager's API advertises them.
	src, err := r.object(fluxSource + defaultFlux + "/ocirepositories/cert-manager")
	if err != nil {
		return false, err
	}
	if src != nil {
		p.blocked("The proposed OCIRepository name already exists. Inspect its Git owner.")
		return false, nil
	}
	var rels list
	if err := r.get(fluxHelm+"/helmreleases?limit=200", &rels); err != nil {
		return false, err
	}
	if rels.Items == nil || rels.Metadata.Continue != "" {
		p.blocked("The HelmRelease ownership inventory is incomplete.")
		return false, nil
	}
	for _, item := range rels.Items {
		if item.Metadata.Name == "cert-manager" || item.Spec.ReleaseName == "cert-manager" || item.Spec.Chart.Spec.Chart == "cert-manager" || item.Spec.ChartRef.Name == "cert-manager" {
			p.blocked("An existing cert-manager HelmRelease needs owner review.")
			return false, nil
		}
	}
	return true, nil
}
