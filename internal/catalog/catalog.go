// Package catalog describes curated add-ons and reports which of their APIs a caller can discover.
package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Result struct {
	Entries []Entry `json:"entries"`
}
type Entry struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	ModuleID           string   `json:"moduleId"`
	Version            string   `json:"version"`
	Description        string   `json:"description"`
	SourceURL          string   `json:"sourceUrl"`
	ArtifactURL        string   `json:"artifactUrl"`
	ArtifactDigest     string   `json:"artifactDigest"`
	GitOpsURL          string   `json:"gitopsUrl"`
	StandaloneURL      string   `json:"standaloneUrl"`
	State              string   `json:"state"`
	OwnerGuidance      string   `json:"ownerGuidance"`
	Publisher          string   `json:"publisher"`
	License            string   `json:"license"`
	Type               string   `json:"type"`
	Effects            []string `json:"effects"`
	Images             []Image  `json:"images,omitempty"`
	Kubernetes         string   `json:"kubernetes,omitempty"`
	ChartDigest        string   `json:"chartDigest,omitempty"`
	ChartArchiveDigest string   `json:"chartArchiveDigest,omitempty"`
	ManifestDigest     string   `json:"manifestDigest,omitempty"`
	ValuesHash         string   `json:"valuesHash,omitempty"`
	Published          string   `json:"published,omitempty"`
	Checks             []Check  `json:"checks"`
}
type Check struct {
	Resource string `json:"resource"`
	State    string `json:"state"`
}

var resources = map[string][]string{
	"cert-manager": {"cert-manager.io/v1/certificates"},
	"flux":         {"source.toolkit.fluxcd.io/v1/gitrepositories", "kustomize.toolkit.fluxcd.io/v1/kustomizations", "helm.toolkit.fluxcd.io/v2/helmreleases"},
}

type APIError struct{ StatusCode int }

func (e *APIError) Error() string {
	return fmt.Sprintf("catalog discovery returned HTTP %d", e.StatusCode)
}

func probe(ctx context.Context, c *http.Client, base, resource string) (string, error) {
	split := strings.LastIndexByte(resource, '/')
	gv, plural := resource[:split], resource[split+1:]
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/apis/"+gv, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "unavailable", nil
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return "", &APIError{http.StatusUnauthorized}
	case http.StatusForbidden:
		return "forbidden", nil
	case http.StatusNotFound:
		return "not-served", nil
	case http.StatusOK:
	default:
		return "unavailable", nil
	}
	const maxBytes = 512 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return "unavailable", nil
	}
	var discovery struct {
		GroupVersion string
		Resources    []struct{ Name string }
	}
	if err := json.Unmarshal(data, &discovery); err != nil || discovery.GroupVersion != gv || discovery.Resources == nil {
		return "unavailable", nil
	}
	for _, r := range discovery.Resources {
		if r.Name == plural {
			return "served", nil
		}
	}
	return "not-served", nil
}

func packageState(checks []Check) string {
	served, missing := 0, 0
	for _, c := range checks {
		switch c.State {
		case "served":
			served++
		case "not-served":
			missing++
		}
	}
	switch {
	case served == len(checks):
		return "detected"
	case served > 0:
		return "partial"
	case missing == len(checks):
		return "not-detected"
	default:
		return "unknown"
	}
}

// Read uses the caller's client for fixed discovery requests. It never lists instances,
// fetches remote packages, or installs controllers. Version and digest describe the catalog artifact.
func Read(ctx context.Context, c *http.Client, base string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	index, err := currentIndex()
	if err != nil {
		return Result{}, err
	}
	return discover(ctx, c, base, index)
}

func discover(ctx context.Context, c *http.Client, base string, index *Index) (Result, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := Result{Entries: make([]Entry, len(index.Entries))}
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	for i, entry := range index.Entries {
		resList := resources[entry.ID]
		result.Entries[i] = entry
		result.Entries[i].Published = index.Published
		result.Entries[i].Checks = make([]Check, len(resList))
		for j, res := range resList {
			wg.Add(1)
			go func() {
				defer wg.Done()
				state, err := probe(ctx, c, base, res)
				if err != nil {
					errOnce.Do(func() { firstErr = err; cancel() })
					return
				}
				result.Entries[i].Checks[j] = Check{res, state}
			}()
		}
	}
	wg.Wait()
	if firstErr != nil {
		return Result{}, firstErr
	}
	for i := range result.Entries {
		result.Entries[i].State = packageState(result.Entries[i].Checks)
	}
	return result, nil
}
