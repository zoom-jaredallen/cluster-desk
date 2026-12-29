package projection

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type Result struct {
	Next     string   `json:"next,omitempty"`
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
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Controller bool   `json:"controller"`
}
type containerName struct {
	Name string `json:"name"`
}
type resourceCondition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// Closed projection: unrelated spec fields, annotations, Secret data and
// condition messages never enter a result or an integration tool payload.
type Object struct {
	Metadata struct {
		Name              string           `json:"name"`
		Namespace         string           `json:"namespace"`
		CreationTimestamp string           `json:"creationTimestamp"`
		UID               string           `json:"uid"`
		Generation        int64            `json:"generation"`
		OwnerReferences   []ownerReference `json:"ownerReferences"`
	} `json:"metadata"`
	Spec struct {
		Containers []containerName `json:"containers"`
		Suspend    bool            `json:"suspend"`
		Paused     bool            `json:"paused"`
		Schedule   string          `json:"schedule"`
		NodeName   string          `json:"nodeName"`
		Replicas   *int64          `json:"replicas"`
		Interval   string          `json:"interval"`
		IssuerRef  struct {
			Name string `json:"name"`
		} `json:"issuerRef"`
	} `json:"spec"`
	Status struct {
		DesiredNumberScheduled int64               `json:"desiredNumberScheduled"`
		NumberReady            int64               `json:"numberReady"`
		Succeeded              int64               `json:"succeeded"`
		Failed                 int64               `json:"failed"`
		Active                 json.RawMessage     `json:"active"`
		Phase                  string              `json:"phase"`
		NotAfter               string              `json:"notAfter"`
		RenewalTime            string              `json:"renewalTime"`
		LastAppliedRevision    string              `json:"lastAppliedRevision"`
		CurrentRevision        string              `json:"currentRevision"`
		UpdateRevision         string              `json:"updateRevision"`
		UpdatedReplicas        *int64              `json:"updatedReplicas"`
		ReadyReplicas          *int64              `json:"readyReplicas"`
		ObservedGeneration     *int64              `json:"observedGeneration"`
		Conditions             []resourceCondition `json:"conditions"`
	} `json:"status"`
}
type fieldFunc func(Object) string

func number(n *int64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(*n, 10)
}

func rollout(o Object) string {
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

var Fields = map[string]fieldFunc{
	"metadata.controller": func(o Object) string {
		for _, ref := range o.Metadata.OwnerReferences {
			if ref.Controller {
				return ref.Kind + "/" + ref.Name
			}
		}
		return ""
	},
	"status.rollout": rollout,
	"spec.containerNames": func(o Object) string {
		names := make([]string, 0, len(o.Spec.Containers))
		for _, c := range o.Spec.Containers {
			names = append(names, c.Name)
		}
		return strings.Join(names, ", ")
	},
	"metadata.creationTimestamp": func(o Object) string { return o.Metadata.CreationTimestamp },
	"status.phase":               func(o Object) string { return o.Status.Phase },
	"condition.Ready": func(o Object) string {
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
	"spec.replicas":              func(o Object) string { return number(o.Spec.Replicas) },
	"status.readyReplicas":       func(o Object) string { return number(o.Status.ReadyReplicas) },
	"status.observedGeneration":  func(o Object) string { return number(o.Status.ObservedGeneration) },
	"spec.issuerRef.name":        func(o Object) string { return o.Spec.IssuerRef.Name },
	"status.notAfter":            func(o Object) string { return o.Status.NotAfter },
	"status.renewalTime":         func(o Object) string { return o.Status.RenewalTime },
	"spec.interval":              func(o Object) string { return o.Spec.Interval },
	"status.lastAppliedRevision": func(o Object) string { return o.Status.LastAppliedRevision },
}

func Summarize(res Resource, o Object, values map[string]string) (string, string) {
	status := "Unknown"
	if res.Group == "apps" && res.Resource == "daemonsets" {
		values["Ready"] = fmt.Sprintf("%d / %d", o.Status.NumberReady, o.Status.DesiredNumberScheduled)
		status = "Progressing"
		if o.Status.DesiredNumberScheduled == 0 {
			status = "Unknown"
		} else if o.Status.NumberReady == o.Status.DesiredNumberScheduled {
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
		switch Fields["condition.Ready"](o) {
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

func Project(res Resource, o Object, explicit bool) Item {
	fs := make(map[string]string, len(res.Columns))
	for title, path := range res.Columns {
		v := Fields[path](o)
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
		status, detail = Summarize(res, o, fs)
	}
	return Item{UID: o.Metadata.UID, Name: o.Metadata.Name, Namespace: o.Metadata.Namespace, Kind: res.Kind, Status: status, Detail: detail, Fields: fs}
}
