// Package watch signals that an authorized inventory snapshot may be stale.
// Each subscription owns its Kubernetes client, watch streams and bounded queue.
package watch

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

type Subscription struct {
	Updates chan struct{}
	Done    chan struct{}
	mu      sync.Mutex
	pending map[string]bool
}

func newSubscription() *Subscription {
	return &Subscription{Updates: make(chan struct{}, 1), Done: make(chan struct{}), pending: map[string]bool{}}
}
func (s *Subscription) invalidate(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[key] = true
	select {
	case s.Updates <- struct{}{}:
	default:
	}
}
func (s *Subscription) Drain() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.pending))
	for key := range s.pending {
		out = append(out, key)
	}
	clear(s.pending)
	slices.Sort(out)
	return out
}

// Subscribe watches inventory metadata only. Empty namespace means all
// namespaces that the caller can list cluster-wide. Caller cancels ctx to stop.
func Subscribe(ctx context.Context, c *http.Client, base, namespace string) *Subscription {
	return SubscribeEnabled(ctx, c, base, namespace, func(string) bool { return true })
}
func SubscribeEnabled(ctx context.Context, c *http.Client, base, namespace string, enabled func(string) bool) *Subscription {
	s := newSubscription()
	if namespace != "" && !kube.Label(namespace) {
		close(s.Done)
		return s
	}
	scope := ""
	if namespace != "" {
		scope = "/namespaces/" + namespace
	}
	endpoints := []struct{ key, path string }{
		{"disks", "/api/v1" + scope + "/persistentvolumeclaims"},
		{"nodes", "/api/v1/nodes"}, {"vms", "/apis/kubevirt.io/v1" + scope + "/virtualmachines"}, {"vms", "/apis/kubevirt.io/v1" + scope + "/virtualmachineinstances"}, {"disks", "/apis/cdi.kubevirt.io/v1beta1" + scope + "/datavolumes"},
	}
	var wg sync.WaitGroup
	for _, e := range endpoints {
		if !enabled(e.key) {
			continue
		}
		wg.Add(1)
		go func() { defer wg.Done(); s.follow(ctx, c, strings.TrimRight(base, "/")+e.path, e.key) }()
	}
	go func() { wg.Wait(); close(s.Done) }()
	return s
}
func pause(ctx context.Context, delay time.Duration) bool {
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func get(ctx context.Context, c *http.Client, path, kind string) (*http.Response, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Accept", "application/json;as="+kind+";g=meta.k8s.io;v=v1,application/json;q=0.8")
	return c.Do(req)
}
func startVersion(ctx context.Context, c *http.Client, path string) (string, int) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	res, e := get(ctx, c, path+"?limit=1", "PartialObjectMetadataList")
	if e != nil {
		return "", 0
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", res.StatusCode
	}
	var page struct {
		Metadata struct{ ResourceVersion string }
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&page); e != nil || page.Metadata.ResourceVersion == "" {
		return "", 0
	}
	return page.Metadata.ResourceVersion, 200
}
func (s *Subscription) follow(ctx context.Context, c *http.Client, path, key string) {
	var rv string
	var lastList time.Time
	delay := time.Second
	for ctx.Err() == nil {
		// Re-list periodically to recheck list authorization. A stream may also
		// end early due to a proxy timeout or an expired etcd resource version.
		bootstrap := rv == "" || time.Since(lastList) > time.Minute
		var status int
		if bootstrap {
			rv, status = startVersion(ctx, c, path)
			if status == 200 {
				lastList = time.Now()
			}
		}
		if rv != "" {
			before := time.Now()
			rv, status = s.stream(ctx, c, path, key, rv, bootstrap)
			if time.Since(before) > 10*time.Second {
				delay = time.Second
			}
		}
		switch status {
		case 401, 403, 404:
			return
		case 410:
			rv = ""
		}
		if !pause(ctx, delay) {
			return
		}
		delay = min(8*time.Second, delay*2)
	}
}
func (s *Subscription) stream(ctx context.Context, c *http.Client, path, key, rv string, bootstrap bool) (string, int) {
	ctx, cancel := context.WithTimeout(ctx, 37*time.Second)
	defer cancel()
	q := url.Values{"watch": {"true"}, "resourceVersion": {rv}, "allowWatchBookmarks": {"true"}, "timeoutSeconds": {"30"}}
	res, e := get(ctx, c, path+"?"+q.Encode(), "PartialObjectMetadata")
	if e != nil {
		return rv, 0
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return rv, res.StatusCode
	}
	if bootstrap {
		s.invalidate(key)
	}
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 16<<10), 2<<20)
	for scanner.Scan() {
		var event struct {
			Type   string
			Object struct {
				Code     int
				Metadata struct{ ResourceVersion string }
			}
		}
		if e := json.Unmarshal(scanner.Bytes(), &event); e != nil {
			return "", 0
		}
		switch event.Type {
		case "ERROR":
			return rv, event.Object.Code
		case "ADDED", "MODIFIED", "DELETED":
			s.invalidate(key)
		case "BOOKMARK":
		default:
			continue
		}
		if next := event.Object.Metadata.ResourceVersion; next != "" {
			rv = next
		}
	}
	if scanner.Err() != nil && ctx.Err() == nil {
		return "", 0
	}
	return rv, 200
}
