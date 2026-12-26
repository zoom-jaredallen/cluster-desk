package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// imageSource is installation-owned. Never use a Kubernetes transport or
// credentials supplied by the caller for runtime image metadata.
type imageSource struct {
	host                     string
	namespaces, repositories []string
	transport                http.RoundTripper
	token                    string
}

var (
	imageTagPattern        = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	imageDigestPattern     = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	imageRepositoryPattern = regexp.MustCompile(`^[a-z0-9]+(([._]|__|-+|/)[a-z0-9]+)*$`)
)

const imageReadLimit = 2 << 20

func (s imageSource) permits(ns, repo string) bool {
	if !kube.Label(ns) || !slices.Contains(s.namespaces, ns) || len(repo) > 255 || !imageRepositoryPattern.MatchString(repo) {
		return false
	}
	for _, prefix := range s.repositories {
		if repo == prefix || strings.HasPrefix(repo, prefix+"/") {
			return true
		}
	}
	return false
}

func (s imageSource) read(ctx context.Context, repo, path, expected string) ([]byte, string, error) {
	invalid := kube.E(502, "Registry metadata is unavailable or invalid.")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+s.host+"/v2/"+repo+"/"+path, nil)
	if err != nil || req.URL.User != nil || req.URL.Host != s.host || s.host == "" {
		return nil, "", invalid
	}
	req.Header.Set("Accept", "application/json")
	if strings.HasPrefix(path, "manifests/") {
		req.Header.Set("Accept", strings.Join([]string{ociIndex, ociImage, dockerIndex, dockerImage}, ", "))
	}
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	c := http.Client{Transport: s.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, "", invalid
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, "", kube.E(403, "Registry access denied. Check the profile's read permission.")
	}
	if resp.StatusCode != 200 || resp.ContentLength > imageReadLimit {
		return nil, "", invalid
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, imageReadLimit+1))
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if err != nil || len(b) > imageReadLimit || len(b) == 0 {
		return nil, "", invalid
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(b))
	if expected != "" && expected != digest {
		return nil, "", kube.E(409, "Image digest changed. Refresh the image and review again.")
	}
	if header := resp.Header.Get("Docker-Content-Digest"); header != "" && header != digest {
		return nil, "", invalid
	}
	return b, digest, nil
}

func (s imageSource) resolve(parent context.Context, ns, repo, ref string) (imageEvidence, error) {
	var result imageEvidence
	if !s.permits(ns, repo) {
		return result, kube.E(403, "Image repository outside the approved scope.")
	}
	expected := ""
	if imageDigestPattern.MatchString(ref) {
		expected = ref
	} else if !imageTagPattern.MatchString(ref) {
		return result, kube.E(400, "Choose a valid tag or SHA-256 digest.")
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	data, digest, err := s.read(ctx, repo, "manifests/"+ref, expected)
	if err != nil {
		return result, err
	}
	var doc imageManifest
	if json.Unmarshal(data, &doc) != nil || doc.SchemaVersion != 2 || doc.ArtifactType != "" {
		return result, invalidPlatform()
	}
	result, err = doc.platforms(ctx, s, repo)
	if err != nil {
		return imageEvidence{}, err
	}
	result.digest = digest
	return result, nil
}
