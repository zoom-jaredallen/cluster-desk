package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"github.com/blang/semver/v4"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/component-helpers/scheduling/corev1/nodeaffinity"
)

const updateCheckLimit = 20
const updateBatchLimit = 10

type candidateInput struct {
	policy, current, explicit string
	tags                      []string
	prerelease                bool
}

type candidateDecision struct {
	reference, change string
}

func imageVersion(tag string) (semver.Version, bool) {
	version, err := semver.Parse(strings.TrimPrefix(tag, "v"))
	return version, err == nil
}

// Opaque tags have no implicit ordering. Rechecking the same tag allows
// a moved digest to be shown without presenting it as a version upgrade.
func selectCandidate(in candidateInput) candidateDecision {
	if in.policy == "explicit" {
		return candidateDecision{in.explicit, "selected"}
	}
	out := candidateDecision{in.current, "unchanged"}
	current, ok := imageVersion(in.current)
	if !ok || in.policy == "pinned" {
		return out
	}
	best := current
	for _, tag := range in.tags {
		version, valid := imageVersion(tag)
		if !valid || !in.prerelease && len(version.Pre) != 0 || version.Major != current.Major ||
			in.policy == "patch" && version.Minor != current.Minor || !version.GT(best) {
			continue
		}
		best = version
		out = candidateDecision{tag, "version"}
	}
	return out
}

type updateImageReference struct {
	host, repository, tag, digest string
}

// Docker Hub shorthand has a well-defined repository namespace. The
// configured profile still supplies the only HTTPS address contacted.
func parseUpdateImage(raw string) (updateImageReference, bool) {
	var out updateImageReference
	if len(raw) > 512 || raw == "" {
		return out, false
	}
	name, digest, pinned := strings.Cut(raw, "@")
	if pinned && !imageDigestPattern.MatchString(digest) {
		return out, false
	}
	out.digest = digest
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		out.tag, name = name[i+1:], name[:i]
		if !imageTagPattern.MatchString(out.tag) {
			return out, false
		}
	}
	out.host, out.repository = "docker.io", name
	if first, rest, hasPath := strings.Cut(name, "/"); hasPath && (strings.ContainsAny(first, ".:") || first == "localhost") {
		out.host, out.repository = canonicalUpdateRegistry(first), rest
	}
	if out.host == "docker.io" && !strings.Contains(out.repository, "/") {
		out.repository = "library/" + out.repository
	}
	if out.tag == "" && out.digest == "" {
		out.tag = "latest"
	}
	return out, validImageHost(out.host) && len(out.repository) <= 255 && imageRepositoryPattern.MatchString(out.repository)
}

func canonicalUpdateRegistry(host string) string {
	if host == "index.docker.io" || host == "registry-1.docker.io" {
		return "docker.io"
	}
	return host
}

func updateOwner(dep *apps.Deployment) (string, string) {
	if owner := fluxOwner(dep.Labels); owner != "" && proposalExclusive(dep) {
		return "flux", owner
	}
	if len(dep.OwnerReferences) > 0 || k3sManaged(dep.ObjectMeta) || externallyManaged(dep.ObjectMeta) {
		return "external", "Manage this image through the workload's owning controller or release."
	}
	return "standalone", ""
}

func imageUpdateItem(dep *apps.Deployment, target client.ImageTarget) client.ImageCandidate {
	out := client.ImageCandidate{Target: target, Change: "unknown", State: "unchecked"}
	out.Component = client.ComponentSpec{
		Id: sgDigest([]string{target.UID, target.Container}), Name: target.Name,
		Kind: "Deployment", Container: target.Container, UID: target.UID,
	}
	if dep == nil {
		return out
	}
	out.Component.ResourceVersion = dep.ResourceVersion
	out.Owner, out.Reason = updateOwner(dep)
	if out.Owner == "flux" {
		out.Reason = "Owned by Flux Kustomization " + out.Reason + "."
	}
	out.Component.Owner = out.Owner
	raw := (proposalLive{dep: dep}).image(target.Container)
	if ref, ok := parseUpdateImage(raw); ok {
		out.Component.Image, out.PreviousImage = raw, raw
		out.Component.Repository, out.Target.Repository = ref.repository, ref.repository
		out.Component.Digest, out.CurrentDigest, out.CurrentTag = ref.digest, ref.digest, ref.tag
	}
	return out
}

func (q *imageUpdateSession) imageDeployment(target client.ImageTarget) (*apps.Deployment, error) {
	dep, err := q.deployments.Get(q.ctx, target.Name, meta.GetOptions{})
	if err != nil {
		return nil, diagnosticReadError(err, "Deployment unavailable. Check access or refresh the selected workload.")
	}
	if !diagnosticIdentity(dep, q.ns, target.Name) || string(dep.UID) != target.UID || dep.DeletionTimestamp != nil ||
		(proposalLive{dep: dep}).image(target.Container) == "" {
		return nil, imageUpdateConflict()
	}
	return dep, nil
}

func validImageUpdateTarget(target client.ImageTarget) bool {
	if !storageValidName(target.Name) || target.UID == "" || len(target.UID) > 128 || !kube.Label(target.Container) ||
		target.Profile != "" && !kube.Label(target.Profile) ||
		target.Repository != "" && (len(target.Repository) > 255 || !imageRepositoryPattern.MatchString(target.Repository)) ||
		target.Route != "" && !storageValidName(target.Route) {
		return false
	}
	switch target.Policy {
	case "", "minor", "patch", "pinned":
		return target.Reference == "" || imageTagPattern.MatchString(target.Reference) || imageDigestPattern.MatchString(target.Reference)
	case "explicit":
		return imageTagPattern.MatchString(target.Reference) || imageDigestPattern.MatchString(target.Reference)
	}
	return false
}

func visibleImageProfile(profiles []imageProfileConfig, ns string, ref updateImageReference, id string) (imageProfileConfig, bool) {
	var match imageProfileConfig
	for _, profile := range profiles {
		gate := imageSource{namespaces: profile.Namespaces, repositories: profile.Repositories}
		if (id == "" || profile.ID == id) && canonicalUpdateRegistry(profile.Host) == ref.host && gate.permits(ns, ref.repository) {
			if match.ID != "" {
				return imageProfileConfig{}, false
			}
			match = profile
		}
	}
	return match, match.ID != ""
}

// All workers share only successful or failed observations from this
// request. Waiting workers don't start another provider call.
type updateLookup[T any] struct {
	mu     sync.Mutex
	values map[string]*updateLookupResult[T]
}
type updateLookupResult[T any] struct {
	done  chan struct{}
	value T
	err   error
}

func (c *updateLookup[T]) load(key string, get func() (T, error)) (T, error) {
	c.mu.Lock()
	if result := c.values[key]; result != nil {
		c.mu.Unlock()
		<-result.done
		return result.value, result.err
	}
	if c.values == nil {
		c.values = make(map[string]*updateLookupResult[T])
	}
	result := &updateLookupResult[T]{done: make(chan struct{})}
	c.values[key] = result
	c.mu.Unlock()
	result.value, result.err = get()
	close(result.done)
	return result.value, result.err
}

type imageCandidateChecks struct {
	*imageUpdateSession
	nodes     []*core.Node
	profiles  []imageProfileConfig
	source    updateLookup[imageSource]
	tags      updateLookup[[]string]
	manifests updateLookup[imageEvidence]
	runtimes  updateLookup[[]string]
}

func (q *imageUpdateSession) candidateChecks() (*imageCandidateChecks, error) {
	if err := q.require("apps", "deployments", "list", ""); err != nil {
		return nil, err
	}
	cfg, err := q.server.imageProfiles(q.ns)
	if err != nil {
		return nil, err
	}
	c := &imageCandidateChecks{imageUpdateSession: q, profiles: cfg}
	if len(cfg) == 0 || q.server.Mode == "managed" && !q.server.allNamespaceAdmin(q.r) {
		return c, nil
	}
	nodes, more, nodeErr := imageObservationPage[core.Node](q.ctx, q.clients, "", "", "nodes", "Node")
	if nodeErr == nil && !more {
		c.nodes = nodes
	}
	return c, nil
}

func updateRequiredPlatforms(dep *apps.Deployment, nodes []*core.Node) []string {
	spec := dep.Spec.Template.Spec
	required := nodeaffinity.GetRequiredNodeAffinity(&core.Pod{Spec: spec})
	var architectures []string
	for _, node := range nodes {
		fit, err := required.Match(node)
		if err != nil {
			return nil
		}
		if !fit || spec.NodeName != "" && spec.NodeName != node.Name {
			continue
		}
		os, arch := node.Status.NodeInfo.OperatingSystem, node.Status.NodeInfo.Architecture
		if os != "linux" || !knownImagePlatform(os, arch) || node.Labels[core.LabelOSStable] != os || node.Labels[core.LabelArchStable] != arch {
			return nil
		}
		architectures = append(architectures, arch)
	}
	// Exact OS and architecture selectors remain useful when the caller has
	// namespace-only scope. Ready/cordoned state is temporary, so include
	// every readable node matching hard placement constraints.
	if len(architectures) == 0 && nodes == nil && spec.NodeSelector[core.LabelOSStable] == "linux" {
		arch := spec.NodeSelector[core.LabelArchStable]
		if knownImagePlatform("linux", arch) {
			architectures = append(architectures, arch)
		}
	}
	slices.Sort(architectures)
	return slices.Compact(architectures)
}

func updatePlatformBlocker(required []string, evidence imageEvidence) string {
	if len(required) == 0 {
		return "Required Linux platforms are unknown. Verify node access and workload placement."
	}
	var missing []string
	for _, arch := range required {
		if !slices.Contains(evidence.platforms, arch) {
			missing = append(missing, "linux/"+arch)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	if evidence.incomplete {
		return "Registry platform evidence is incomplete for " + strings.Join(missing, ", ") + "."
	}
	return "Candidate does not support " + strings.Join(missing, ", ") + "."
}

func updateRegistryFailure(out *client.ImageCandidate, err error) {
	msg := "Registry metadata is unavailable. Check the profile and try again."
	var upstream *kube.Error
	var limited *imageRegistryLimit
	switch {
	case errors.As(err, &limited):
		msg, out.RetryAt = "Registry rate limit reached. Try again after the indicated time.", diagnosticStamp(limited.retryAt)
	case errors.Is(err, context.DeadlineExceeded):
		msg = "Registry metadata timed out. Try again."
	case errors.As(err, &upstream) && upstream.Code == http.StatusForbidden:
		msg = "Registry access denied. Check the profile's read permission."
	case upstream != nil && upstream.Code == http.StatusNotFound:
		msg = "The registry does not have the selected image metadata."
	}
	blockImageUpdate(out, msg)
}

func blockImageUpdate(out *client.ImageCandidate, message string) {
	out.State, out.Reason = "blocked", message
	if !slices.Contains(out.Blockers, message) {
		out.Blockers = append(out.Blockers, message)
	}
}

func (q *imageCandidateChecks) registryManifest(ctx context.Context, source imageSource, profile, repository, reference string) (imageEvidence, error) {
	return q.manifests.load(profile+"/"+repository+"@"+reference, func() (imageEvidence, error) {
		return source.resolve(ctx, q.ns, repository, reference)
	})
}

func (q *imageCandidateChecks) registryTags(ctx context.Context, source imageSource, profile, repository string) ([]string, error) {
	return q.tags.load(profile+"/"+repository, func() ([]string, error) {
		var tags []string
		cursor := ""
		for range 5 {
			page, next, err := source.tags(ctx, repository, cursor, imagePageSize)
			if err != nil {
				return nil, err
			}
			tags = append(tags, page.Tags...)
			if next == "" {
				return tags, nil
			}
			cursor = next
		}
		return nil, kube.E(409, "Tag inventory exceeds the version search limit. Select a specific tag or digest.")
	})
}

type imageCheckedCandidate struct {
	item      client.ImageCandidate
	dep       *apps.Deployment
	evidence  imageEvidence
	reference string
}

func (q *imageCandidateChecks) decide(dep *apps.Deployment, target client.ImageTarget, restoring bool) imageCheckedCandidate {
	out := imageUpdateItem(dep, target)
	row := imageCheckedCandidate{item: out, dep: dep}
	result := &row.item
	ref, ok := parseUpdateImage(out.Component.Image)
	if !ok || target.Repository != "" && target.Repository != ref.repository {
		blockImageUpdate(result, "Choose the workload's existing repository with a valid image reference.")
		return row
	}
	if target.Profile == "" {
		blockImageUpdate(result, "Select an authorized registry profile.")
		return row
	}
	cfg, ok := visibleImageProfile(q.profiles, q.ns, ref, target.Profile)
	if !ok {
		blockImageUpdate(result, "The registry profile does not allow this image repository.")
		return row
	}
	source, err := q.source.load(cfg.ID, func() (imageSource, error) { return cfg.source(q.server.ImageRegistryDir) })
	if err != nil {
		updateRegistryFailure(result, err)
		return row
	}
	now := time.Now()
	result.CheckedAt = diagnosticStamp(now)
	result.Provenance = "OCI distribution metadata from " + cfg.ID + ". Release support and advisory status unavailable."
	result.RequiredPlatforms = updateRequiredPlatforms(dep, q.nodes)
	ctx, cancel := context.WithTimeout(q.ctx, imageReadTimeout)
	defer cancel()

	policy := target.Policy
	if policy == "" {
		policy = "patch"
	}
	current := ref.tag
	if current == "" && (policy == "patch" || policy == "minor") {
		current = q.stackVersion(dep, *result)
		if current == "" {
			blockImageUpdate(result, "No verified version tag is recorded for this digest. Choose an explicit tag or digest.")
			return row
		}
		result.CurrentTag = current
	}
	if current == "" {
		current = ref.digest
	}
	input := candidateInput{policy: policy, current: current, explicit: target.Reference, prerelease: target.Prerelease != nil && *target.Prerelease}
	if _, ordered := imageVersion(current); ordered && (policy == "minor" || policy == "patch") {
		input.tags, err = q.registryTags(ctx, source, cfg.ID, ref.repository)
		if err != nil {
			var upstream *kube.Error
			if errors.As(err, &upstream) && upstream.Code == http.StatusConflict {
				blockImageUpdate(result, upstream.Message)
			} else {
				updateRegistryFailure(result, err)
			}
			return row
		}
		result.AvailableTags = slices.Clone(input.tags[:min(len(input.tags), 100)])
	}
	chosen := selectCandidate(input)
	if policy != "explicit" && target.Reference != "" && target.Reference != chosen.reference {
		blockImageUpdate(result, "The candidate version changed. Check the selected images again.")
		return row
	}
	row.reference = chosen.reference
	en, err := q.registryManifest(ctx, source, cfg.ID, ref.repository, chosen.reference)
	if err != nil {
		updateRegistryFailure(result, err)
		return row
	}
	row.evidence = en
	result.Platforms = en.platforms
	result.CandidateDigest = en.digest
	var tagSuffix string
	if !imageDigestPattern.MatchString(chosen.reference) && !restoring {
		result.CandidateTag, tagSuffix = chosen.reference, ":"+chosen.reference
	}
	// Stack drafts use the same repository@digest format as guided deployments.
	if dep.Labels[stackNameKey] != "" {
		tagSuffix = ""
	}
	prefix := strings.Split(strings.Split(out.Component.Image, "@")[0], "/")
	last := len(prefix) - 1
	prefix[last], _, _ = strings.Cut(prefix[last], ":")
	result.CandidateImage = strings.Join(prefix, "/") + tagSuffix + "@" + en.digest
	result.Change, result.State = chosen.change, "available"
	if !restoring {
		q.currentImage(ctx, source, ref, dep, result)
	}
	switch {
	case restoring:
		result.Change = "restore"
	case result.CurrentDigest == en.digest:
		result.Change, result.State = "unchanged", "current"
	case result.CurrentTag != "" && chosen.reference == result.CurrentTag && result.CurrentDigest != "":
		result.Change, result.Reason = "moved-tag", "This tag points to a different digest."
	case ref.tag != "" && chosen.reference == ref.tag:
		result.Change, result.Reason = "unverified", "The deployed digest is unknown."
	case chosen.change == "version":
		result.Reason = "A newer version is available within this policy."
	}
	if reason := updatePlatformBlocker(result.RequiredPlatforms, en); reason != "" {
		blockImageUpdate(result, reason)
	}
	if result.Owner == "external" {
		blockImageUpdate(result, "Use the workload's owning release or controller to change its image.")
	}
	return row
}

func (q *imageCandidateChecks) currentImage(ctx context.Context, source imageSource, ref updateImageReference, dep *apps.Deployment, row *client.ImageCandidate) {
	key := row.Target.UID + "/" + row.Target.Container
	live, err := q.runtimes.load(key, func() ([]string, error) {
		return q.runtimeDigests(dep, row.Target.Container, row.Component.Image)
	})
	if err != nil || len(live) == 0 {
		return
	}
	previous := ref.digest
	if previous == "" {
		previous = ref.tag
	}
	evidence, err := q.registryManifest(ctx, source, row.Target.Profile, ref.repository, previous)
	matches := err == nil && !slices.ContainsFunc(live, func(digest string) bool { return !evidence.matchesRuntime(digest) })
	if !matches {
		// For a mutable tag, an image ID shared by all current Pods may
		// still name an immutable manifest in the approved repository.
		// Distinct child IDs cannot identify their original index.
		if ref.digest != "" || slices.ContainsFunc(live, func(digest string) bool { return digest != live[0] }) {
			return
		}
		evidence, err = q.registryManifest(ctx, source, row.Target.Profile, ref.repository, live[0])
		if err != nil {
			return
		}
	}
	row.CurrentDigest, row.Component.Digest, row.RecoveryDigest = evidence.digest, evidence.digest, evidence.digest
}

// Use at most four simultaneous candidate resolutions. Each row projects its
// own workload identity even when registry observations are coalesced.
func (q *imageCandidateChecks) batch(targets []client.ImageTarget) []imageCheckedCandidate {
	rows := make([]imageCheckedCandidate, len(targets))
	var wg sync.WaitGroup
	for i := range min(len(targets), 4) {
		wg.Go(func() {
			for j := i; j < len(targets); j += 4 {
				target := targets[j]
				dep, err := q.imageDeployment(target)
				if err != nil {
					item := imageUpdateItem(nil, target)
					blockImageUpdate(&item, imageUpdateReadMessage(err))
					rows[j].item = item
					continue
				}
				rows[j] = q.decide(dep, target, false)
			}
		})
	}
	wg.Wait()
	return rows
}

func imageUpdateReadMessage(err error) string {
	var upstream *kube.Error
	if errors.As(err, &upstream) {
		return upstream.Message
	}
	return "Could not verify current deployment evidence."
}
