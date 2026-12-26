package app

import (
	"encoding/json"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
)

const templateBase = "/api/v1/private-templates"

func (s *Server) registerPrivateTemplates(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	for _, suffix := range []string{"", "/{id}/versions/{revision}"} {
		route("GET "+templateBase+suffix, false, s.privateTemplates)
	}
	for _, suffix := range []string{"/review", "/apply"} {
		route("POST "+templateBase+suffix, true, s.privateTemplates)
	}
}

// Keep revisions local to this installation. Portable exports contain only
// the schema and defaults, never the owner, sharing decisions or receipts.
type templateHistory struct {
	Owner, Group, LastRequest, LastIntent string
	Archived                              bool
	Versions                              []client.PrivateTemplateV1
}

func (t templateHistory) visible(user, role string) bool {
	return !t.Archived && len(t.Versions) > 0 && (t.Owner == user || t.Group != "" && role == t.Group)
}
func (t templateHistory) version(i int, user string) client.PrivateTemplateV1 {
	v := t.Versions[i-1]
	v.Owned = t.Owner == user
	v.ReadGroup = t.Group
	return v
}
func validDefaults(d client.TemplateDefaults) bool {
	name, digest, ok := strings.Cut(d.Image, "@")
	if !ok || !validWorkImage(d.Image) || !imageDigestPattern.MatchString(digest) || strings.Contains(path.Base(name), ":") ||
		d.Replicas < 1 || d.Replicas > 1000 || !slices.Contains([]string{"", "amd64", "arm64"}, d.Architecture) ||
		d.StorageClass != "" && len(validation.IsDNS1123Subdomain(d.StorageClass)) != 0 ||
		len(d.Ports) > 32 || len(d.Volumes) > 16 || len(d.Variables) > 64 || d.Ports == nil || d.Volumes == nil || d.Variables == nil {
		return false
	}
	for _, pair := range [][2]string{{d.CPURequest, d.CPULimit}, {d.MemoryRequest, d.MemoryLimit}} {
		if len(pair[0]) > 32 || len(pair[1]) > 32 {
			return false
		}
		q, e := resource.ParseQuantity(pair[0])
		if e != nil || q.Sign() <= 0 {
			return false
		}
		if pair[1] != "" {
			limit, e := resource.ParseQuantity(pair[1])
			if e != nil || limit.Cmp(q) < 0 {
				return false
			}
		}
	}
	for i, p := range d.Ports {
		if p < 1 || p > 65535 || slices.Contains(d.Ports[:i], p) {
			return false
		}
	}
	if (d.ServicePort == nil) != (d.TargetPort == nil) || d.ServicePort != nil && (*d.ServicePort < 1 || *d.ServicePort > 65535 || !slices.Contains(d.Ports, *d.TargetPort)) {
		return false
	}
	for _, p := range []*client.ImageHTTPProbe{d.Liveness, d.Readiness} {
		if p != nil && (!slices.Contains(d.Ports, p.Port) || !strings.HasPrefix(p.Path, "/") || strings.ContainsAny(p.Path, "?#\r\n") || len(p.Path) > 256 || p.InitialDelaySeconds < 0 || p.InitialDelaySeconds > 3600 || p.PeriodSeconds < 1 || p.PeriodSeconds > 3600) {
			return false
		}
	}
	names := map[string]bool{}
	for _, v := range d.Variables {
		if len(v.Name) > 128 || len(validation.IsEnvVarName(v.Name)) != 0 || names[v.Name] || v.Kind != "Secret" && v.Kind != "ConfigMap" {
			return false
		}
		names[v.Name] = true
	}
	for i, v := range d.Volumes {
		if !path.IsAbs(v.MountPath) || v.MountPath == "/" || path.Clean(v.MountPath) != v.MountPath || len(v.MountPath) > 256 || strings.ContainsAny(v.MountPath, "\n\r\x00") {
			return false
		}
		for _, other := range d.Volumes[:i] {
			if strings.HasPrefix(v.MountPath+"/", other.MountPath+"/") || strings.HasPrefix(other.MountPath+"/", v.MountPath+"/") {
				return false
			}
		}
	}
	return true
}
func (s *Server) privateTemplates(w http.ResponseWriter, r *http.Request, _ *http.Client) error {
	p := s.principal(r)
	user := "ingress/" + p.actor
	enabled := s.Mode == "managed" && s.Managed != nil && s.Desk != nil && s.Desk.path != "" && p.actor != "" && p.role != ""
	if enabled && s.Accounts != nil {
		id, ok := s.account(r)
		if !ok || id.Account.ID == "" {
			return kube.E(403, "Sign in again.")
		}
		user = "account/" + id.Account.ID
	}
	id := r.PathValue("id")
	list := r.Method == "GET" && id == ""
	out := client.PrivateTemplateList{Persistent: enabled, Items: []client.PrivateTemplateV1{}}
	if !enabled {
		if list {
			output(w, 200, out)
			return nil
		}
		return kube.E(403, "Use a template file without a persistent managed identity.")
	}
	prefix := "image-templates/v1/" + deskDigest([]byte(s.Cluster.Base)) + "/"
	missing := kube.E(404, "Template version unavailable.")
	if r.Method == "GET" {
		limit := 50
		q := r.URL.Query()
		if q.Has("limit") {
			n, e := strconv.Atoi(q.Get("limit"))
			if e != nil || n < 1 || n > 100 {
				return kube.E(400, "Invalid page size.")
			}
			limit = n
		}
		cursor := q.Get("continue")
		offset := cursor == ""
		var item client.PrivateTemplateV1
		size := 0
		err := s.Desk.db.View(func(tx state.Tx) error {
			if !list {
				n, e := strconv.Atoi(r.PathValue("revision"))
				var t templateHistory
				if e != nil || n < 1 || !kube.Label(id) || json.Unmarshal(tx.Get(state.Meta, prefix+id), &t) != nil || !t.visible(user, p.role) || n > len(t.Versions) {
					return missing
				}
				item = t.version(n, user)
				return nil
			}
			return tx.EachPrefix(state.Meta, prefix, func(key string, b []byte) error {
				var t templateHistory
				if out.Continue != "" || json.Unmarshal(b, &t) != nil || !t.visible(user, p.role) {
					return nil
				}
				token := lbToken([]any{prefix, user, p.role, limit, key, len(t.Versions)})
				if !offset {
					offset = cursor == token
					if !offset {
						return nil
					}
				}
				v := t.version(len(t.Versions), user)
				data, _ := json.Marshal(v)
				if len(out.Items) >= limit || size+len(data) > 500<<10 {
					out.Continue = token
					return nil
				}
				out.Items = append(out.Items, v)
				size += len(data) + 1
				return nil
			})
		})
		if err != nil {
			return storeError(err)
		}
		if !list {
			output(w, 200, item)
			return nil
		}
		if !offset {
			return kube.E(409, "Refresh the template list.")
		}
		output(w, 200, out)
		return nil
	}
	if p.role != "administrator" || !s.writable(r) {
		return kube.E(403, "A write-enabled administrator is required.")
	}
	var in client.PrivateTemplateInput
	if err := decodeLimit(w, r, &in, 16<<10); err != nil {
		return err
	}
	bad := kube.E(400, "Check the version, name and reusable template settings.")
	if in.SchemaVersion != 1 || !kube.Label(in.Id) || !kube.Label(in.RequestId) || len(in.Description) > 300 || in.ExpectedRevision < 0 {
		return bad
	}
	switch in.Action {
	case "create", "revise":
		if in.Defaults == nil || !validDefaults(*in.Defaults) || in.ReadGroup != "" {
			return bad
		}
	case "share", "archive":
		if in.Defaults != nil || in.Description != "" || !slices.Contains([]string{"", "administrator", "operator", "viewer"}, in.ReadGroup) || in.Action == "archive" && in.ReadGroup != "" {
			return bad
		}
	default:
		return bad
	}
	apply := r.URL.Path == templateBase+"/apply"
	if apply && in.Confirm != in.Id {
		return kube.E(403, "Confirm the exact template name.")
	}
	review := in.ReviewId
	in.Confirm = ""
	in.ReviewId = ""
	key := prefix + in.Id
	intent := sgDigest([]any{key, user, in})
	bind := func(expiry string) string {
		return expiry + "." + lbToken([]any{"private-template", intent, expiry, p.role})
	}
	now := time.Now()
	if apply {
		stamp, _, _ := strings.Cut(review, ".")
		n, e := strconv.ParseInt(stamp, 10, 64)
		if e != nil || n <= now.Unix() || bind(stamp) != review {
			return kube.E(403, "Review the template again with this identity.")
		}
	}
	var result client.PrivateTemplateResult
	run := s.Desk.db.View
	if apply {
		run = s.Desk.db.Update
	}
	err := run(func(tx state.Tx) error {
		var t templateHistory
		conflict := kube.E(409, "The template changed or its name is unavailable. Refresh and review again.")
		raw := tx.Get(state.Meta, key)
		if raw != nil {
			if json.Unmarshal(raw, &t) != nil || t.Owner != user || len(t.Versions) == 0 {
				return conflict
			}
			if apply && t.LastRequest == in.RequestId && t.LastIntent == intent {
				result.Item = t.version(len(t.Versions), user)
				result.Message = "Change already applied."
				return nil
			}
			if in.Action == "create" || t.Archived || len(t.Versions) != in.ExpectedRevision || len(t.Versions) >= 50 || in.RequestId == t.LastRequest {
				return conflict
			}
			result.Item = t.version(len(t.Versions), user)
		} else {
			if in.Action != "create" || in.ExpectedRevision != 0 {
				return conflict
			}
			count := 0
			if err := tx.EachPrefix(state.Meta, prefix, func(string, []byte) error { count++; return nil }); err != nil {
				return err
			}
			if count >= 100 {
				return kube.E(409, "Template storage has reached its limit.")
			}
			t.Owner = user
			result.Item = client.PrivateTemplateV1{Id: in.Id, Owner: p.actor, Owned: true, SchemaVersion: 1}
		}
		v := &result.Item
		switch in.Action {
		case "archive":
			t.Archived = true
			t.Group = ""
		case "share":
			t.Group = in.ReadGroup
		default:
			v.Description = in.Description
			v.Defaults = *in.Defaults
		}
		v.Revision = len(t.Versions) + 1
		v.ReadGroup = t.Group
		v.Digest = "sha256:" + sgDigest(v.Defaults)
		result.Message = "Review " + in.Action + " for " + in.Id + ". Running workloads are unchanged."
		if !apply {
			expiry := now.Add(5 * time.Minute)
			result.ReviewId = bind(strconv.FormatInt(expiry.Unix(), 10))
			result.ExpiresAt = expiry.UTC().Format(time.RFC3339)
			return nil
		}
		result.Message = "Template " + in.Id + " updated. Running workloads are unchanged."
		t.LastRequest = in.RequestId
		t.LastIntent = intent
		t.Versions = append(t.Versions, *v)
		return putRecord(tx, state.Meta, key, t)
	})
	if err != nil {
		return storeError(err)
	}
	output(w, 200, result)
	return nil
}
