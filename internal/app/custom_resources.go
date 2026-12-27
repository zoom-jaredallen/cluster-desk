package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func (s *Server) registerCustomResources(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	const path = "GET /api/v1/namespaces/{ns}/custom-resources/{typeId}"
	route("GET /api/v1/operations/custom-resource-types", false, s.customResourceTypes)
	route(path, false, s.customResourceRead)
	route(path+"/{name}", false, s.customResourceRead)
}

func (s *Server) customResourceScope(r *http.Request, ns string) (string, error) {
	if !kube.Label(ns) {
		return "", kube.E(400, "Choose one namespace.")
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return "", err
	}
	if len(s.CustomResources) == 0 {
		return "", kube.E(404, "Custom resource discovery is disabled.")
	}
	p := s.principal(r)
	return lbToken([]any{"custom-resources:v1", s.Cluster.Base, s.Mode, p.actor, p.role, ns}), nil
}

// The prefix selects one approved rule without enumerating unrelated groups.
// The suffix binds its live identity, served versions and definition coverage.
func customTypeID(scope string, d kube.CustomResourceDefinition) string {
	return lbToken([]any{scope, d.CustomResourceRule}) + "." + lbToken([]any{scope, d})
}

func (s *Server) customViewer(d kube.CustomResourceDefinition, version string) string {
	if s.Modules == nil {
		return ""
	}
	for _, m := range s.Modules.Extensions(false).Items {
		if !m.Enabled || !m.Verified {
			continue
		}
		for _, p := range m.Permissions {
			if p.Group == d.Group && p.Resource == d.Resource && p.Kind == d.Kind && p.Verb == "list" && slices.Contains(d.Versions, p.Version) && (version == "" || p.Version == version) {
				return m.Name
			}
		}
	}
	return ""
}

func (s *Server) customResourceTypes(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q) != 1 || len(q["namespace"]) != 1 {
		return kube.E(400, "Specify one namespace.")
	}
	ns := q.Get("namespace")
	scope, err := s.customResourceScope(r, ns)
	if err != nil {
		return err
	}
	out := client.CustomResourceTypes{Items: []client.CustomResourceType{}, Warnings: []string{}}
	clients := kube.NewClients(s.Cluster.Base, h)
	var incomplete, unconfirmed bool
	for _, rule := range s.CustomResources {
		// One broken API cannot consume the whole route deadline.
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		d, err := clients.ResolveCustomResource(ctx, rule, ns)
		cancel()
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		if err != nil {
			incomplete = true
			continue
		}
		unconfirmed = unconfirmed || d.DefinitionUID == ""
		out.Items = append(out.Items, client.CustomResourceType{
			TypeId: customTypeID(scope, d), Group: d.Group, Kind: d.Kind, Resource: d.Resource, Versions: d.Versions, PreferredVersion: d.PreferredVersion,
			Scope: "Namespaced", Confirmed: d.DefinitionUID != "", Conditions: d.Conditions, Viewer: s.customViewer(d, ""),
		})
	}
	if incomplete {
		out.Warnings = append(out.Warnings, "Some APIs could not be discovered or authorized. Results cover only accessible resources.")
	}
	if unconfirmed {
		out.Warnings = append(out.Warnings, "Some definitions could not be confirmed. Only explicitly approved API mappings are shown.")
	}
	return diagnosticOutput(r.Context(), w, out)
}

// Provider continuation data may include opaque private payloads. Seal it for
// this selection and invalidate it on process restart or a change of scope.
var customResourceCursor = func() cipher.AEAD {
	key := make([]byte, 32)
	rand.Read(key)
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCMWithRandomNonce(block)
	return aead
}()

type customSelection struct {
	version, uid, cursor string
	limit                int
	binding              []byte
}

func parseCustomSelection(r *http.Request) (customSelection, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	s := customSelection{version: q.Get("version"), uid: q.Get("uid"), limit: 50}
	invalid := kube.E(400, "Invalid resource query.")
	if err != nil || !kube.Label(s.version) {
		return s, invalid
	}
	keys := []string{"version", "limit", "cursor"}
	if r.PathValue("name") != "" {
		keys = []string{"version", "uid"}
		if !kube.Name(s.uid) || !logbookUID(s.uid) {
			return s, invalid
		}
	}
	for k, v := range q {
		if !slices.Contains(keys, k) || len(v) != 1 || v[0] == "" {
			return s, invalid
		}
	}
	if q.Has("limit") {
		s.limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || s.limit < 1 || s.limit > 100 {
			return s, invalid
		}
	}
	s.binding = []byte(lbToken([]any{r.PathValue("typeId"), s.version, s.limit}))
	if token := q.Get("cursor"); token != "" {
		if len(token) > 8192 {
			return s, invalid
		}
		encoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
		if err != nil {
			return s, invalid
		}
		clear, err := customResourceCursor.Open(nil, nil, encoded, s.binding)
		if err != nil {
			return s, kube.E(400, "Invalid resource cursor. Return to the first page.")
		}
		s.cursor = string(clear)
	}
	return s, nil
}

func (s *Server) customResourceRead(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ns, id, name := r.PathValue("ns"), r.PathValue("typeId"), r.PathValue("name")
	scope, err := s.customResourceScope(r, ns)
	if err != nil {
		return err
	}
	selection, err := parseCustomSelection(r)
	if err != nil {
		return err
	}
	stale := kube.E(409, "This API selection changed. Refresh discovery.")
	prefix, _, _ := strings.Cut(id, ".")
	at := slices.IndexFunc(s.CustomResources, func(rule kube.CustomResourceRule) bool { return prefix == lbToken([]any{scope, rule}) })
	if at < 0 || len(id) != 129 {
		return stale
	}
	clients := kube.NewClients(s.Cluster.Base, h)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	d, err := clients.ResolveCustomResource(ctx, s.CustomResources[at], ns)
	if err != nil {
		var status *kube.Error
		if errors.As(err, &status) && (status.Code == 404 || status.Code == 409) {
			return stale
		}
		return diagnosticReadError(err, "Could not verify resource access. Refresh discovery.")
	}
	if customTypeID(scope, d) != id || !slices.Contains(d.Versions, selection.version) {
		return stale
	}
	page, err := clients.CustomResourcePage(ctx, d, ns, selection.version, name, selection.cursor, selection.limit)
	if err != nil {
		var status *kube.Error
		if errors.As(err, &status) {
			switch status.Code {
			case 406:
				return kube.E(406, "This API does not support the approved representation. No fallback was attempted.")
			case 410:
				return kube.E(410, "The resource list expired. Return to the first page.")
			case 404:
				return kube.E(404, "The resource is no longer available. Refresh discovery.")
			}
		}
		return diagnosticReadError(err, "Could not read the selected resource.")
	}
	out := client.CustomResourceList{Items: []client.CustomResourceInstance{}}
	for _, row := range page.Items {
		item := client.CustomResourceInstance{Name: row.Name, UID: row.UID, CreatedAt: row.CreatedAt, Version: selection.version, Conditions: []client.CustomResourceCondition{}}
		for _, condition := range row.Conditions {
			item.Conditions = append(item.Conditions, client.CustomResourceCondition(condition))
		}
		out.Items = append(out.Items, item)
	}
	if name != "" {
		if len(out.Items) != 1 || out.Items[0].UID != selection.uid {
			return kube.E(409, "This resource was replaced. Refresh the list before inspecting it.")
		}
		return diagnosticOutput(ctx, w, client.CustomResourceDetail{Item: out.Items[0], Viewer: s.customViewer(d, selection.version)})
	}
	if page.Continue != "" {
		out.NextCursor = base64.RawURLEncoding.EncodeToString(customResourceCursor.Seal(nil, nil, []byte(page.Continue), selection.binding))
	}
	if selection.cursor == "" {
		total := len(out.Items)
		if page.Continue == "" {
			out.Total = &total
		} else if page.Remaining != nil && *page.Remaining >= 0 && *page.Remaining < 1<<31 {
			total += int(*page.Remaining)
			out.Total = &total
		}
	}
	return diagnosticOutput(ctx, w, out)
}
