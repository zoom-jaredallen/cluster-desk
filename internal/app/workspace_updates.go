package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	"k8s.io/apimachinery/pkg/util/version"
)

const workspaceRepo = "zoom-jaredallen/cluster-desk"

var buildTag = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+-rc\.[1-9][0-9]*)\.[1-9][0-9]*$`)
var sourceHash = regexp.MustCompile(`^[0-9a-f]{40}$`)
var packageHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Never send Kubernetes credentials or accept a download URL from a manifest.
func releaseRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 3 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Host != "release-assets.githubusercontent.com" {
		return errors.New("unexpected release redirect")
	}
	return nil
}
func releaseRead(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Cluster-Desk-Workspace-Updates")
	h := &http.Client{Timeout: 16 * time.Second, CheckRedirect: releaseRedirect}
	resp, err := h.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("release request failed")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("invalid release size")
	}
	return b, nil
}

type releaseFeed struct {
	mu     sync.Mutex
	until  time.Time
	offers map[string]client.WorkspaceOffer
	fetch  func(context.Context, string, int64) ([]byte, error)
}

func (f *releaseFeed) read(ctx context.Context, url string, n int64) ([]byte, error) {
	if f.fetch != nil {
		return f.fetch(ctx, url, n)
	}
	return releaseRead(ctx, url, n)
}
func newerBuild(release, base, current string) bool {
	m := buildTag.FindStringSubmatch(release)
	if len(m) != 2 || m[1] != base {
		return false
	}
	if current == "" {
		current = base
	}
	a, err := version.ParseSemantic(current)
	b, e := version.ParseSemantic(release)
	return err == nil && e == nil && a.LessThan(b)
}
func (f *releaseFeed) latest(ctx context.Context, base string) (map[string]client.WorkspaceOffer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if time.Now().Before(f.until) {
		return f.offers, nil
	}
	raw, err := f.read(ctx, "https://api.github.com/repos/"+workspaceRepo+"/releases?per_page=20", 2<<20)
	var releases []struct {
		Tag    string `json:"tag_name"`
		Source string `json:"target_commitish"`
		Body   string
		Draft  bool
		Assets []struct{ Name, Digest string }
	}
	if err != nil || json.Unmarshal(raw, &releases) != nil || releases == nil {
		return nil, kube.E(502, "Could not check GitHub releases. Retry later or use a signed file in Infrastructure.")
	}
	offers := map[string]client.WorkspaceOffer{}
	for _, rel := range releases {
		v, ok := strings.CutPrefix(rel.Tag, "workspace-v")
		if !ok || rel.Draft || !sourceHash.MatchString(rel.Source) || len(v) > 64 || !newerBuild(v, base, base) {
			continue
		}
		for _, asset := range rel.Assets {
			id, ok := strings.CutSuffix(asset.Name, ".desk")
			digest, valid := strings.CutPrefix(asset.Digest, "sha256:")
			if !ok || !valid || !slices.Contains(workspaceIDs, id) || !packageHash.MatchString(digest) || !newerBuild(v, base, offers[id].Release) {
				continue
			}
			notes := rel.Body
			if len(notes) > 2000 {
				notes = notes[:2000] + "…"
			}
			offers[id] = client.WorkspaceOffer{Id: id, Release: v, Source: rel.Source, Digest: digest, Notes: notes}
		}
	}
	f.offers = offers
	f.until = time.Now().Add(2 * time.Minute)
	return offers, nil
}

func (s *Server) workspaceUpdates(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	if !s.deskAdmin(r) {
		return kube.E(403, "Workspace updates require cluster administrator access.")
	}
	if workspaceKey() == nil {
		return kube.E(409, "Configure a trusted workspace publisher first.")
	}
	base := ""
	for _, id := range workspaceIDs {
		if base = s.bundledVersion(id); base != "" {
			break
		}
	}
	if base == "" {
		return kube.E(503, "Bundled workspace version unavailable.")
	}
	offers, err := s.Desk.releases.latest(r.Context(), base)
	if err != nil {
		return err
	}
	out := client.WorkspaceUpdates{Items: []client.WorkspaceOffer{}}
	err = s.Desk.db.View(func(tx state.Tx) error {
		for _, id := range workspaceIDs {
			o, ok := offers[id]
			if !ok {
				continue
			}
			rec, e := workspaceRead(tx, id)
			if e != nil {
				return e
			}
			base := s.bundledVersion(id)
			entry, _ := describeWorkspace(id, base, rec)
			if (entry.State == "installed" || entry.State == "bundled") && newerBuild(o.Release, base, entry.Version) {
				out.Items = append(out.Items, o)
			}
		}
		return nil
	})
	if err != nil {
		return storeError(err)
	}
	output(w, 200, out)
	return nil
}

func (s *Server) downloadUpdate(ctx context.Context, in client.WorkspaceChange, base string) (string, error) {
	if in.Bundle != "" || in.Action != "review" && in.Action != "upgrade" || !newerBuild(in.Release, base, base) || !packageHash.MatchString(in.Digest) || !sourceHash.MatchString(in.Source) || workspaceKey() == nil {
		return "", kube.E(400, "Invalid workspace update request.")
	}
	offers, err := s.Desk.releases.latest(ctx, base)
	if err != nil {
		return "", err
	}
	offer := offers[in.Id]
	if offer.Release != in.Release || offer.Source != in.Source || offer.Digest != in.Digest {
		return "", kube.E(409, "Release changed. Check for updates again.")
	}
	data, err := s.Desk.releases.read(ctx, "https://github.com/"+workspaceRepo+"/releases/download/workspace-v"+in.Release+"/"+in.Id+".desk", 2<<20)
	if err != nil {
		return "", kube.E(502, "Could not download the signed package. Retry or use a local file.")
	}
	if deskDigest(data) != in.Digest {
		return "", kube.E(409, "Package checksum changed. Check for updates again.")
	}
	return string(data), nil
}
