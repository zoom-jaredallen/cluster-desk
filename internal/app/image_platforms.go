package app

import (
	"context"
	"slices"

	"clusterdesk.local/clusterdesk/internal/kube"
	strict "sigs.k8s.io/json"
)

const (
	ociIndex    = "application/vnd.oci.image.index.v1+json"
	ociImage    = "application/vnd.oci.image.manifest.v1+json"
	dockerIndex = "application/vnd.docker.distribution.manifest.list.v2+json"
	dockerImage = "application/vnd.docker.distribution.manifest.v2+json"
)

type imagePlatform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}
type imageDescriptor struct {
	MediaType    string         `json:"mediaType"`
	Digest       string         `json:"digest"`
	Size         int            `json:"size"`
	Platform     *imagePlatform `json:"platform"`
	ArtifactType string         `json:"artifactType"`
}
type imageManifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	MediaType     string            `json:"mediaType"`
	ArtifactType  string            `json:"artifactType"`
	Manifests     []imageDescriptor `json:"manifests"`
	Config        imageDescriptor   `json:"config"`
}
type imageEvidence struct {
	digest     string
	children   []string
	platforms  []string
	incomplete bool
}

// A container runtime may report the selected index child in its image ID.
func (e imageEvidence) matchesRuntime(digest string) bool {
	return digest != "" && (digest == e.digest || slices.Contains(e.children, digest))
}

func invalidPlatform() error { return kube.E(502, "Unsupported or invalid image metadata.") }
func knownImagePlatform(os, arch string) bool {
	return os != "unknown" && arch != "unknown" && kube.Label(os) && kube.Label(arch)
}

func (e *imageEvidence) add(p *imagePlatform) {
	if p == nil || !knownImagePlatform(p.OS, p.Architecture) {
		e.incomplete = true
		return
	}
	if p.OS == "linux" && !slices.Contains(e.platforms, p.Architecture) {
		e.platforms = append(e.platforms, p.Architecture)
	}
}
func (d imageManifest) platforms(ctx context.Context, s imageSource, repo string) (imageEvidence, error) {
	out := imageEvidence{platforms: []string{}}
	switch d.MediaType {
	case dockerIndex, ociIndex:
		if len(d.Manifests) == 0 || len(d.Manifests) > 256 {
			return out, invalidPlatform()
		}
		for _, item := range d.Manifests {
			if !imageDigestPattern.MatchString(item.Digest) || item.Size <= 0 {
				return out, invalidPlatform()
			}
			if item.ArtifactType != "" || item.MediaType != ociImage && item.MediaType != dockerImage {
				out.incomplete = true
				continue
			}
			out.add(item.Platform)
			if item.Platform != nil && item.Platform.OS == "linux" && knownImagePlatform(item.Platform.OS, item.Platform.Architecture) {
				out.children = append(out.children, item.Digest)
			}
		}
		slices.Sort(out.platforms)
	case ociImage, dockerImage:
		// Only image configuration is permitted here. No layer descriptors or
		// descriptor URLs are used to construct requests.
		c := d.Config
		if (c.MediaType != "application/vnd.oci.image.config.v1+json" && c.MediaType != "application/vnd.docker.container.image.v1+json") || !imageDigestPattern.MatchString(c.Digest) || c.Size < 1 || c.Size > imageReadLimit {
			return out, invalidPlatform()
		}
		b, _, err := s.read(ctx, repo, "blobs/"+c.Digest, c.Digest)
		if err != nil {
			return out, err
		}
		var p imagePlatform
		issues, err := strict.UnmarshalStrict(b, &p, strict.DisallowDuplicateFields)
		if len(b) != c.Size || err != nil || len(issues) != 0 {
			return out, invalidPlatform()
		}
		out.add(&p)
	default:
		return out, invalidPlatform()
	}
	return out, nil
}
