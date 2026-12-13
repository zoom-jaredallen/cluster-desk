package modules

import "clusterdesk.local/clusterdesk/internal/projection"

func PreviewDraft(data, fixture []byte) (Result, error) {
	return projection.PreviewDraft(data, fixture)
}
