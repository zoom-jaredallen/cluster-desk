package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"encoding/json"
	"slices"
)

const (
	ociIndex    = "application/vnd.oci.image.index.v1+json"
	ociImage    = "application/vnd.oci.image.manifest.v1+json"
	dockerIndex = "application/vnd.docker.distribution.manifest.list.v2+json"
	dockerImage = "application/vnd.docker.distribution.manifest.v2+json"
)

type imagePlatform struct{ OS, Architecture string }
type imageDescriptor struct {
	MediaType, Digest string
	Size              int
	Platform          *imagePlatform
}
type imageManifest struct {
	SchemaVersion           int
	MediaType, ArtifactType string
	Manifests               []imageDescriptor
	Config                  imageDescriptor
}
type imageEvidence struct {
	digest     string
	platforms  []string
	incomplete bool
}

func invalidPlatform() error { return kube.E(502, "Unsupported or invalid image metadata.") }
func (e *imageEvidence) add(p *imagePlatform) {
	if p == nil || p.OS == "" || p.OS == "unknown" || p.Architecture == "unknown" || !kube.Label(p.Architecture) {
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
			if item.MediaType != ociImage && item.MediaType != dockerImage {
				out.incomplete = true
				continue
			}
			out.add(item.Platform)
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
		if len(b) != c.Size || json.Unmarshal(b, &p) != nil {
			return out, invalidPlatform()
		}
		out.add(&p)
	default:
		return out, invalidPlatform()
	}
	return out, nil
}
