package kube

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	strict "sigs.k8s.io/json"
)

type CustomResourcePage struct {
	Items     []CustomResourceItem
	Continue  string
	Remaining *int64
}

type CustomResourceItem struct {
	Name, UID, CreatedAt string
	Conditions           []CustomCondition
}
type CustomCondition struct {
	Type, Status, TransitionTime string
}

type customObject struct {
	meta.TypeMeta `json:",inline"`
	Metadata      struct {
		Name              string    `json:"name"`
		Namespace         string    `json:"namespace"`
		UID               string    `json:"uid"`
		CreationTimestamp meta.Time `json:"creationTimestamp"`
	} `json:"metadata"`
	Status json.RawMessage `json:"status"`
}

func customTime(t meta.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// Only known condition semantics reach the application. Opaque messages,
// reasons, timestamps with arbitrary text and vendor fields stay private.
func customConditions(data json.RawMessage) []CustomCondition {
	var status struct {
		Conditions []struct {
			Type           string    `json:"type"`
			Status         string    `json:"status"`
			TransitionTime meta.Time `json:"lastTransitionTime"`
		} `json:"conditions"`
	}
	if strict.UnmarshalCaseSensitivePreserveInts(data, &status) != nil {
		return nil
	}
	var out []CustomCondition
	seen := map[string]bool{}
	for _, cond := range status.Conditions {
		switch cond.Type {
		case "Ready", "Available", "Healthy", "Progressing", "Degraded", "Reconciling", "Stalled", "Succeeded", "Failed":
		default:
			continue
		}
		if seen[cond.Type] || !slices.Contains([]string{"True", "False", "Unknown"}, cond.Status) {
			continue
		}
		seen[cond.Type] = true
		out = append(out, CustomCondition{cond.Type, cond.Status, customTime(cond.TransitionTime)})
	}
	return out
}

// The metadata SDK also advertises plain JSON as a fallback. Use the same
// bounded client-go transport with a single acceptable representation, and
// verify the negotiated envelope even when the provider returned HTTP 200.
func (c *Clients) CustomResourcePage(ctx context.Context, d CustomResourceDefinition, ns, version, name, cursor string, limit int) (CustomResourcePage, error) {
	var page CustomResourcePage
	if !d.valid() || !Label(ns) || !Label(version) || !slices.Contains(d.Versions, version) || name != "" && !Name(name) || limit < 1 || limit > 100 {
		return page, E(400, "Invalid resource selection.")
	}
	api, err := c.CoreV1()
	if err != nil {
		return page, err
	}
	gv := schema.GroupVersion{Group: d.Group, Version: version}
	req := api.RESTClient().Get().AbsPath(groupPath(gv)).Namespace(ns).Resource(d.Resource)
	suffix := ""
	if name == "" {
		suffix = "List"
		req = req.Param("limit", strconv.Itoa(limit))
		if cursor != "" {
			req = req.Param("continue", cursor)
		}
	} else {
		req = req.Name(name)
	}
	kind, apiVersion := d.Kind, gv.String()
	accept := "application/json"
	invalid := E(502, "Incomplete or unexpected resource response.")
	wrongType := invalid
	if !d.Conditions {
		kind, apiVersion = "PartialObjectMetadata", "meta.k8s.io/v1"
		accept += ";as=" + kind + suffix + ";g=meta.k8s.io;v=v1"
		wrongType = E(406, "This API does not support metadata-only reads.")
	}
	raw, err := req.SetHeader("Accept", accept).DoRaw(ctx)
	if err != nil {
		return page, SDKError(err)
	}
	var rows []customObject
	if name == "" {
		var list struct {
			meta.TypeMeta `json:",inline"`
			meta.ListMeta `json:"metadata"`
			Items         *[]customObject `json:"items"`
		}
		// Preserve the distinction between an omitted field (unchanged nil
		// slice), an explicit null (nil pointer) and an empty array.
		list.Items = &rows
		if strict.UnmarshalCaseSensitivePreserveInts(raw, &list) != nil {
			return page, invalid
		}
		// Unconfirmed APIs must use the conventional list kind.
		listKind := kind + suffix
		if d.Conditions && d.ListKind != "" {
			listKind = d.ListKind
		}
		if list.Kind != listKind || list.APIVersion != apiVersion {
			return page, wrongType
		}
		if list.Items == nil && !d.Conditions && list.ResourceVersion != "" && cursor == "" && list.Continue == "" && (list.RemainingItemCount == nil || *list.RemainingItemCount == 0) {
			return page, nil
		}
		if rows == nil || len(rows) > limit || list.Continue != "" && (list.Continue == cursor || len(list.Continue) > 4096) {
			return page, invalid
		}
		page.Continue, page.Remaining = list.Continue, list.RemainingItemCount
	} else {
		var row customObject
		if strict.UnmarshalCaseSensitivePreserveInts(raw, &row) != nil {
			return page, invalid
		}
		rows = []customObject{row}
	}
	for _, row := range rows {
		if (name != "" || row.APIVersion != "" || row.Kind != "") && (row.APIVersion != apiVersion || row.Kind != kind) {
			return page, wrongType
		}
		m := row.Metadata
		if !Name(m.Name) || m.Namespace != ns || name != "" && m.Name != name || !Name(m.UID) || len(m.UID) > 128 {
			return page, invalid
		}
		item := CustomResourceItem{Name: m.Name, UID: m.UID, CreatedAt: customTime(m.CreationTimestamp)}
		if d.Conditions {
			item.Conditions = customConditions(row.Status)
		}
		page.Items = append(page.Items, item)
	}
	return page, nil
}
