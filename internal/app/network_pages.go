package app

import (
	"context"
	"errors"

	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type pageBudget struct{ size, pages, rows int }

var (
	errBadPage    = errors.New("invalid resource page or repeated continuation")
	errReadBudget = errors.New("resource list exceeded its read budget")
)

// Discard the caller's accumulated observations on any error. Never resume
// expired tokens with a replacement from a different snapshot.
func walkPages[T any](ctx context.Context, budget pageBudget, read func(meta.ListOptions) ([]T, string, error), visit func([]T) error) error {
	opts := meta.ListOptions{Limit: int64(budget.size)}
	seen := map[string]bool{}
	for range budget.pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		rows, next, err := read(opts)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(rows) > budget.size || seen[next] {
			return errBadPage
		}
		budget.rows -= len(rows)
		if budget.rows < 0 || budget.rows == 0 && next != "" {
			return errReadBudget
		}
		if err := visit(rows); err != nil {
			return err
		}
		if next == "" {
			return ctx.Err()
		}
		seen[next] = true
		opts.Continue = next
	}
	return errReadBudget
}

// Scope checks apply before a row can contribute to a selector or ownership
// check. An empty namespace is intentional for cluster-wide reads.
func networkPages[T any, P interface {
	*T
	meta.Object
}](ctx context.Context, ns string, read func(meta.ListOptions) ([]T, string, error), visit func(*T)) error {
	err := walkPages(ctx, pageBudget{size: 100, pages: 64, rows: 5000}, read, func(rows []T) error {
		if rows == nil {
			return errBadPage
		}
		for i := range rows {
			if ns != "" && P(&rows[i]).GetNamespace() != ns {
				return errBadPage
			}
			visit(&rows[i])
		}
		return nil
	})
	switch err {
	case nil:
		return nil
	case errBadPage:
		return kube.E(502, "The cluster returned an invalid network inventory page.")
	case errReadBudget:
		return kube.E(503, "The network inventory exceeded the request limit.")
	default:
		return kube.SDKError(err)
	}
}
