package modules

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/projection"
)

func (r *Registry) ReadPage(ctx context.Context, c *http.Client, base, ns, name, token string) (Result, error) {
	m, ok := r.modules[name]
	if !ok || !r.Enabled(name) || m.viewer == nil {
		return Result{}, &APIError{404, "Unknown resource viewer"}
	}
	if ns != "" && !kube.Label(ns) {
		return Result{}, &APIError{400, "Invalid namespace"}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var pos position
	scope := m.viewer.digest + "/" + ns + "/"
	if !pos.decode(scope, token) || pos.Resource < 0 || pos.Resource >= len(m.resources) {
		return Result{}, &APIError{400, "Invalid or expired cursor. Return to the first page."}
	}
	out := Result{Module: name, Items: []Item{}, Warnings: []string{}}
	clients := kube.NewClients(base, c)
	for pos.Resource < len(m.resources) {
		res := m.resources[pos.Resource]
		err := clients.CheckList(ctx, gvr(res), res.Kind)
		var page resourcePage
		if err == nil {
			page, err = listPage(ctx, clients, res, true, ns, pos.Continue)
		}
		if err != nil {
			var status *kube.Error
			if !errors.As(err, &status) {
				return Result{}, &APIError{502, "Viewer resource read failed"}
			}
			switch status.Code {
			case 410:
				return Result{}, &APIError{410, "The resource list expired. Return to the first page."}
			case 404, 403, 503:
				if len(m.resources) == 1 && status.Code == 403 {
					return Result{}, &APIError{403, "Access denied to requested resources"}
				}
				out.Warnings = append(out.Warnings, fmt.Sprintf("%s: %s", res.Kind, map[int]string{404: "API is not installed", 403: "access denied", 503: "service unavailable"}[status.Code]))
			default:
				return Result{}, &APIError{status.Code, "Could not verify or read the declared API"}
			}
		} else {
			for _, o := range page.Items {
				if o.Metadata.Namespace != "" && (ns == "" || o.Metadata.Namespace == ns) {
					out.Items = append(out.Items, projection.Project(res, o.Object, m.viewer.APIVersion == manifestV2))
				}
			}
		}
		if page.Continue != "" {
			if !pos.advance(page.Continue) {
				return Result{}, &APIError{502, "Repeated Kubernetes cursor"}
			}
		} else {
			pos.Resource++
			pos.Continue = ""
			pos.recent = nil
		}
		if pos.Resource < len(m.resources) && (len(out.Items) > 0 || pos.Continue != "") {
			out.Next = pos.encode(scope)
			if out.Next == "" {
				return Result{}, &APIError{502, "Kubernetes cursor exceeds limit"}
			}
			break
		}
	}
	return out, nil
}
