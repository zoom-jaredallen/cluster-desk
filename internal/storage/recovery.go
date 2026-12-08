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

func invalidClaim(d *cdi.DataVolume) *cdi.DataVolumeCondition {
	if d.DeletionTimestamp != nil || d.Status.Phase == cdi.Succeeded || d.Status.Phase == cdi.UploadReady {
		return nil
	}
	for i := range d.Status.Conditions {
		c := &d.Status.Conditions[i]
		if c.Status == "False" && c.Reason == "ErrClaimNotValid" {
			return c
		}
	}
	return nil
}

func blockedReason(d *cdi.DataVolume) string {
	if c := invalidClaim(d); c != nil {
		return c.Reason
	}
	return ""
}

func TransferGuidance(d *cdi.DataVolume) string {
	if c := invalidClaim(d); c != nil {
		profile := "the selected StorageProfile"
		if s := d.Spec.Storage; s != nil && s.StorageClassName != nil && kube.Name(*s.StorageClassName) {
			profile = "StorageProfile " + *s.StorageClassName
		}
		detail := strings.ToLower(c.Message)
		switch {
		case strings.Contains(detail, "no accessmode specified"):
			return "CDI found no accessMode in " + profile + ". Configure a writable access mode or recreate the upload with an explicit volume mode."
		case strings.Contains(detail, "no volumemode specified"):
			return "CDI found no volumeMode in " + profile + ". Configure a volume mode or recreate the upload with an explicit mode."
		default:
			return "CDI rejected the claim. Check access mode, volume mode and storage class against " + profile + "."
		}
	}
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
	}
	return ""
}

func discardable(d *cdi.DataVolume) bool {
	if d.Spec.Source == nil || d.Spec.Source.Upload == nil || !validFormat(d.Annotations["clusterdesk.local/format"]) {
		return false
	}
	if d.DeletionTimestamp != nil || len(d.OwnerReferences) != 0 || d.Labels["kustomize.toolkit.fluxcd.io/name"] != "" || d.Labels["helm.toolkit.fluxcd.io/name"] != "" {
		return false
	}
	switch d.Status.Phase {
	case "":
		return invalidClaim(d) != nil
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
