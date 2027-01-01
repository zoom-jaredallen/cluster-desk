package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	strict "sigs.k8s.io/json"
)

// imageSource is installation-owned. Never use a Kubernetes transport or
// credentials supplied by the caller for runtime image metadata.
type imageSource struct {
	host                     string
	namespaces, repositories []string
	transport                http.RoundTripper
	token                    string
	authEndpoint             *url.URL
	authService              string
}

var (
	imageTagPattern        = mustBoundedASCII(1, 128, `^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	imageDigestPattern     = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	imageRepositoryPattern = regexp.MustCompile(`^[a-z0-9]+(([._]|__|-+|/)[a-z0-9]+)*$`)
	imageBearerPattern     = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)
	imageAuthParam         = regexp.MustCompile(`^([A-Za-z]+)[ \t]*=[ \t]*"([^"\\]*)"$`)
)

const imageReadLimit = 2 << 20
const imageReadTimeout = 5 * time.Second

type imageRegistryLimit struct {
	retryAt time.Time
}

func (e *imageRegistryLimit) Error() string { return "Registry metadata rate limit reached." }
func (e *imageRegistryLimit) Unwrap() error { return kube.E(http.StatusTooManyRequests, e.Error()) }

func imageRetryTime(value string, now time.Time) time.Time {
	const maxDelay = 24 * time.Hour
	if n, err := strconv.ParseUint(value, 10, 32); err == nil {
		return now.Add(time.Duration(min(n, uint64(maxDelay/time.Second))) * time.Second)
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		if at.After(now.Add(maxDelay)) {
			return now.Add(maxDelay)
		}
		return at
	}
	return now.Add(time.Minute)
}

type imageResponse struct {
	body    []byte
	digest  string
	headers http.Header
}

func validImageBearer(token string) bool {
	return len(token) <= 8192 && imageBearerPattern.MatchString(token)
}

func imageRegistryUnavailable() error {
	return kube.E(502, "Registry metadata is unavailable or invalid.")
}
func imageRegistryDenied() error {
	return kube.E(403, "Registry access denied. Check the profile's read permission.")
}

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
	result, err := s.fetch(ctx, repo, path, expected)
	return result.body, result.digest, err
}

func (s imageSource) client() *http.Client {
	return &http.Client{Transport: s.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// fetch is used only on a request-local copy of the source. A token minted
// for this repository is reused for its config lookup and then discarded.
func (s *imageSource) fetch(ctx context.Context, repo, path, expected string) (imageResponse, error) {
	if !validImageHost(s.host) {
		return imageResponse{}, imageRegistryUnavailable()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+s.host+"/v2/"+repo+"/"+path, nil)
	if err != nil || req.URL.User != nil || req.URL.Host != s.host {
		return imageResponse{}, imageRegistryUnavailable()
	}
	req.Header.Set("Accept", "application/json")
	if strings.HasPrefix(path, "manifests/") {
		req.Header.Set("Accept", strings.Join([]string{ociIndex, ociImage, dockerIndex, dockerImage}, ", "))
	}
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	c := s.client()
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return imageResponse{}, ctx.Err()
		}
		return imageResponse{}, imageRegistryUnavailable()
	}
	if resp.StatusCode == http.StatusUnauthorized && s.token == "" && s.authEndpoint != nil {
		challenge := resp.Header.Values("WWW-Authenticate")
		resp.Body.Close()
		if err := s.exchange(ctx, c, repo, challenge); err != nil {
			return imageResponse{}, err
		}
		retry := req.Clone(ctx)
		retry.Header.Set("Authorization", "Bearer "+s.token)
		resp, err = c.Do(retry)
		if err != nil {
			if ctx.Err() != nil {
				return imageResponse{}, ctx.Err()
			}
			return imageResponse{}, imageRegistryUnavailable()
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return imageResponse{}, imageRegistryDenied()
	}
	if resp.StatusCode == http.StatusNotFound {
		return imageResponse{}, kube.E(404, "Image metadata was not found in this repository.")
	}
	limit := int64(imageReadLimit)
	if strings.HasPrefix(path, "tags/list?") {
		limit = imagePageBytes
	}
	b, err := imageReadBody(ctx, resp, limit)
	if err != nil {
		return imageResponse{}, err
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(b))
	if expected != "" && expected != digest {
		return imageResponse{}, kube.E(409, "Image digest changed. Refresh the image and review again.")
	}
	for _, header := range resp.Header.Values("Docker-Content-Digest") {
		if header != digest {
			return imageResponse{}, imageRegistryUnavailable()
		}
	}
	return imageResponse{b, digest, resp.Header}, nil
}

func imageReadBody(ctx context.Context, resp *http.Response, limit int64) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &imageRegistryLimit{retryAt: imageRetryTime(resp.Header.Get("Retry-After"), time.Now())}
	}
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit {
		return nil, imageRegistryUnavailable()
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || int64(len(b)) > limit || len(b) == 0 {
		return nil, imageRegistryUnavailable()
	}
	return b, nil
}

func (s *imageSource) exchange(ctx context.Context, c *http.Client, repo string, headers []string) error {
	scope := "repository:" + repo + ":pull"
	if !s.approvedChallenge(headers, scope) {
		return imageRegistryDenied()
	}
	endpoint := *s.authEndpoint
	endpoint.RawQuery = url.Values{"scope": {scope}, "service": {s.authService}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return imageRegistryUnavailable()
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return imageRegistryUnavailable()
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return imageRegistryDenied()
	}
	b, err := imageReadBody(ctx, resp, 64<<10)
	if err != nil {
		return err
	}
	var token struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	issues, err := strict.UnmarshalStrict(b, &token, strict.DisallowDuplicateFields)
	if err != nil || len(issues) != 0 || token.Token != "" && token.AccessToken != "" && token.Token != token.AccessToken {
		return imageRegistryUnavailable()
	}
	value := token.Token
	if value == "" {
		value = token.AccessToken
	}
	if !validImageBearer(value) {
		return imageRegistryUnavailable()
	}
	s.token = value
	return nil
}

// Accept the Docker Registry bearer form with exactly the three approved
// parameters. The server constructs the exchange URL independently.
func (s imageSource) approvedChallenge(headers []string, scope string) bool {
	if len(headers) != 1 || len(headers[0]) > 2048 {
		return false
	}
	scheme, params, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return false
	}
	want := map[string]string{"realm": s.authEndpoint.String(), "service": s.authService, "scope": scope}
	for _, param := range strings.Split(params, ",") {
		m := imageAuthParam.FindStringSubmatch(strings.TrimSpace(param))
		if m == nil || want[strings.ToLower(m[1])] != m[2] || m[2] == "" {
			return false
		}
		delete(want, strings.ToLower(m[1]))
	}
	return len(want) == 0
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
	ctx, cancel := context.WithTimeout(parent, imageReadTimeout)
	defer cancel()
	response, err := s.fetch(ctx, repo, "manifests/"+ref, expected)
	if err != nil {
		return result, err
	}
	var doc imageManifest
	issues, err := strict.UnmarshalStrict(response.body, &doc, strict.DisallowDuplicateFields)
	if err != nil || len(issues) != 0 || doc.SchemaVersion != 2 || doc.ArtifactType != "" {
		return result, invalidPlatform()
	}
	mediaType, _, _ := mime.ParseMediaType(response.headers.Get("Content-Type"))
	switch mediaType {
	case ociIndex, ociImage, dockerIndex, dockerImage:
		if doc.MediaType != "" && doc.MediaType != mediaType {
			return result, invalidPlatform()
		}
		doc.MediaType = mediaType
	}
	result, err = doc.platforms(ctx, s, repo)
	if err != nil {
		return imageEvidence{}, err
	}
	result.digest = response.digest
	return result, nil
}
