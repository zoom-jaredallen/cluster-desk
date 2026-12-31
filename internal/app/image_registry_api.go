package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	strict "sigs.k8s.io/json"
)

const imagePageSize = 100
const imagePageBytes = 512 << 10

func (s *Server) registerImageRegistry(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET /api/v1/namespaces/{ns}/image-registries", false, s.imageRegistry)
	route("GET /api/v1/namespaces/{ns}/image-registries/{id}/tags", false, s.imageRegistry)
	route("POST /api/v1/namespaces/{ns}/images/resolve", false, s.imageRegistry)
}
func (s *Server) registryAccess(r *http.Request, h *http.Client) ([]imageProfileConfig, error) {
	ns := r.PathValue("ns")
	if !kube.Label(ns) {
		return nil, kube.E(400, "Invalid namespace.")
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return nil, err
	}
	cfg, err := s.imageProfiles(ns)
	if err != nil || len(cfg) == 0 {
		return nil, err
	}
	q := workloadRequest{ctx: r.Context(), ns: ns, clients: kube.NewClients(s.Cluster.Base, h)}
	ok, err := q.allowed("apps", "deployments", "list", "")
	if err != nil {
		if r.Context().Err() != nil {
			return nil, r.Context().Err()
		}
		var upstream *kube.Error
		if !errors.As(err, &upstream) || upstream.Code != 403 && upstream.Code != 401 {
			return nil, kube.E(503, "Deployment inventory permission could not be checked.")
		}
	}
	if !ok {
		return nil, kube.E(403, "Deployment inventory permission is required for image inspection.")
	}
	return cfg, nil
}
func registryByID(profiles []imageProfileConfig, id, dir string) (imageSource, error) {
	for _, p := range profiles {
		if p.ID == id {
			return p.source(dir)
		}
	}
	return imageSource{}, kube.E(403, "Registry profile unavailable in this namespace.")
}
func (s *Server) imageRegistry(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	ctx, cancel := context.WithTimeout(r.Context(), imageReadTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	profiles, err := s.registryAccess(r, h)
	if err != nil {
		return err
	}
	ns, id := r.PathValue("ns"), r.PathValue("id")
	bad := kube.E(400, "Check the repository, page size and continuation token.")
	if r.Method == "POST" {
		if r.URL.RawQuery != "" {
			return bad
		}
		var in client.ImageSelection
		if err := decodeLimit(w, r, &in, 4096); err != nil {
			return err
		}
		if in.ExpectedDigest != "" && !imageDigestPattern.MatchString(in.ExpectedDigest) {
			return kube.E(400, "Expected image digest must be a SHA-256 digest.")
		}
		source, err := registryByID(profiles, in.Profile, s.ImageRegistryDir)
		if err != nil {
			return err
		}
		result, err := source.resolve(ctx, ns, in.Repository, in.Reference)
		if err != nil {
			return err
		}
		if in.ExpectedDigest != "" && in.ExpectedDigest != result.digest {
			return kube.E(409, "The tag changed. Refresh and review the new image digest.")
		}
		out := client.ImageResolution{Image: source.host + "/" + in.Repository + "@" + result.digest, Digest: result.digest, Platforms: result.platforms, ObservedAt: time.Now().UTC().Format(time.RFC3339), State: "complete", Consumers: []string{}, CachedOn: []string{}, Warnings: []string{}}
		if result.incomplete {
			out.State = "partial"
			out.Warnings = append(out.Warnings, "Some image descriptors have unknown platforms.")
		} else if len(out.Platforms) == 0 {
			out.State = "incompatible"
		}
		s.imageObservations(r, h, ns, &out)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		output(w, 200, out)
		return nil
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return bad
	}
	for k, v := range params {
		if len(v) != 1 || k != "limit" && k != "continue" && (k != "repository" || id == "") {
			return bad
		}
	}
	limit := 50
	if params.Has("limit") {
		limit, err = strconv.Atoi(params.Get("limit"))
		if err != nil || limit < 1 || limit > imagePageSize {
			return bad
		}
	}
	repo := params.Get("repository")
	p := s.principal(r)
	encode := func(v string) string {
		prefix := base64.RawURLEncoding.EncodeToString([]byte(v))
		return prefix + "." + lbToken([]any{"images:v2", s.Cluster.Base, s.Mode, p.actor, p.role, profiles, ns, id, repo, limit, prefix})
	}
	last := ""
	if cursor := params.Get("continue"); cursor != "" {
		if len(cursor) > 256 {
			return bad
		}
		prefix, _, _ := strings.Cut(cursor, ".")
		value, e := base64.RawURLEncoding.DecodeString(prefix)
		if e != nil || len(value) == 0 || encode(string(value)) != cursor {
			return bad
		}
		last = string(value)
	}
	if id == "" {
		offset := 0
		if last != "" {
			offset, err = strconv.Atoi(last)
			if err != nil || offset < 0 {
				return bad
			}
		}
		page := client.ImageProfiles{Items: []client.ImageProfile{}}
		index := 0
		for _, profile := range profiles {
			credential := "anonymous"
			if profile.TokenFile != "" {
				credential = "configured"
			}
			for _, repository := range profile.Repositories {
				index++
				if index <= offset {
					continue
				}
				if len(page.Items) == limit {
					page.Continue = encode(strconv.Itoa(offset + limit))
					output(w, 200, page)
					return nil
				}
				page.Items = append(page.Items, client.ImageProfile{Id: profile.ID, Host: profile.Host, Repository: repository, Credentials: credential})
			}
		}
		output(w, 200, page)
		return nil
	}
	src, err := registryByID(profiles, id, s.ImageRegistryDir)
	if err != nil {
		return err
	}
	if !src.permits(ns, repo) {
		return kube.E(403, "Repository outside the approved scope.")
	}
	page, next, err := src.tags(ctx, repo, last, limit)
	if err != nil {
		return err
	}
	if next != "" {
		page.Continue = encode(next)
	}
	output(w, 200, page)
	return nil
}

func (s imageSource) tags(ctx context.Context, repo, last string, limit int) (client.ImageTags, string, error) {
	invalid := kube.E(502, "Registry returned an invalid tag page.")
	page := client.ImageTags{Tags: []string{}}
	if last != "" && !imageTagPattern.MatchString(last) {
		return page, "", invalid
	}
	ask := min(limit+1, imagePageSize)
	query := url.Values{"n": {strconv.Itoa(ask)}}
	if last != "" {
		query.Set("last", last)
	}
	response, err := s.fetch(ctx, repo, "tags/list?"+query.Encode(), "")
	if err != nil {
		return page, "", err
	}
	var tags struct {
		Name string          `json:"name"`
		Tags json.RawMessage `json:"tags"`
	}
	var names []string
	issues, err := strict.UnmarshalStrict(response.body, &tags, strict.DisallowDuplicateFields)
	if err != nil || len(issues) != 0 || tags.Name != repo || json.Unmarshal(tags.Tags, &names) != nil || len(names) > ask {
		return page, "", invalid
	}
	previous := last
	asciiOrder, foldedOrder := true, true
	for _, tag := range names {
		if !imageTagPattern.MatchString(tag) {
			return page, "", invalid
		}
		// OCI permits lexical order. Existing Distribution registries also
		// use byte order. Verify forward progress in either ordering.
		asciiOrder = asciiOrder && previous < tag
		foldedOrder = foldedOrder && strings.ToLower(previous) < strings.ToLower(tag)
		if !asciiOrder && !foldedOrder {
			return page, "", invalid
		}
		previous = tag
	}
	links := response.headers.Values("Link")
	if len(links) != 0 && (len(names) == 0 || len(links) != 1 || !s.validTagLink(links[0], repo, previous, ask)) {
		return page, "", invalid
	}
	page.Tags = append(page.Tags, names[:min(limit, len(names))]...)
	if len(links) != 0 || len(names) > limit || len(names) == imagePageSize {
		return page, page.Tags[len(page.Tags)-1], nil
	}
	return page, "", nil
}

var imageNextLink = regexp.MustCompile(`^<([^<>]+)>[ \t]*;[ \t]*rel[ \t]*=[ \t]*(?:"next"|next)$`)

// A Link only supplies evidence of another page. Construct the next request
// from the approved origin, repository and last validated tag.
func (s imageSource) validTagLink(link, repo, last string, max int) bool {
	m := imageNextLink.FindStringSubmatch(strings.TrimSpace(link))
	if m == nil {
		return false
	}
	u, err := url.Parse(m[1])
	if err != nil || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.RawPath != "" ||
		u.Host != "" && u.Host != s.host || u.Scheme != "" && (u.Scheme != "https" || u.Host != s.host) ||
		u.Path != "" && u.Path != "/v2/"+repo+"/tags/list" {
		return false
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil || !slices.Equal(query["last"], []string{last}) || len(query) > 2 {
		return false
	}
	if len(query) == 1 {
		return true
	}
	n, err := strconv.Atoi(query.Get("n"))
	return err == nil && n >= 1 && n <= max && len(query["n"]) == 1
}

// Cache visibility never proves a pull. One capped page per optional join.
func (s *Server) imageObservations(r *http.Request, h *http.Client, ns string, out *client.ImageResolution) {
	c := kube.NewClients(s.Cluster.Base, h)
	platformsComplete := out.State != "partial"
	partial := func(msg string) {
		out.Warnings = append(out.Warnings, msg)
		if out.State == "complete" {
			out.State = "partial"
		}
	}
	deployments, more, err := imageObservationPage[imageDeployment](r.Context(), c, ns, "apps", "deployments", "Deployment")
	if err != nil {
		partial("Deployment consumers unavailable.")
	} else {
		for _, d := range deployments {
			pod := d.Spec.Template.Spec
			matchesImage := func(container core.Container) bool { return container.Image == out.Image }
			if slices.ContainsFunc(pod.Containers, matchesImage) || slices.ContainsFunc(pod.InitContainers, matchesImage) {
				out.Consumers = append(out.Consumers, d.Name)
			}
		}
		if more {
			partial("Only the first page of Deployments was checked.")
		}
	}
	if s.Mode == "managed" && !s.allNamespaceAdmin(r) {
		partial("Node visibility is restricted.")
		return
	}
	nodes, more, err := imageNodeObservations(r.Context(), c)
	if err != nil {
		partial("Node platforms and cache hints unavailable.")
		return
	}
	compatible, unknown := 0, false
	for _, n := range nodes {
		p := n.Status.NodeInfo
		switch {
		case !knownImagePlatform(p.OperatingSystem, p.Architecture):
			unknown = true
		case p.OperatingSystem == "linux" && slices.Contains(out.Platforms, p.Architecture):
			compatible++
		}
		if slices.ContainsFunc(n.Status.Images, func(image core.ContainerImage) bool { return slices.Contains(image.Names, out.Image) }) {
			out.CachedOn = append(out.CachedOn, n.Name)
		}
	}
	if more {
		partial("Only the first page of node caches was checked.")
	}
	if unknown {
		partial("Some nodes have unknown platforms.")
	}
	if !more && !unknown && platformsComplete && len(out.Platforms) > 0 {
		out.CompatibleNodes = &compatible
	}
}

type imageDeployment struct {
	kube.ItemType   `json:",inline"`
	apps.Deployment `json:",inline"`
}

func (r *imageDeployment) observedType() kube.ItemType { return r.ItemType }

type imageNode struct {
	kube.ItemType `json:",inline"`
	core.Node     `json:",inline"`
}

func (r *imageNode) observedType() kube.ItemType { return r.ItemType }

func imageNodeObservations(ctx context.Context, c *kube.Clients) ([]*core.Node, bool, error) {
	rows, more, err := imageObservationPage[imageNode](ctx, c, "", "", "nodes", "Node")
	if err != nil {
		return nil, false, err
	}
	nodes := make([]*core.Node, len(rows))
	for i, row := range rows {
		row.Node.TypeMeta = row.ItemType.Meta()
		nodes[i] = &row.Node
	}
	return nodes, more, nil
}

type imageInventoryItem[T any] interface {
	*T
	meta.Object
	observedType() kube.ItemType
}

func imageObservationPage[T any, Item imageInventoryItem[T]](ctx context.Context, c *kube.Clients, ns, group, resource, kind string) ([]Item, bool, error) {
	gvr := schema.GroupVersionResource{Group: group, Version: "v1", Resource: resource}
	query := kube.PageQuery{Limit: imagePageSize}
	raw, err := c.ViewerPage(ctx, gvr, ns, query)
	if err != nil {
		return nil, false, err
	}
	res := kube.PageResource{GroupVersionResource: gvr, Kind: kind}
	page, err := kube.DecodeResourcePage[Item](raw, res, query)
	invalid := kube.E(502, "Kubernetes returned incomplete image inventory.")
	if err != nil || page.ResourceVersion == "" {
		return nil, false, invalid
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if page.RemainingItemCount != nil && *page.RemainingItemCount < 0 {
		return nil, false, invalid
	}
	names, uids := map[string]bool{}, map[types.UID]bool{}
	for _, item := range page.Items {
		if item == nil || !storageIdentity(item, ns, "") || names[item.GetName()] || uids[item.GetUID()] {
			return nil, false, invalid
		}
		if !item.observedType().Matches(res) {
			return nil, false, invalid
		}
		names[item.GetName()], uids[item.GetUID()] = true, true
	}
	return page.Items, page.Continue != "" || page.RemainingItemCount != nil && *page.RemainingItemCount > 0, nil
}
