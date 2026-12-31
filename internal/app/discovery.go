package app

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func (s *Server) discoverApplications(d *catalog.Discovery, detail bool) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		w.Header().Set("Cache-Control", "private, no-store")
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			return kube.E(400, "Invalid application query")
		}
		keys := []string{"q", "publisher", "category", "architecture", "cursor", "limit", "signed"}
		if detail {
			keys = []string{"digest"}
		}
		for k, v := range q {
			if !slices.Contains(keys, k) || len(v) != 1 {
				return kube.E(400, "Unexpected or repeated parameter")
			}
		}
		// Cluster bearer tokens require independent verification before revealing
		// publisher data. The public empty state needs no Kubernetes request.
		if s.Mode == "cluster" && d.HasOffers() {
			if err := kube.VerifyCaller(r.Context(), c, s.Cluster.Base); err != nil {
				return err
			}
		}
		d.CheckUpdates(r.Context())
		var result any
		if detail {
			key := catalog.ApplicationIdentity{Publisher: r.PathValue("publisher"), Repository: r.PathValue("repo"), ID: r.PathValue("id"), Version: r.PathValue("version"), Digest: q.Get("digest")}
			result, err = d.Detail(r.Context(), key)
		} else {
			if q.Has("signed") && q.Get("signed") != "true" && q.Get("signed") != "false" {
				return kube.E(400, "Invalid signed filter")
			}
			limit := 25
			if q.Has("limit") {
				limit, err = strconv.Atoi(q.Get("limit"))
				if err != nil || limit < 1 {
					return kube.E(400, "Invalid page size")
				}
			}
			result, err = d.Search(r.Context(), catalog.ApplicationQuery{Text: q.Get("q"), Publisher: q.Get("publisher"), Category: q.Get("category"), Architecture: q.Get("architecture"), Cursor: q.Get("cursor"), Limit: limit, IncludeLegacy: q.Get("signed") != "true" && s.canReviewExtensions(r)})
		}
		switch {
		case errors.Is(err, catalog.ErrQuery):
			return kube.E(400, "Invalid application query")
		case errors.Is(err, catalog.ErrCursor):
			return kube.E(409, "Refresh application search")
		case errors.Is(err, catalog.ErrDetail):
			return kube.E(404, "Verified application details unavailable")
		case err != nil:
			return err
		}
		output(w, http.StatusOK, result)
		return nil
	}
}

func (s *Server) applicationIcon(d *catalog.Discovery) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		w.Header().Set("Cache-Control", "private, no-store")
		if s.Mode == "cluster" {
			if err := kube.VerifyCaller(r.Context(), c, s.Cluster.Base); err != nil {
				return err
			}
		}
		d.CheckUpdates(r.Context())
		data, err := d.Icon(r.PathValue("digest"))
		if err != nil {
			return kube.E(404, "Application icon unavailable")
		}
		w.Header().Set("Content-Type", http.DetectContentType(data))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		bodyFailures.writeBody(w, data)
		return nil
	}
}
