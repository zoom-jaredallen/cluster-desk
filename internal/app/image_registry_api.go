package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func (s *Server) registerImageRegistry(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET /api/v1/namespaces/{ns}/image-registries", false, s.imageRegistry)
	route("GET /api/v1/namespaces/{ns}/image-registries/{id}/tags", false, s.imageRegistry)
	route("POST /api/v1/namespaces/{ns}/images/resolve", false, s.imageRegistry)
}
func (s *Server) registryAccess(r *http.Request, h *http.Client) ([]imageProfileConfig, error) {
	ns := r.PathValue("ns")
	if _, err := s.operationsAccess(r, ns); err != nil {
		return nil, err
	}
	cfg, err := s.imageProfiles(ns)
	if err != nil || len(cfg) == 0 {
		return nil, err
	}
	q := workloadRequest{ctx: r.Context(), ns: ns, clients: kube.NewClients(s.Cluster.Base, h)}
	ok, err := q.allowed("apps", "deployments", "list", "")
	if err != nil || !ok {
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
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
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
		if err != nil || limit < 1 || limit > 100 {
			return bad
		}
	}
	repo := params.Get("repository")
	p := s.principal(r)
	encode := func(v string) string {
		prefix := base64.RawURLEncoding.EncodeToString([]byte(v))
		return prefix + "." + lbToken([]any{"images:v1", s.Cluster.Base, s.Mode, p.actor, p.role, profiles, ns, id, repo, limit, prefix})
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
	query := url.Values{"n": {strconv.Itoa(limit + 1)}}
	if last != "" {
		query.Set("last", last)
	}
	data, _, err := src.read(ctx, repo, "tags/list?"+query.Encode(), "")
	if err != nil {
		return err
	}
	var tags struct {
		Name string
		Tags []string
	}
	invalid := kube.E(502, "Registry returned an invalid tag page.")
	if json.Unmarshal(data, &tags) != nil || tags.Name != repo || len(tags.Tags) > limit+1 {
		return invalid
	}
	page := client.ImageTags{Tags: []string{}}
	for _, tag := range tags.Tags {
		if !imageTagPattern.MatchString(tag) || tag == last || slices.Contains(page.Tags, tag) {
			return invalid
		}
		if len(page.Tags) == limit {
			page.Continue = encode(page.Tags[limit-1])
			break
		}
		page.Tags = append(page.Tags, tag)
	}
	output(w, 200, page)
	return nil
}

// Cache visibility never proves a pull. One capped page per optional join.
func (s *Server) imageObservations(r *http.Request, h *http.Client, ns string, out *client.ImageResolution) {
	c := kube.NewClients(s.Cluster.Base, h)
	opts := meta.ListOptions{Limit: 100}
	partial := func(msg string) {
		out.Warnings = append(out.Warnings, msg)
		if out.State == "complete" {
			out.State = "partial"
		}
	}
	apps, err := c.AppsV1()
	if err == nil {
		list, e := apps.Deployments(ns).List(r.Context(), opts)
		err = e
		if e == nil {
			for _, d := range list.Items {
				if d.Namespace != ns {
					continue
				}
				for _, container := range d.Spec.Template.Spec.Containers {
					if container.Image == out.Image {
						out.Consumers = append(out.Consumers, d.Name)
						break
					}
				}
			}
			if list.Continue != "" {
				partial("Only the first 100 Deployments were checked.")
			}
		}
	}
	if err != nil {
		partial("Deployment consumers unavailable.")
	}
	if s.Mode == "managed" && !s.allNamespaceAdmin(r) {
		partial("Node visibility is restricted.")
		return
	}
	core, err := c.CoreV1()
	if err == nil {
		nodes, e := core.Nodes().List(r.Context(), opts)
		err = e
		if e == nil {
			compatible := 0
			for _, n := range nodes.Items {
				if n.Status.NodeInfo.OperatingSystem == "linux" && slices.Contains(out.Platforms, n.Status.NodeInfo.Architecture) {
					compatible++
				}
				for _, image := range n.Status.Images {
					if slices.Contains(image.Names, out.Image) {
						out.CachedOn = append(out.CachedOn, n.Name)
						break
					}
				}
			}
			if nodes.Continue != "" {
				partial("Only the first 100 node caches were checked.")
			} else if len(out.Platforms) > 0 {
				out.CompatibleNodes = &compatible
			}
		}
	}
	if err != nil {
		partial("Node platforms and cache hints unavailable.")
	}
}
