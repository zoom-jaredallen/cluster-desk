package app

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	discovery "k8s.io/api/apidiscovery/v2"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	strict "sigs.k8s.io/json"
)

// Only an operator with the separate qualification key can attest an offline
// double render and controller parity. Never execute Helm in the web server.
const qualificationFormat = "clusterdesk/k3s-private-install-v1"

var qualificationDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

type installationSnapshot struct {
	FluxControllers string `json:"fluxControllers,omitempty"`
	Kubernetes      string `json:"kubernetes"`
	Capabilities    string `json:"capabilities"`
}

type installationQualification struct {
	Format       string               `json:"format"`
	Grant        applicationApproval  `json:"grant"`
	RootDigest   string               `json:"rootDigest"`
	RootRevision int                  `json:"rootRevision"`
	Release      string               `json:"release"`
	Archive      string               `json:"archive"`
	Values       string               `json:"values"`
	Installer    string               `json:"installer"`
	Snapshot     installationSnapshot `json:"snapshot"`
	Renderer     string               `json:"renderer"`
}

func applicationStem(cluster, ns string, in client.ApplicationIntent) string {
	return a.Digest([]any{cluster, ns, in.Package, in.Profile})[7:]
}

func readApprovalFile(root *os.Root, name string, max int64) []byte {
	info, err := root.Stat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > max {
		return nil
	}
	f, err := root.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) > max {
		return nil
	}
	return b
}

// The same sorted group/version and kind inventory is passed to the isolated
// renderer. A partial, stale or legacy discovery response cannot establish it.
func installationCapabilities(ctx context.Context, k *kube.Clients) (installationSnapshot, error) {
	var snapshot installationSnapshot
	unavailable := kube.E(503, "Cannot verify current Kubernetes installation capabilities")
	core, err := k.CoreV1()
	if err != nil {
		return snapshot, unavailable
	}
	rest := core.RESTClient()
	raw, err := rest.Get().AbsPath("/version").DoRaw(ctx)
	var version struct {
		GitVersion string `json:"gitVersion"`
	}
	if err != nil || json.Unmarshal(raw, &version) != nil || !strings.Contains(version.GitVersion, "+k3s") {
		return snapshot, unavailable
	}
	var caps []string
	for _, path := range []string{"/api", "/apis"} {
		data, err := rest.Get().AbsPath(path).SetHeader("Accept", "application/json;g=apidiscovery.k8s.io;v=v2;as=APIGroupDiscoveryList").DoRaw(ctx)
		var list discovery.APIGroupDiscoveryList
		if err != nil || json.Unmarshal(data, &list) != nil || list.Kind != "APIGroupDiscoveryList" || list.APIVersion != "apidiscovery.k8s.io/v2" || len(list.Items) == 0 {
			return snapshot, unavailable
		}
		for _, group := range list.Items {
			if len(group.Versions) == 0 {
				return snapshot, unavailable
			}
			for _, v := range group.Versions {
				if v.Freshness != "Current" || v.Version == "" {
					return snapshot, unavailable
				}
				gv := strings.TrimPrefix(group.Name+"/"+v.Version, "/")
				caps = append(caps, gv)
				// Some custom metrics adapters advertise a current version but
				// enumerate their metrics only on the version discovery URL.
				if len(v.Resources) == 0 {
					if path != "/apis" || gv != "custom.metrics.k8s.io/v1beta1" {
						return snapshot, unavailable
					}
					raw, err := rest.Get().AbsPath("/apis/custom.metrics.k8s.io/v1beta1").DoRaw(ctx)
					var metrics meta.APIResourceList
					if err != nil || len(raw) > 8<<20 || json.Unmarshal(raw, &metrics) != nil || metrics.Kind != "APIResourceList" || metrics.GroupVersion != gv || len(metrics.APIResources) == 0 {
						return snapshot, unavailable
					}
					for _, metric := range metrics.APIResources {
						if metric.Kind != "MetricValueList" {
							return snapshot, unavailable
						}
					}
					caps = append(caps, gv+"/MetricValueList")
				}
				for _, r := range v.Resources {
					if r.ResponseKind != nil && r.ResponseKind.Kind != "" {
						caps = append(caps, gv+"/"+r.ResponseKind.Kind)
					}
				}
			}
		}
	}
	slices.Sort(caps)
	if !slices.Contains(caps, "v1/Service") || !slices.Contains(caps, "apps/v1/Deployment") || !slices.Contains(caps, "helm.cattle.io/v1/HelmChart") {
		return snapshot, unavailable
	}
	return installationSnapshot{Kubernetes: version.GitVersion, Capabilities: a.Digest(slices.Compact(caps))}, nil
}

// Reopen every file on both review and confirm. Bind the exact signed record
// to the review ticket, including the renderer identity and source revision.
func (s *Server) qualifiedInput(p preparedApplication, in client.ApplicationIntent, snapshot installationSnapshot) (controllerInput, string, error) {
	denied := kube.E(409, "No matching controller qualification for these inputs. Recheck the private installation policy.")
	var empty controllerInput
	key, err := hex.DecodeString(s.ApplicationQualificationKey)
	if err != nil || len(key) != ed25519.PublicKeySize || p.grant.Pin != in.Package || p.grant.Profile != in.Profile || p.grant.Signer != p.source.Signer || p.source.RootRevision < 1 || p.source.RootDigest == "" {
		return empty, "", denied
	}
	if p.previous != nil {
		update := p.source.Equivalent
		if !s.PreviewEquivalent || update == nil || p.previous.previous != nil || update.Values != "sha256:"+deskDigest(p.values) || p.archiveDigest != "sha256:"+deskDigest(update.Archive) || p.grant.RenderDigest != "sha256:"+deskDigest(p.render) {
			return empty, "", denied
		}
		prior := *p.previous
		prior.values = p.values
		baseline := in
		baseline.Package = prior.grant.Pin
		input, proof, err := s.qualifiedInput(prior, baseline, snapshot)
		if err != nil || input.image != "docker.io/rancher/klipper-helm@sha256:e2289066485f0bd74730401d3fbd91f6918c5e5bd100943aa743b6f39dfc3019" {
			return empty, "", denied
		}
		input.archive = update.Archive
		return input, deskDigest([]byte(a.Digest([]any{proof, p.source, p.grant, p.archiveDigest, update.Proof}))), nil
	}
	q, data, archive, err := s.readSignedQualification(p.grant, in)
	if err != nil {
		return empty, "", denied
	}
	grant := q.Grant
	if len(grant.Provision) > 0 {
		var ok bool
		grant, ok = s.bindProvisioned(grant)
		if !ok {
			return empty, "", denied
		}
	}
	if a.Digest(grant) != a.Digest(p.grant) || q.RootDigest != p.source.RootDigest || q.RootRevision != p.source.RootRevision || q.Snapshot != snapshot || q.Archive != p.archiveDigest || q.Values != "sha256:"+deskDigest(p.values) || q.Grant.RenderDigest != "sha256:"+deskDigest(p.render) {
		return empty, "", denied
	}
	return controllerInput{archive: archive, image: q.Installer}, deskDigest(data), nil
}

// Staging resources and applying Helm require the same trusted namespace
// policy. Only qualifiedInput can return an executable controller input.
func (s *Server) readSignedQualification(g applicationApproval, in client.ApplicationIntent) (installationQualification, []byte, []byte, error) {
	var q installationQualification
	denied := kube.E(409, "Check the signed installation approval.")
	key, err := hex.DecodeString(s.ApplicationQualificationKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return q, nil, nil, denied
	}
	root, err := os.OpenRoot(s.ApplicationPolicyDir)
	if err != nil {
		return q, nil, nil, denied
	}
	defer root.Close()
	stem := applicationStem(g.Cluster, g.Namespace, in)
	if g.Variant {
		if !qualificationDigest.MatchString(g.IntentDigest) {
			return q, nil, nil, denied
		}
		stem += "." + g.IntentDigest[7:]
	}
	data := readApprovalFile(root, stem+".qualification.json", 96<<10)
	sig := readApprovalFile(root, stem+".qualification.sig", ed25519.SignatureSize)
	if len(data) == 0 || !ed25519.Verify(key, data, sig) {
		return q, nil, nil, denied
	}
	problems, err := strict.UnmarshalStrict(data, &q)
	if err != nil || len(problems) > 0 || !q.validController() || !qualificationDigest.MatchString(q.Renderer) || q.Release != in.Name {
		return q, nil, nil, denied
	}
	archive := readApprovalFile(root, stem+".tgz", 512<<10)
	if len(archive) == 0 || "sha256:"+deskDigest(archive) != q.Archive {
		return q, nil, nil, denied
	}
	return q, data, archive, nil
}
