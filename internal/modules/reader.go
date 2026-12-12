package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

type Result struct {
	Module   string   `json:"module"`
	Items    []Item   `json:"items"`
	Warnings []string `json:"warnings"`
}
type Item struct {
	UID       string            `json:"uid,omitempty"`
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Kind      string            `json:"kind"`
	Status    string            `json:"status"`
	Detail    string            `json:"detail"`
	Fields    map[string]string `json:"fields"`
}

type ownerReference struct {
	Name, Kind string
	Controller bool
}
type containerName struct{ Name string }
type resourceCondition struct{ Type, Status, Reason string }

// Closed projection: unrelated spec fields, annotations, Secret data and
// condition messages never enter a result or an integration tool payload.
type resourceObject struct {
	Metadata struct {
		Name, Namespace, CreationTimestamp, UID string
		Generation                              int64
		OwnerReferences                         []ownerReference
	}
	Spec struct {
		Containers         []containerName
		Suspend, Paused    bool
		Schedule, NodeName string
		Replicas           *int64
		Interval           string
		IssuerRef          struct{ Name string }
	}
	Status struct {
		DesiredNumberScheduled, NumberReady, Succeeded, Failed int64
		Active                                                 json.RawMessage // Job count or CronJob object references.
		Phase, NotAfter, RenewalTime, LastAppliedRevision      string
		CurrentRevision, UpdateRevision                        string
		UpdatedReplicas, ReadyReplicas, ObservedGeneration     *int64
		Conditions                                             []resourceCondition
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
	if res.Group == "apps" && res.Resource == "daemonsets" {
		values["Ready"] = fmt.Sprintf("%d / %d", o.Status.NumberReady, o.Status.DesiredNumberScheduled)
		status = "Progressing"
		if o.Status.NumberReady == o.Status.DesiredNumberScheduled {
			status = "Ready"
		}
	} else if res.Group == "batch" && res.Resource == "cronjobs" {
		values["Schedule"] = o.Spec.Schedule
		status = "Scheduled"
		if o.Spec.Suspend {
			status = "Suspended"
		}
	} else if res.Group == "batch" && res.Resource == "jobs" {
		values["Succeeded"] = fmt.Sprint(o.Status.Succeeded)
		var active int64
		_ = json.Unmarshal(o.Status.Active, &active)
		values["Active"] = fmt.Sprint(active)
		values["Failed"] = fmt.Sprint(o.Status.Failed)
		status = "Pending"
		if active > 0 {
			status = "Running"
		}
		if o.Spec.Suspend {
			status = "Suspended"
		}
		for _, c := range o.Status.Conditions {
			if c.Status == "True" && (c.Type == "Complete" || c.Type == "Failed") {
				status = c.Type
			}
		}
	} else if o.Status.Phase != "" {
		status = o.Status.Phase
		if res.Group == "" && res.Resource == "pods" {
			values["Node"] = o.Spec.NodeName
		}
	} else if res.Group == "apps" && o.Spec.Replicas != nil {
		ready := int64(0)
		if o.Status.ReadyReplicas != nil {
			ready = *o.Status.ReadyReplicas
		}
		switch {
		case o.Spec.Paused:
			status = "Paused"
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
	return status, describeFields(values)
}

func describeFields(values map[string]string) string {
	lines := make([]string, 0, len(values))
	for k, v := range values {
		if v != "" {
			lines = append(lines, k+" "+v)
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, " · ")
}

func projectedStatus(columns, values map[string]string) string {
	status := "Unknown"
	for title, path := range columns {
		switch path {
		case "status.phase":
			if val := []rune(values[title]); len(val) > 64 {
				return string(val[:64]) + "…"
			} else if len(val) > 0 {
				return values[title]
			}
		case "condition.Ready":
			switch values[title] {
			case "True":
				status = "Ready"
			case "False":
				status = "Not ready"
			}
		}
	}
	return status
}

// Read lists typed summaries under the caller's transport and namespace. For
// external modules, discovery must confirm the named resource is namespaced.
func (r *Registry) Read(ctx context.Context, c *http.Client, base, namespace, name string) (Result, error) {
	return r.ReadKind(ctx, c, base, namespace, name, "")
}
func (r *Registry) ReadKind(ctx context.Context, c *http.Client, base, namespace, name, kind string) (Result, error) {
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
	clients := kube.NewClients(base, c)
	for _, res := range m.resources {
		if kind != "" && kind != res.Kind {
			continue
		}
		err := readResource(ctx, clients, namespace, res, m.viewer, &out)
		code := 200
		if err != nil {
			var status *kube.Error
			if !errors.As(err, &status) {
				return Result{}, &APIError{502, "Could not read " + res.Kind + " from Kubernetes"}
			}
			code = status.Code
			if code == 422 {
				return Result{}, &APIError{422, "Module requires a listable namespaced API of the declared kind"}
			}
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
	if !available && !denied && kind != "" && len(out.Warnings) == 0 {
		return Result{}, &APIError{400, "Unknown resource kind"}
	}
	if !available && denied {
		return Result{}, &APIError{403, "access denied to requested resources"}
	}
	slices.SortFunc(out.Items, func(a, b Item) int {
		return strings.Compare(a.Namespace+"/"+a.Kind+"/"+a.Name, b.Namespace+"/"+b.Kind+"/"+b.Name)
	})
	return out, nil
}

func (res resource) gvr() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: res.Group, Version: res.Version, Resource: res.Resource}
}
func readResource(ctx context.Context, c *kube.Clients, namespace string, res resource, viewer *viewerPackage, out *Result) error {
	if viewer != nil {
		if err := c.CheckList(ctx, res.gvr(), res.Kind); err != nil {
			return err
		}
	}
	cursor := ""
	seen := map[string]bool{}
	var items []Item
	const limit = 500
	for {
		page, err := listPage(ctx, c, res, viewer != nil, namespace, cursor)
		if err != nil {
			return err
		}
		for _, o := range page.Items {
			if o.Metadata.Namespace == "" || namespace != "" && o.Metadata.Namespace != namespace {
				continue
			}
			items = append(items, projectRow(res, o, viewer != nil && viewer.APIVersion == manifestV2))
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
		cursor = page.Metadata.Continue
		if seen[cursor] || len(seen) >= 99 {
			return errors.New("invalid or excessive pagination")
		}
		seen[cursor] = true
	}
	out.Items = append(out.Items, items...)
	return nil
}

func projectRow(res resource, o resourceObject, explicit bool) Item {
	fs := make(map[string]string, len(res.Columns))
	for title, path := range res.Columns {
		v := fields[path](o)
		r := []rune(v)
		if len(r) > 256 {
			v = string(r[:256]) + "…"
		}
		fs[title] = v
	}
	var status, detail string
	if explicit {
		// The signed declaration is the complete v2 projection;
		// do not include legacy implicit phase or readiness fields.
		status, detail = projectedStatus(res.Columns, fs), describeFields(fs)
	} else {
		status, detail = summarize(res, o, fs)
	}
	return Item{UID: o.Metadata.UID, Name: o.Metadata.Name, Namespace: o.Metadata.Namespace, Kind: res.Kind, Status: status, Detail: detail, Fields: fs}
}
