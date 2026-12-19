package app

import (
	"context"
	"errors"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	evidencePageSize = 500
	evidenceMaxPages = 20
	evidenceMaxItems = 5000
)

var errIncompleteEvidence = errors.New("incomplete Kubernetes evidence list")

// Keep partial work local to the caller until every page succeeds. Never
// resume expired tokens with a replacement from a different snapshot.
func evidencePages[L meta.ListInterface, T any](ctx context.Context, list func(context.Context, meta.ListOptions) (L, error), items func(L) []T, visit func([]T)) error {
	opts := meta.ListOptions{Limit: evidencePageSize}
	seen := map[string]bool{}
	remaining := evidenceMaxItems
	for range evidenceMaxPages {
		if err := ctx.Err(); err != nil {
			return err
		}
		page, err := list(ctx, opts)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rows := items(page)
		token := page.GetContinue()
		if len(rows) > evidencePageSize || len(rows) > remaining || seen[token] {
			return errIncompleteEvidence
		}
		remaining -= len(rows)
		visit(rows)
		if token == "" {
			return ctx.Err()
		}
		if remaining == 0 {
			return errIncompleteEvidence
		}
		seen[token] = true
		opts.Continue = token
	}
	return errIncompleteEvidence
}
