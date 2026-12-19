package app

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/internal/modules"
)

// One handler-wide budget covers every actor and filter. Include the wait for
// a slot in the group deadline, even when another tab joins a running read.
func (s *Server) readManagedWorkloads(ctx context.Context, c *http.Client, kind string, slots chan struct{}) (modules.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)

	parts := make([]modules.Result, len(s.Managed.namespaces))
	var workers sync.WaitGroup
dispatch:
	for i, ns := range s.Managed.namespaces {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			break dispatch
		}
		workers.Go(func() {
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			part, err := s.Modules.ReadKind(ctx, c, s.Cluster.Base, ns, "workloads", kind)
			if err != nil {
				var api *modules.APIError
				if errors.As(err, &api) && api.StatusCode == http.StatusForbidden {
					parts[i].Warnings = []string{ns + " access denied"}
					return
				}
				stop(err)
				return
			}
			for j, warning := range part.Warnings {
				part.Warnings[j] = ns + " · " + warning
			}
			parts[i] = part
		})
	}
	workers.Wait()
	if err := context.Cause(ctx); err != nil {
		return modules.Result{}, err
	}
	result := modules.Result{Module: "workloads", Items: []modules.Item{}, Warnings: []string{}}
	for _, part := range parts {
		result.Items = append(result.Items, part.Items...)
		result.Warnings = append(result.Warnings, part.Warnings...)
	}
	return result, nil
}
