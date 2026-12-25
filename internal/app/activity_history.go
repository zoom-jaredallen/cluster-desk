package app

import (
	"context"
	"strings"
)

const historyLimit = 100

func (q activityQuery) matchesHistory(e ActivityEntry) bool {
	switch q.category {
	case "":
		return true
	case "rollouts":
		return e.Action == "POST /api/v1/security-groups/rollout"
	case "certificates":
		return e.CertificateUID != "" && (q.certificateUID == "" || q.certificateUID == e.CertificateUID)
	case "marketplace":
		_, controller := eventOperation(e.Action)
		return controller || strings.HasPrefix(e.Action, "POST /api/v1/catalog/cert-manager/git-change/") ||
			e.Action == "POST /api/v1/catalog/cert-manager/installation" ||
			e.Action == "POST /api/v1/extensions/review" ||
			strings.HasSuffix(e.Action, "/management/app-installs/confirm")
	}
	return false
}

// An audit gap must not discard independent provider or registry evidence.
func (a *Activity) history(ctx context.Context, q activityQuery) ([]ActivityEntry, string) {
	q.limit = historyLimit
	page, err := a.read(ctx, q)
	if err != nil {
		return nil, "Activity is unavailable. History may be incomplete."
	}
	if page.Next != "" {
		return page.Items, "Showing the latest 100 matching actions. Open Activity for older records."
	}
	return page.Items, ""
}
