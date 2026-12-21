// Package selfupdate handles the console release channel independently of application catalogs.
package selfupdate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"

	"github.com/blang/semver/v4"
)

const Protocol = 1
const limit = 128 << 10

var digest = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
var commit = regexp.MustCompile("^[0-9a-f]{40}$")
var invalid = errors.New("invalid console release metadata")

type Release struct {
	Summary                            string
	Version                            string
	From                               []string
	Commit, Index, ARM64, AMD64, Chart string
	MinimumKubernetes                  string
	Protocol                           int
	Rollback, Withdrawn                bool
}
type Feed struct {
	Channel  string
	Revision int
	Expires  time.Time
	Releases []Release
}
type envelope struct{ Payload, Signature []byte }

func Hash(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
func Sign(f Feed, key ed25519.PrivateKey) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, invalid
	}
	raw, e := json.Marshal(f)
	if e != nil {
		return nil, e
	}
	return json.Marshal(envelope{raw, ed25519.Sign(key, raw)})
}
func version(s string, channel string) bool {
	v, e := semver.Parse(s)
	return e == nil && len(v.Build) == 0 && (len(v.Pre) == 0 || channel == "preview" && len(v.Pre) == 2 && v.Pre[0].String() == "rc" && v.Pre[1].IsNum)
}
func Verify(b []byte, key ed25519.PublicKey, channel string, floor int, now time.Time) (Feed, error) {
	var msg envelope
	var f Feed
	if len(b) > limit || len(key) != ed25519.PublicKeySize || json.Unmarshal(b, &msg) != nil || !ed25519.Verify(key, msg.Payload, msg.Signature) || json.Unmarshal(msg.Payload, &f) != nil ||
		(channel != "stable" && channel != "preview") || f.Channel != channel || f.Revision < 1 || f.Revision < floor || !now.Before(f.Expires) {
		return Feed{}, invalid
	}
	seen := map[string]bool{}
	for _, r := range f.Releases {
		if len(r.Summary) > 512 || seen[r.Version] || !version(r.Version, channel) || !commit.MatchString(r.Commit) || !digest.MatchString(r.Chart) || !digest.MatchString(r.Index) || !digest.MatchString(r.ARM64) || !digest.MatchString(r.AMD64) || !version(r.MinimumKubernetes, "stable") || r.Protocol < 1 {
			return Feed{}, invalid
		}
		seen[r.Version] = true
		for _, v := range r.From {
			if !version(v, "preview") {
				return Feed{}, invalid
			}
		}
	}
	return f, nil
}
func (f Feed) Next(current string) *Release {
	if !version(current, "preview") {
		return nil
	}
	best := semver.MustParse(current)
	var next *Release
	for _, r := range f.Releases {
		if r.Withdrawn {
			continue
		}
		for _, from := range r.From {
			if from == current && semver.MustParse(r.Version).GT(best) {
				next = &r
				best = semver.MustParse(r.Version)
			}
		}
	}
	return next
}

type Source struct {
	URL, Channel string
	Key          ed25519.PublicKey
	HTTP         *http.Client
}

func NewSource(endpoint, channel, key string) (Source, error) {
	u, e := url.Parse(endpoint)
	k, err := base64.StdEncoding.DecodeString(key)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || err != nil || len(k) != ed25519.PublicKeySize || (channel != "stable" && channel != "preview") {
		return Source{}, invalid
	}
	return Source{URL: endpoint, Channel: channel, Key: k, HTTP: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (s Source) get(ctx context.Context, endpoint, etag string, max int64) ([]byte, string, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if e != nil {
		return nil, "", invalid
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, e := s.HTTP.Do(req)
	if e != nil {
		return nil, "", e
	}
	defer resp.Body.Close()
	if resp.StatusCode == 304 && etag != "" {
		return nil, etag, nil
	}
	if resp.StatusCode != 200 {
		return nil, "", invalid
	}
	data, e := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if e != nil || len(data) == 0 || int64(len(data)) > max {
		return nil, "", invalid
	}
	return data, resp.Header.Get("ETag"), nil
}

// The channel and chart share a fixed origin. No URL comes from a browser or a release.
func (s Source) Chart(ctx context.Context, r Release) ([]byte, error) {
	u, _ := url.Parse(s.URL)
	u = u.JoinPath("..", "cluster-desk-"+r.Version+".tgz")
	b, _, e := s.get(ctx, u.String(), "", 8<<20)
	if e != nil || Hash(b) != r.Chart {
		return nil, invalid
	}
	return b, nil
}

type Snapshot struct {
	Feed  Feed
	Last  time.Time
	Stale bool
}
type Cache struct {
	Source
	mu       sync.RWMutex
	fetching sync.Mutex
	attempt  time.Time
	etag     string
	raw      []byte
	snap     Snapshot
	// Save runs before accepting a revision so restart cannot undo the replay floor.
	Save func([]byte) error
}

func (c *Cache) Restore(b []byte) error {
	f, e := Verify(b, c.Key, c.Channel, 0, time.Time{})
	if e != nil {
		return e
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.raw = b
	c.snap = Snapshot{Feed: f, Stale: true}
	return nil
}
func (c *Cache) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := c.snap
	s.Stale = s.Stale || !s.Feed.Expires.After(time.Now())
	return s
}
func (c *Cache) Check(ctx context.Context) error      { return c.refresh(ctx, false) }
func (c *Cache) Revalidate(ctx context.Context) error { return c.refresh(ctx, true) }
func (c *Cache) refresh(ctx context.Context, force bool) error {
	c.fetching.Lock()
	defer c.fetching.Unlock()
	if !force && time.Since(c.attempt) < 5*time.Minute {
		return nil
	}
	c.attempt = time.Now()
	b, etag, e := c.get(ctx, c.URL, c.etag, limit)
	if e == nil && b == nil {
		b = c.raw
	}
	old := c.Snapshot()
	var f Feed
	if e == nil {
		f, e = Verify(b, c.Key, c.Channel, old.Feed.Revision, time.Now())
	}
	if e == nil && !bytes.Equal(c.raw, b) {
		if f.Revision == old.Feed.Revision {
			e = invalid
		} else if c.Save != nil {
			e = c.Save(b)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e != nil {
		c.snap.Stale = true
		c.etag = ""
		return e
	}
	c.raw = b
	c.etag = etag
	c.snap = Snapshot{Feed: f, Last: time.Now().UTC()}
	return nil
}
func (c *Cache) Run(ctx context.Context) {
	delay := time.Duration(1+rand.IntN(30)) * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
			delay = 24 * time.Hour
			if c.Check(ctx) != nil || c.Snapshot().Stale {
				delay = 30 * time.Minute
			}
		}
	}
}
