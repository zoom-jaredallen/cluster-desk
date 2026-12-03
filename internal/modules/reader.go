package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Result struct {
	Module   string   `json:"module"`
	Items    []Item   `json:"items"`
	Warnings []string `json:"warnings"`
}
type Item struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Kind      string            `json:"kind"`
	Status    string            `json:"status"`
	Detail    string            `json:"detail"`
	Fields    map[string]string `json:"fields"`
}

// Closed projection: unrelated spec fields, annotations, Secret data and
// condition messages never enter a result or an integration tool payload.
type resourceObject struct {
	Metadata struct {
		Name, Namespace, CreationTimestamp string
		Generation                         int64
		OwnerReferences                    []struct {
			Name, Kind string
			Controller bool
		}
	}
	Spec struct {
		Containers []struct{ Name string }
		Replicas   *int64
		Interval   string
		IssuerRef  struct{ Name string }
	}
	Status struct {
		Phase, NotAfter, RenewalTime, LastAppliedRevision  string
		CurrentRevision, UpdateRevision                    string
		UpdatedReplicas, ReadyReplicas, ObservedGeneration *int64
		Conditions                                         []struct{ Type, Status, Reason string }
	}
}
type fieldFunc func(resourceObject) string

func number(n *int64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(*n, 10)
}

func rollout(o resourceObject) string {
	if o.Status.ObservedGeneration != nil && *o.Status.ObservedGeneration < o.Metadata.Generation {
		return "Pending observation"
	}
	for _, c := range o.Status.Conditions {
		if c.Type == "Progressing" && c.Status == "False" && c.Reason == "ProgressDeadlineExceeded" {
			return "Deadline exceeded"
		}
	}
	if o.Status.CurrentRevision != "" && o.Status.UpdateRevision != "" && o.Status.CurrentRevision != o.Status.UpdateRevision {
		return "Updating"
	}
	if o.Spec.Replicas != nil && o.Status.UpdatedReplicas != nil && *o.Status.UpdatedReplicas < *o.Spec.Replicas {
		return "Updating"
	}
	return ""
}

var fields = map[string]fieldFunc{
	"metadata.controller": func(o resourceObject) string {
		for _, ref := range o.Metadata.OwnerReferences {
			if ref.Controller {
				return ref.Kind + "/" + ref.Name
			}
		}
		return ""
	},
	"status.rollout": rollout,
	"spec.containerNames": func(o resourceObject) string {
		names := make([]string, 0, len(o.Spec.Containers))
		for _, c := range o.Spec.Containers {
			names = append(names, c.Name)
		}
		return strings.Join(names, ", ")
	},
	"metadata.creationTimestamp": func(o resourceObject) string { return o.Metadata.CreationTimestamp },
	"status.phase":               func(o resourceObject) string { return o.Status.Phase },
	"condition.Ready": func(o resourceObject) string {
		for _, c := range o.Status.Conditions {
			if c.Type == "Ready" {
				switch c.Status {
				case "True", "False", "Unknown":
					return c.Status
				}
			}
		}
		return ""
	},
	"spec.replicas":              func(o resourceObject) string { return number(o.Spec.Replicas) },
	"status.readyReplicas":       func(o resourceObject) string { return number(o.Status.ReadyReplicas) },
	"status.observedGeneration":  func(o resourceObject) string { return number(o.Status.ObservedGeneration) },
	"spec.issuerRef.name":        func(o resourceObject) string { return o.Spec.IssuerRef.Name },
	"status.notAfter":            func(o resourceObject) string { return o.Status.NotAfter },
	"status.renewalTime":         func(o resourceObject) string { return o.Status.RenewalTime },
	"spec.interval":              func(o resourceObject) string { return o.Spec.Interval },
	"status.lastAppliedRevision": func(o resourceObject) string { return o.Status.LastAppliedRevision },
}

func summarize(res resource, o resourceObject, values map[string]string) (string, string) {
	status := "Unknown"
	if o.Status.Phase != "" {
		status = o.Status.Phase
	} else if res.Group == "apps" && o.Spec.Replicas != nil {
		ready := int64(0)
		if o.Status.ReadyReplicas != nil {
			ready = *o.Status.ReadyReplicas
		}
		switch {
		case rollout(o) != "":
			status = rollout(o)
		case *o.Spec.Replicas == 0:
			status = "Scaled down"
		case ready >= *o.Spec.Replicas:
			status = "Ready"
		default:
			status = "Progressing"
		}
	} else {
		switch fields["condition.Ready"](o) {
		case "True":
			status = "Ready"
		case "False":
			status = "Not ready"
		}
	}
	// Bound third-party status strings before forwarding them to the UI or MCP.
	runes := []rune(status)
	if len(runes) > 64 {
		status = string(runes[:64]) + "…"
	}
	lines := make([]string, 0, len(values))
	for k, v := range values {
		if v != "" {
			lines = append(lines, k+" "+v)
		}
	}
	slices.Sort(lines)
	return status, strings.Join(lines, " · ")
}

// Read lists typed summaries under the caller's transport and namespace. For
// external modules, discovery must confirm the named resource is namespaced.
func (r *Registry) Read(ctx context.Context, c *http.Client, base, namespace, name string) (Result, error) {
	m, ok := r.modules[name]
	if !ok || !r.Enabled(name) {
		return Result{}, &APIError{404, "unknown module"}
	}
	if namespace != "" && (len(namespace) > 63 || !dnsLabel.MatchString(namespace)) {
		return Result{}, &APIError{400, "invalid namespace"}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out := Result{Module: name, Items: []Item{}, Warnings: []string{}}
	available, denied := false, false
	for _, res := range m.resources {
		root := strings.TrimRight(base, "/") + "/apis/" + res.Group + "/" + res.Version
		if res.Group == "" {
			root = strings.TrimRight(base, "/") + "/api/" + res.Version
		}
		code, err := readResource(ctx, c, root, namespace, res, m.custom, &out)
		if err != nil {
			return Result{}, err
		}
		switch code {
		case 200:
			available = true
		case 401:
			return Result{}, &APIError{401, "Kubernetes rejected the credential"}
		case 403:
			denied = true
			out.Warnings = append(out.Warnings, res.Kind+": access denied")
		case 404:
			out.Warnings = append(out.Warnings, res.Kind+": API is not installed")
		case 503:
			out.Warnings = append(out.Warnings, res.Kind+": service unavailable")
		default:
			return Result{}, &APIError{502, fmt.Sprintf("%s: Kubernetes returned HTTP %d", res.Kind, code)}
		}
	}
	if !available && denied {
		return Result{}, &APIError{403, "access denied to requested resources"}
	}
	slices.SortFunc(out.Items, func(a, b Item) int {
		return strings.Compare(a.Namespace+"/"+a.Kind+"/"+a.Name, b.Namespace+"/"+b.Kind+"/"+b.Name)
	})
	return out, nil
}

func readResource(ctx context.Context, c *http.Client, root, namespace string, res resource, custom bool, out *Result) (int, error) {
	if custom {
		var d struct {
			Resources []struct {
				Name, Kind string
				Namespaced bool
				Verbs      []string
			}
		}
		code, e := readJSON(ctx, c, root, &d)
		if e != nil || code != 200 {
			return code, e
		}
		allowed := false
		for _, api := range d.Resources {
			if api.Name != res.Resource {
				continue
			}
			if !api.Namespaced || api.Kind != res.Kind || !slices.Contains(api.Verbs, "list") {
				return 0, &APIError{422, "manifest resource does not match a listable namespaced API"}
			}
			allowed = true
			break
		}
		if !allowed {
			return 404, nil
		}
	}
	path := root
	if namespace != "" {
		path += "/namespaces/" + namespace
	}
	path += "/" + res.Resource
	q := url.Values{"limit": {"100"}}
	var items []Item
	const limit = 500
	for {
		var page struct {
			Metadata struct{ Continue string }
			Items    []resourceObject
		}
		code, e := readJSON(ctx, c, path+"?"+q.Encode(), &page)
		if code != 200 || e != nil {
			return code, e
		}
		for _, o := range page.Items {
			if o.Metadata.Namespace == "" || namespace != "" && o.Metadata.Namespace != namespace {
				continue
			}
			fs := make(map[string]string, len(res.Columns))
			for title, path := range res.Columns {
				v := fields[path](o)
				r := []rune(v)
				if len(r) > 256 {
					v = string(r[:256]) + "…"
				}
				fs[title] = v
			}
			status, detail := summarize(res, o, fs)
			items = append(items, Item{Name: o.Metadata.Name, Namespace: o.Metadata.Namespace, Kind: res.Kind, Status: status, Detail: detail, Fields: fs})
			if len(items) == limit {
				break
			}
		}
		if len(items) >= limit || page.Metadata.Continue == "" {
			if len(items) >= limit {
				out.Warnings = append(out.Warnings, fmt.Sprintf("%s: result limit of %d reached", res.Kind, limit))
			}
			break
		}
		if page.Metadata.Continue == q.Get("continue") {
			return 0, errors.New("API repeated a list cursor")
		}
		q.Set("continue", page.Metadata.Continue)
	}
	out.Items = append(out.Items, items...)
	return 200, nil
}
func readJSON(ctx context.Context, c *http.Client, path string, out any) (int, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if e != nil {
		return 0, e
	}
	req.Header.Set("Accept", "application/json")
	resp, e := c.Do(req)
	if e != nil {
		return 0, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}
