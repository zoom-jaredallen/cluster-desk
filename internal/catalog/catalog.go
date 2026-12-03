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
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	ModuleID       string  `json:"moduleId"`
	Version        string  `json:"version"`
	Description    string  `json:"description"`
	SourceURL      string  `json:"sourceUrl"`
	ArtifactURL    string  `json:"artifactUrl"`
	ArtifactDigest string  `json:"artifactDigest"`
	GitOpsURL      string  `json:"gitopsUrl"`
	StandaloneURL  string  `json:"standaloneUrl"`
	State          string  `json:"state"`
	OwnerGuidance  string  `json:"ownerGuidance"`
	Checks         []Check `json:"checks"`
}
type Check struct {
	Resource string `json:"resource"`
	State    string `json:"state"`
}

type recipe struct {
	entry     Entry
	resources []string // group/version/plural
}

var recipes = []recipe{
	{Entry{ID: "cert-manager", Name: "cert-manager", ModuleID: "certificates", Version: "v1.21.3",
		Description:    "Issue and renew TLS certificates through Kubernetes resources.",
		SourceURL:      "https://github.com/cert-manager/cert-manager/releases/tag/v1.21.3",
		ArtifactURL:    "https://github.com/cert-manager/cert-manager/releases/download/v1.21.3/cert-manager.yaml",
		ArtifactDigest: "sha256:c04a51295adda2b1a775146751f973e787190778c7f35180861d9678876e5c74",
		GitOpsURL:      "https://fluxcd.io/flux/components/helm/helmreleases/",
		StandaloneURL:  "https://cert-manager.io/docs/installation/helm/",
		OwnerGuidance:  "Check the Git repository or Helm release managing cert-manager before planning changes. API discovery alone does not establish ownership or controller health."},
		[]string{"cert-manager.io/v1/certificates"}},
	{Entry{ID: "flux", Name: "Flux", ModuleID: "gitops", Version: "v2.10.1",
		Description:    "Reconcile Kubernetes configuration and Helm releases from Git.",
		SourceURL:      "https://github.com/fluxcd/flux2/releases/tag/v2.10.1",
		ArtifactURL:    "https://github.com/fluxcd/flux2/releases/download/v2.10.1/install.yaml",
		ArtifactDigest: "sha256:4db2fb9ce179622327d3a9a36a765bbfc0329fd50690e8d37da7dd0918b09392",
		GitOpsURL:      "https://fluxcd.io/flux/installation/bootstrap/",
		StandaloneURL:  "https://fluxcd.io/flux/installation/",
		OwnerGuidance:  "Check the bootstrap repository and reconciliation owner. A partial API set can be intentional when only selected controllers are installed."},
		[]string{"source.toolkit.fluxcd.io/v1/gitrepositories", "kustomize.toolkit.fluxcd.io/v1/kustomizations", "helm.toolkit.fluxcd.io/v2/helmreleases"}},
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
	result := Result{Entries: make([]Entry, len(recipes))}
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	for i, r := range recipes {
		result.Entries[i] = r.entry
		result.Entries[i].Checks = make([]Check, len(r.resources))
		for j, res := range r.resources {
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
