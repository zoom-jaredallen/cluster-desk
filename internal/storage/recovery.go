package storage

import (
	"context"
	"net/http"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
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
func TransferGuidance(d *cdi.DataVolume) string {
	if d.Status.Phase == cdi.Succeeded {
		return ""
	}
	if d.Status.Phase == cdi.WaitForFirstConsumer {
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
func discardable(d *cdi.DataVolume) bool {
	if d.Spec.Source == nil || d.Spec.Source.Upload == nil || !validFormat(d.Annotations["clusterdesk.local/format"]) {
		return false
	}
	switch d.Status.Phase {
	case cdi.Pending, cdi.WaitForFirstConsumer, cdi.Failed, cdi.UploadReady:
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
	client, err := kube.CDI(base, c)
	if err != nil {
		return err
	}
	volumes := client.DataVolumes(ns)
	d, err := volumes.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	if string(d.UID) != uid || d.ResourceVersion == "" || !discardable(d) {
		return kube.E(409, "This upload changed or is no longer eligible for removal")
	}
	return kube.SDKError(volumes.Delete(ctx, name, metav1.DeleteOptions{
		Preconditions: &metav1.Preconditions{UID: &d.UID, ResourceVersion: &d.ResourceVersion},
	}))
}
