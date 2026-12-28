package app

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	strict "sigs.k8s.io/json"
)

const promotionDescriptorTTL = 2 * time.Minute
const promotionFederationExport = "/api/v1/federation/export"

type promotionDescriptor struct {
	SourceID         string             `json:"sourceId"`
	Namespace        string             `json:"namespace"`
	Name             string             `json:"name"`
	UID              string             `json:"uid"`
	ResourceVersion  string             `json:"resourceVersion"`
	Container        string             `json:"container"`
	Image            string             `json:"image"`
	IndexDigest      string             `json:"indexDigest"`
	Platforms        []string           `json:"platforms"`
	RequiredBindings []promotionBinding `json:"requiredBindings,omitempty"`
	DestinationID    string             `json:"destinationId"`
	ExpiresAt        string             `json:"expiresAt"`
	Proof            string             `json:"proof"`
}

type promotionEvidence struct {
	// Each platform digest was directly read from the registry and its
	// configuration was checked independently of the index descriptor.
	Platforms map[string]string
}

func promotionProof(d promotionDescriptor) string {
	d.Proof = ""
	return lbToken([]any{"promotion-descriptor-v1", d})
}

func validPromotionDescriptor(d promotionDescriptor, source, destination string, now time.Time, local bool) bool {
	expiry, err := time.Parse(time.RFC3339, d.ExpiresAt)
	_, proofErr := hex.DecodeString(d.Proof)
	ref, valid := parseUpdateImage(d.Image)
	if !valid || ref.digest == "" || ref.digest != d.IndexDigest || !kube.Label(d.SourceID) ||
		d.SourceID != source || d.DestinationID != destination || !kube.Label(d.Namespace) ||
		!validPromotionTarget(d.Name, d.UID, d.Container) || d.ResourceVersion == "" || len(d.ResourceVersion) > 128 ||
		len(d.Platforms) == 0 || len(d.Platforms) > 16 || err != nil || !now.Before(expiry) ||
		expiry.After(now.Add(promotionDescriptorTTL+10*time.Second)) || !validPromotionBindings(d.RequiredBindings) || len(d.Proof) != 64 || proofErr != nil {
		return false
	}
	if !slices.IsSorted(d.Platforms) || len(slices.Compact(slices.Clone(d.Platforms))) != len(d.Platforms) {
		return false
	}
	for _, arch := range d.Platforms {
		if !knownImagePlatform("linux", arch) {
			return false
		}
	}
	// Remote receipts are never accepted from a browser. The directly
	// authenticated, audience-bound peer response is the trust boundary.
	return !local || subtle.ConstantTimeCompare([]byte(promotionProof(d)), []byte(d.Proof)) == 1
}

func promotionDescriptorRevision(d promotionDescriptor) string {
	d.ExpiresAt, d.Proof = "", ""
	return sgDigest(d)
}

func (e *promotionEngine) export(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	s := e.server
	if !s.promotionAccess(r) {
		return kube.E(403, "Promotion export requires source administrator authority.")
	}
	local, err := s.fleetLocal()
	if err != nil {
		return err
	}
	var in promotionInput
	if r.Method == http.MethodGet {
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(query) != 4 {
			return kube.E(400, "Choose one source namespace, Deployment UID and container.")
		}
		for _, name := range []string{"namespace", "name", "uid", "container"} {
			if len(query[name]) != 1 {
				return kube.E(400, "Choose one source namespace, Deployment UID and container.")
			}
		}
		if s.fleetAudience(r) == "" {
			return kube.E(403, "Promotion export requires an authenticated peer with export scope.")
		}
		in = promotionInput{SourceNamespace: query.Get("namespace"), SourceName: query.Get("name"),
			SourceUID: query.Get("uid"), SourceContainer: query.Get("container"), DestinationID: s.fleetAudience(r)}
	} else {
		if r.URL.RawQuery != "" {
			return kube.E(400, "Unexpected promotion export query options.")
		}
		if err := decodeLimit(w, r, &in, 4096); err != nil {
			return err
		}
		if in.SourceNamespace == "" {
			in.SourceNamespace = r.PathValue("ns")
		}
		if in.SourceNamespace != r.PathValue("ns") || in.SourceID != "" && in.SourceID != local.ID ||
			in.Name != "" || in.UID != "" || in.Container != "" || in.ReverseOf != "" || in.ReviewID != "" || in.RequestID != "" || in.Confirmation != "" {
			return kube.E(400, "The export selection must match the source namespace and installation.")
		}
		if in.DestinationID != local.ID {
			sites, err := s.fleetSites(r)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(sites, func(site fleetSite) bool { return site.ID == in.DestinationID }) {
				return kube.E(400, "Choose an enrolled destination installation.")
			}
		}
	}
	d, err := e.liveExport(r, h, local.ID, in)
	if err != nil {
		return err
	}
	created(w, d.Name)
	if r.Method == http.MethodPost {
		e.server.promotionActivity(r, w, d.Namespace, d.Name, "promotion export")
	}
	w.Header().Set("Cache-Control", "no-store")
	output(w, http.StatusOK, d)
	return nil
}

func (e *promotionEngine) liveExport(r *http.Request, h *http.Client, localID string, in promotionInput) (promotionDescriptor, error) {
	var out promotionDescriptor
	if !e.server.promotionAccess(r) {
		return out, kube.E(403, "Promotion export requires source administrator authority.")
	}
	if !kube.Label(in.SourceNamespace) || !kube.Label(in.DestinationID) || !validPromotionTarget(in.SourceName, in.SourceUID, in.SourceContainer) {
		return out, kube.E(400, "Choose a source Deployment, container and destination installation.")
	}
	q, err := e.connect(r, h, in.SourceNamespace, localID)
	if err != nil {
		return out, err
	}
	t := client.ImageTarget{Name: in.SourceName, UID: in.SourceUID, Container: in.SourceContainer}
	dep, err := q.deployment(t)
	if err != nil {
		return out, err
	}
	image := (proposalLive{dep: dep}).image(t.Container)
	ref, ok := parseUpdateImage(image)
	if !ok || ref.digest == "" {
		return out, kube.E(409, "The source must run an immutable, verified image digest.")
	}
	bindings, err := requiredPromotionBindings(dep, t.Container)
	if err != nil {
		return out, err
	}
	evidence, err := q.registryEvidence(ref, nil)
	if err != nil {
		return out, err
	}
	if err := q.knownGood(dep, t.Container, image, evidence); err != nil {
		return out, err
	}
	// Confirm this exact revision was still live after registry and Pods
	// were checked. A rollout could have started while those reads ran.
	again, err := q.deployment(t)
	if err != nil {
		return out, err
	}
	if again.ResourceVersion != dep.ResourceVersion {
		return out, kube.E(409, "The source revision changed during verification. Select it again.")
	}
	if err := q.recheckNamespace(false); err != nil {
		return out, err
	}
	platforms := make([]string, 0, len(evidence.Platforms))
	for arch := range evidence.Platforms {
		platforms = append(platforms, arch)
	}
	sort.Strings(platforms)
	out = promotionDescriptor{SourceID: localID, Namespace: q.ns, UID: t.UID, Name: t.Name, Container: t.Container,
		Image: image, IndexDigest: ref.digest, Platforms: platforms, RequiredBindings: bindings, DestinationID: in.DestinationID,
		ResourceVersion: dep.ResourceVersion, ExpiresAt: time.Now().UTC().Add(promotionDescriptorTTL).Format(time.RFC3339)}
	out.Proof = promotionProof(out)
	return out, nil
}

func (q *promotionSession) source(in promotionInput) (promotionDescriptor, error) {
	var d promotionDescriptor
	local := q.siteID == in.SourceID
	var err error
	if local {
		d, err = q.engine.liveExport(q.r, q.http, q.siteID, in)
	} else {
		query := url.Values{"namespace": {in.SourceNamespace}, "name": {in.SourceName}, "uid": {in.SourceUID}, "container": {in.SourceContainer}}
		err = q.engine.server.fleetRemote(q.r, in.SourceID, promotionFederationExport+"?"+query.Encode(), &d)
	}
	if err != nil {
		return d, err
	}
	if !validPromotionDescriptor(d, in.SourceID, q.siteID, time.Now(), local) ||
		d.Namespace != in.SourceNamespace || d.Name != in.SourceName || d.UID != in.SourceUID || d.Container != in.SourceContainer {
		return promotionDescriptor{}, kube.E(409, "The source returned expired or mismatched promotion evidence.")
	}
	return d, nil
}

func (q *promotionSession) registryProfile(ref updateImageReference) (imageProfileConfig, error) {
	profiles, err := q.engine.server.imageProfiles(q.ns)
	if err != nil {
		return imageProfileConfig{}, err
	}
	for _, p := range profiles {
		rules := imageSource{namespaces: p.Namespaces, repositories: p.Repositories}
		if canonicalUpdateRegistry(p.Host) == ref.host && rules.permits(q.ns, ref.repository) {
			return p, nil
		}
	}
	return imageProfileConfig{}, kube.E(403, "No approved registry profile can verify this repository in the namespace.")
}

func (q *promotionSession) registryEvidence(ref updateImageReference, required []string) (promotionEvidence, error) {
	profile, err := q.registryProfile(ref)
	if err != nil {
		return promotionEvidence{}, err
	}
	src, err := profile.source(q.engine.server.ImageRegistryDir)
	if err != nil {
		return promotionEvidence{}, err
	}
	return readPromotionEvidence(q.ctx, src, q.ns, ref, required)
}

func readPromotionEvidence(parent context.Context, src imageSource, ns string, ref updateImageReference, required []string) (promotionEvidence, error) {
	out := promotionEvidence{Platforms: map[string]string{}}
	ctx, cancel := context.WithTimeout(parent, imageReadTimeout)
	defer cancel()
	response, err := src.fetch(ctx, ref.repository, "manifests/"+ref.digest, ref.digest)
	if err != nil {
		return out, err
	}
	var doc imageManifest
	problems, err := strict.UnmarshalStrict(response.body, &doc, strict.DisallowDuplicateFields)
	if err != nil || len(problems) > 0 || doc.SchemaVersion != 2 || doc.ArtifactType != "" {
		return out, invalidPlatform()
	}
	content, _, _ := mime.ParseMediaType(response.headers.Get("Content-Type"))
	switch content {
	case ociIndex, dockerIndex, dockerImage, ociImage:
		if doc.MediaType != "" && doc.MediaType != content {
			return out, invalidPlatform()
		}
		doc.MediaType = content
	}
	switch doc.MediaType {
	case ociImage, dockerImage:
		single, err := doc.platforms(ctx, src, ref.repository)
		if err != nil {
			return out, err
		}
		if len(single.platforms) == 1 {
			out.Platforms[single.platforms[0]] = ref.digest
		}
	case ociIndex, dockerIndex:
		if len(doc.Manifests) == 0 || len(doc.Manifests) > 256 {
			return out, invalidPlatform()
		}
		checked := 0
		candidates := map[string]string{}
		for _, item := range doc.Manifests {
			p := item.Platform
			if p == nil || item.ArtifactType != "" || p.OS != "linux" || !knownImagePlatform(p.OS, p.Architecture) ||
				(item.MediaType != ociImage && item.MediaType != dockerImage) || len(required) > 0 && !slices.Contains(required, p.Architecture) {
				continue
			}
			if !imageDigestPattern.MatchString(item.Digest) || item.Size < 1 {
				return out, invalidPlatform()
			}
			if old, exists := candidates[p.Architecture]; exists {
				// The current platform contract carries one unambiguous
				// digest per architecture. Variants need a separate review.
				if old != item.Digest {
					candidates[p.Architecture] = ""
					delete(out.Platforms, p.Architecture)
				}
				continue
			}
			candidates[p.Architecture] = item.Digest
			checked++
			if checked > 16 {
				return out, invalidPlatform()
			}
			child, err := src.resolve(ctx, ns, ref.repository, item.Digest)
			if err != nil {
				return out, err
			}
			if len(child.children) != 0 || !slices.Equal(child.platforms, []string{p.Architecture}) {
				return out, invalidPlatform()
			}
			out.Platforms[p.Architecture] = item.Digest
		}
	default:
		return out, invalidPlatform()
	}
	if len(out.Platforms) == 0 {
		return out, kube.E(409, "No compatible Linux platform manifest could be verified.")
	}
	return out, nil
}

func (q *promotionSession) knownGood(dep *apps.Deployment, container, image string, evidence promotionEvidence) error {
	if rolloutDeployment(dep).Health != "Ready" {
		return kube.E(409, "Wait for the selected Deployment revision to be ready.")
	}
	if err := q.runtime(dep, container, image, evidence); err != nil {
		return diagnosticReadError(err, "Could not verify the selected Deployment's running image and node platform.")
	}
	return nil
}

func (q *promotionSession) deployment(t client.ImageTarget) (*apps.Deployment, error) {
	if err := q.updates.require("apps", "deployments", "get", t.Name); err != nil {
		return nil, err
	}
	d, err := q.updates.imageDeployment(t)
	if err != nil {
		return nil, err
	}
	if d.ResourceVersion == "" || d.Generation < 1 {
		return nil, kube.E(409, "Deployment revision evidence is incomplete.")
	}
	return d, nil
}

func promotionError(err error, fallback string) string {
	var upstream *kube.Error
	if errors.As(err, &upstream) {
		return upstream.Message
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "Promotion verification timed out. Refresh and try again."
	}
	return fallback
}

func (q *promotionSession) recheckNamespace(write bool) error {
	n, err := q.updates.core.Namespaces().Get(q.ctx, q.ns, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "Namespace unavailable.")
	}
	if !storageIdentity(n, "", q.ns) || string(n.UID) != q.updates.namespaceID || n.DeletionTimestamp != nil || n.Status.Phase != "Active" {
		return kube.E(409, "The namespace identity changed. Reopen the target.")
	}
	if write && policyNamespaceProtected(n) {
		return kube.E(403, "This namespace is protected from promotion writes.")
	}
	return nil
}

func validPromotionTarget(name, uid, container string) bool {
	return validImageUpdateTarget(client.ImageTarget{Name: name, UID: uid, Container: container}) &&
		strings.TrimSpace(uid) == uid && !strings.ContainsAny(uid, "/?#\t\r\n")
}
