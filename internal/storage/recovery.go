package storage

import (
	"context"
	"net/http"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// Only return known diagnostics. CDI condition text may include source URLs.
func transferGuidance(detail string) string {
	text := strings.ToLower(detail)
	switch {
	case strings.Contains(text, "permission denied") && strings.Contains(text, "block"):
		return "CDI cannot open the raw block device. Check container runtime device ownership on the upload node, or use a filesystem volume."
	case strings.Contains(text, "no space left") || strings.Contains(text, "larger than") || strings.Contains(text, "insufficient space"):
		return "Check the expanded image size and available CDI scratch space. Retry with sufficient capacity."
	}
	return ""
}
func uploadGuidance(d DV) string {
	if d.Status.Phase == "Succeeded" {
		return ""
	}
	if d.Status.Phase == "WaitForFirstConsumer" {
		return "This storage class waits for a consumer to select a compatible node. Check PVC topology or choose an immediate-binding class."
	}
	for _, condition := range d.Status.Conditions {
		if condition.Status == "True" {
			continue
		}
		if msg := transferGuidance(condition.Message); msg != "" {
			return msg
		}
		if condition.Reason == "ErrClaimNotValid" {
			return "The storage profile could not satisfy this claim. Check access mode, volume mode and storage class."
		}
	}
	return ""
}
func discardable(d DV) bool {
	if _, ok := d.Spec.Source["upload"]; !ok || !validFormat(d.Metadata.Annotations["clusterdesk.local/format"]) {
		return false
	}
	switch d.Status.Phase {
	case "Pending", "WaitForFirstConsumer", "Failed", "UploadReady":
		return true
	}
	return false
}

// Discard deletes only the reviewed unfinished upload. The server checks the
// resource version again at deletion so a concurrent phase transition conflicts.
func Discard(ctx context.Context, c *http.Client, base, ns, name, uid string) error {
	if uid == "" {
		return kube.E(400, "Disk identity is required")
	}
	d, err := get(ctx, c, base, ns, name)
	if err != nil {
		return err
	}
	if d.Metadata.UID != uid || d.Metadata.ResourceVersion == "" || !discardable(d) {
		return kube.E(409, "This upload changed or is no longer eligible for removal")
	}
	options := object{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": object{"uid": uid, "resourceVersion": d.Metadata.ResourceVersion}}
	return kube.JSON(ctx, c, "DELETE", path(base, ns)+"/"+name, "application/json", options, nil)
}
