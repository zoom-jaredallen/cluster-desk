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
	err := walkPages(ctx, pageBudget{size: evidencePageSize, pages: evidenceMaxPages, rows: evidenceMaxItems}, func(opts meta.ListOptions) ([]T, string, error) {
		page, err := list(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return items(page), page.GetContinue(), nil
	}, func(rows []T) error { visit(rows); return nil })
	if errors.Is(err, errBadPage) || errors.Is(err, errReadBudget) {
		return errIncompleteEvidence
	}
	return err
}
