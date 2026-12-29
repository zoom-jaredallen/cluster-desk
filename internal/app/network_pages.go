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
	var rows []T
	return walkCursors(ctx, budget.size, budget.pages, func(opts meta.ListOptions) (string, error) {
		page, next, err := read(opts)
		if err != nil {
			return "", err
		}
		if len(page) > budget.size {
			return "", errBadPage
		}
		budget.rows -= len(page)
		if budget.rows < 0 || budget.rows == 0 && next != "" {
			return "", errReadBudget
		}
		rows = page
		return next, nil
	}, func() error { return visit(rows) })
}

// A streaming reader can omit visit when it stages all results privately.
// Published partial pages must pass the cursor checks before the visit.
func walkCursors(ctx context.Context, size, pages int, read func(meta.ListOptions) (string, error), visit func() error) error {
	opts := meta.ListOptions{Limit: int64(size)}
	seen := map[string]bool{}
	for range pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		next, err := read(opts)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if seen[next] {
			return errBadPage
		}
		if visit != nil {
			if err := visit(); err != nil {
				return err
			}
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
func scopedPages[T any, P interface {
	*T
	GetNamespace() string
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
		return kube.E(502, "The cluster returned an invalid resource inventory page.")
	case errReadBudget:
		return kube.E(503, "The resource inventory exceeded the request limit.")
	default:
		return kube.SDKError(err)
	}
}
