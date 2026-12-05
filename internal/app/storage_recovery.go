package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	snapshot "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	snapshotclient "github.com/kubernetes-csi/external-snapshotter/client/v8/clientset/versioned/typed/volumesnapshot/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	recoveryGroup      = "snapshot.storage.k8s.io"
	recoveryAPIVersion = recoveryGroup + "/v1"
	recoveryManager    = "cluster-desk-storage"
	recoveryOwnedLabel = "clusterdesk.local/storage-managed"
	recoverySourceKey  = "clusterdesk.local/snapshot-source"
	recoveryKindKey    = "clusterdesk.local/snapshot-kind"
	recoveryDefaultKey = "snapshot.storage.kubernetes.io/is-default-class"
	recoveryLonghorn   = "driver.longhorn.io"
	recoveryPageSize   = 100
	recoveryMaxPages   = 20
)

func (s *Server) registerStorageRecovery(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	const scoped = "/api/v1/namespaces/{ns}/storage/snapshots"
	route("GET /api/v1/storage/snapshots", false, s.storageSnapshotInventory)
	route("GET /api/v1/storage/snapshot-classes", false, s.storageSnapshotClasses)
	route("GET "+scoped+"/{name}", false, s.storageSnapshotDetail)
	route("POST "+scoped, true, s.changeStorageRecovery)
}

func recoveryClassKind(driver, kind string) string {
	if driver != recoveryLonghorn {
		return "snapshot"
	}
	// Longhorn v1.12.1 CreateSnapshot treats absent/empty type as a backup
	// and maps the historic bs value to bak.
	switch kind {
	case "snap":
		return "snapshot"
	case "", "bak", "bs":
		return "backup"
	default:
		return "unsupported"
	}
}

func recoveryCode(err error) int {
	var status *kube.Error
	if errors.As(kube.SDKError(err), &status) {
		return status.Code
	}
	return http.StatusBadGateway
}

func recoveryError(err error, message string) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return kube.E(recoveryCode(err), message)
}

func recoveryListState(err error, partial bool) (string, string) {
	if partial {
		return "partial", "Showing the resources read before the request stopped. Refresh or narrow the namespace."
	}
	switch recoveryCode(err) {
	case 401, 403:
		return "denied", "Kubernetes denied access to the CSI snapshot inventory."
	case 404:
		return "missing", "The CSI snapshot v1 API is unavailable. Check whether CSI snapshot support is installed."
	case 422:
		return "unsupported", "The CSI snapshot API returned an unsupported resource."
	default:
		return "unavailable", "The CSI snapshot inventory could not be read. Refresh to retry."
	}
}

// Keys are bounded by the same budget for inventories and write checks. A
// write check fails closed if it cannot inspect every page.
func recoveryEach[T any](read func(meta.ListOptions) ([]T, string, error), visit func(T) error) error {
	cursor := ""
	for range recoveryMaxPages {
		items, next, err := read(meta.ListOptions{Limit: recoveryPageSize, Continue: cursor})
		if err != nil {
			return err
		}
		if items == nil || len(items) > recoveryPageSize {
			return kube.E(502, "Kubernetes returned an incomplete inventory page.")
		}
		for _, item := range items {
			if err := visit(item); err != nil {
				return err
			}
		}
		if next == "" {
			return nil
		}
		if next == cursor {
			break
		}
		cursor = next
	}
	return kube.E(503, "The inventory exceeded the request limit.")
}

func (s *Server) storageSnapshotInventory(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx, ns := r.Context(), r.URL.Query().Get("namespace")
	if ns != "" && !kube.Label(ns) {
		return kube.E(400, "Invalid namespace.")
	}
	if values := r.URL.Query()["namespace"]; len(values) > 1 {
		return kube.E(400, "Select one namespace.")
	}
	result := client.RecoverySnapshotList{State: "available", Items: []client.RecoverySnapshot{}}
	api, err := kube.CSISnapshots(s.Cluster.Base, h)
	if err == nil {
		err = recoveryEach(func(opts meta.ListOptions) ([]snapshot.VolumeSnapshot, string, error) {
			page, err := api.VolumeSnapshots(ns).List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return page.Items, page.Continue, nil
		}, func(item snapshot.VolumeSnapshot) error {
			if !kube.Label(item.Namespace) || ns != "" && item.Namespace != ns || !recoveryIdentity(item.ObjectMeta, item.Namespace, item.Name) {
				return kube.E(502, "Kubernetes returned an unexpected snapshot identity.")
			}
			result.Items = append(result.Items, recoverySnapshotSummary(&item))
			return nil
		})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		result.State, result.Message = recoveryListState(err, len(result.Items) > 0)
	}
	output(w, http.StatusOK, result)
	return nil
}

func (s *Server) storageSnapshotClasses(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	result := client.RecoverySnapshotClassList{State: "available", Items: []client.RecoverySnapshotClass{}}
	api, err := kube.CSISnapshots(s.Cluster.Base, h)
	if err == nil {
		err = recoveryEach(func(opts meta.ListOptions) ([]snapshot.VolumeSnapshotClass, string, error) {
			page, err := api.VolumeSnapshotClasses().List(ctx, opts)
			if err != nil {
				return nil, "", err
			}
			return page.Items, page.Continue, nil
		}, func(item snapshot.VolumeSnapshotClass) error {
			if !validRecoveryClass(&item, item.Name) {
				return kube.E(502, "Kubernetes returned an unexpected snapshot class.")
			}
			result.Items = append(result.Items, client.RecoverySnapshotClass{
				Name: item.Name, Driver: item.Driver, RetentionPolicy: string(item.DeletionPolicy),
				Kind: recoveryClassKind(item.Driver, item.Parameters["type"]), IsDefault: item.Annotations[recoveryDefaultKey] == "true",
			})
			return nil
		})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		result.State, result.Message = recoveryListState(err, len(result.Items) > 0)
	}
	output(w, http.StatusOK, result)
	return nil
}

func recoveryName(name string) bool {
	return len(validation.IsDNS1123Subdomain(name)) == 0
}

func recoveryIdentity(item meta.ObjectMeta, namespace, name string) bool {
	return recoveryName(name) && item.Name == name && item.Namespace == namespace && item.UID != "" && item.ResourceVersion != ""
}

func recoveryPolicy(policy snapshot.DeletionPolicy) bool {
	return policy == snapshot.VolumeSnapshotContentDelete || policy == snapshot.VolumeSnapshotContentRetain
}

func validRecoveryClass(item *snapshot.VolumeSnapshotClass, name string) bool {
	return recoveryIdentity(item.ObjectMeta, "", name) && item.DeletionTimestamp == nil && recoveryName(item.Driver) && recoveryPolicy(item.DeletionPolicy)
}

func recoveryOwnsSnapshot(item *snapshot.VolumeSnapshot) bool {
	return item.Labels[recoveryOwnedLabel] == "true" && len(item.OwnerReferences) == 0 && !externallyManaged(item.ObjectMeta) &&
		slices.ContainsFunc(item.ManagedFields, func(field meta.ManagedFieldsEntry) bool {
			if field.Manager != recoveryManager || field.APIVersion != recoveryAPIVersion || field.Subresource != "" || field.FieldsV1 == nil {
				return false
			}
			var owned struct {
				Metadata struct {
					Labels map[string]json.RawMessage `json:"f:labels"`
				} `json:"f:metadata"`
			}
			if json.Unmarshal(field.FieldsV1.Raw, &owned) != nil {
				return false
			}
			_, ok := owned.Metadata.Labels["f:"+recoveryOwnedLabel]
			return ok
		})
}

func recoverySourceDigest(driver, handle string) string {
	digest := sha256.Sum256([]byte(driver + "\x00" + handle))
	return hex.EncodeToString(digest[:])
}

func recoverySnapshotSummary(item *snapshot.VolumeSnapshot) client.RecoverySnapshot {
	result := client.RecoverySnapshot{
		Name: item.Name, Namespace: item.Namespace, UID: string(item.UID), Status: "pending", Managed: recoveryOwnsSnapshot(item),
	}
	if !item.CreationTimestamp.IsZero() {
		result.CreatedAt = item.CreationTimestamp.UTC().Format(time.RFC3339)
	}
	if source := item.Spec.Source.PersistentVolumeClaimName; source != nil && recoveryName(*source) {
		result.SourceClaim = *source
	}
	if name := item.Spec.VolumeSnapshotClassName; name != nil && recoveryName(*name) {
		result.SnapshotClass = *name
	}
	if item.Status != nil {
		switch {
		case item.Status.Error != nil:
			result.Status = "error"
		case item.Status.ReadyToUse != nil && *item.Status.ReadyToUse:
			result.Status = "ready"
		}
		if size := item.Status.RestoreSize; size != nil && size.Sign() > 0 {
			result.RestoreSize = size.String()
		}
	}
	if item.DeletionTimestamp != nil {
		result.Status = "deleting"
	}
	return result
}

func recoveryReadSnapshot(ctx context.Context, api snapshotclient.SnapshotV1Interface, ns, name string) (*snapshot.VolumeSnapshot, error) {
	item, err := api.VolumeSnapshots(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return nil, recoveryError(err, "The snapshot could not be read. Check API availability and access to this namespace.")
	}
	if !recoveryIdentity(item.ObjectMeta, ns, name) {
		return nil, kube.E(502, "Kubernetes returned an unexpected snapshot identity.")
	}
	return item, nil
}

func (s *Server) storageSnapshotDetail(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx, ns, name := r.Context(), r.PathValue("ns"), r.PathValue("name")
	if !kube.Label(ns) || !recoveryName(name) {
		return kube.E(400, "Invalid snapshot path.")
	}
	api, err := kube.CSISnapshots(s.Cluster.Base, h)
	if err != nil {
		return recoveryError(err, "The CSI snapshot v1 API is unavailable.")
	}
	item, err := recoveryReadSnapshot(ctx, api, ns, name)
	if err != nil {
		return err
	}
	result, _ := recoverySnapshotDetails(ctx, api, item)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	output(w, http.StatusOK, result)
	return nil
}

func recoverySnapshotDetails(ctx context.Context, api snapshotclient.SnapshotV1Interface, item *snapshot.VolumeSnapshot) (client.RecoverySnapshot, *snapshot.VolumeSnapshotContent) {
	result := recoverySnapshotSummary(item)
	if item.Status == nil || item.Status.BoundVolumeSnapshotContentName == nil {
		result.Binding, result.Message = "pending", "Waiting for the snapshot controller to bind content."
		if result.Status == "error" {
			result.Message = "The snapshot controller reported an error before binding content."
		}
		return result, nil
	}
	name := *item.Status.BoundVolumeSnapshotContentName
	if !recoveryName(name) {
		result.Binding, result.Message = "mismatch", "Kubernetes reported an invalid snapshot content reference."
		return result, nil
	}
	result.Content = name
	content, err := api.VolumeSnapshotContents().Get(ctx, name, meta.GetOptions{})
	if err != nil {
		switch recoveryCode(err) {
		case 401, 403:
			result.Binding, result.Message = "denied", "Kubernetes denied access to the bound snapshot content."
		case 404:
			result.Binding, result.Message = "missing", "The bound snapshot content or its API is missing."
		default:
			result.Binding, result.Message = "unavailable", "The bound snapshot content could not be verified. Refresh to retry."
		}
		return result, nil
	}
	if !recoveryContentMatches(item, content, name) {
		result.Binding, result.Message = "mismatch", "Snapshot and content identities, source or class do not match."
		return result, nil
	}
	result.Binding, result.Driver, result.RetentionPolicy = "verified", content.Spec.Driver, string(content.Spec.DeletionPolicy)
	result.Kind = recoveryContentKind(content)
	if result.Managed && result.Kind != "unknown" && result.Kind != item.Annotations[recoveryKindKey] {
		result.Binding, result.Message = "mismatch", "The provider reported a different recovery type from the reviewed request."
		return result, nil
	}
	if mode := content.Spec.SourceVolumeMode; mode != nil && (*mode == core.PersistentVolumeFilesystem || *mode == core.PersistentVolumeBlock) {
		result.VolumeMode = string(*mode)
	}
	result.Deletable = result.Managed && item.DeletionTimestamp == nil && content.DeletionTimestamp == nil &&
		len(content.OwnerReferences) == 0 && !externallyManaged(content.ObjectMeta)
	if content.Status == nil || content.Status.ReadyToUse == nil || !*content.Status.ReadyToUse || recoverySnapshotHandle(content) == "" {
		if result.Status == "ready" {
			result.Status = "pending"
		}
	}
	if content.Status != nil && content.Status.Error != nil {
		result.Status = "error"
	}
	switch {
	case item.DeletionTimestamp != nil || content.DeletionTimestamp != nil:
		result.Status, result.Message = "deleting", "The snapshot or its content is being removed."
	case result.Status == "error":
		result.Message = "The snapshot controller reported an error. Inspect provider diagnostics with your Kubernetes credentials."
	case result.Status != "ready":
		result.Message = "The snapshot and its content are waiting for provider readiness."
	case result.Kind == "unsupported":
		result.Message = "This provider recovery type is unavailable for restore through Cluster Desk."
	case result.VolumeMode == "":
		result.Message = "Kubernetes did not report the source volume mode required for a safe restore."
	default:
		size, ok := recoveryRestoreSize(item, content)
		if !ok {
			result.Message = "Kubernetes did not report a consistent restore size."
			break
		}
		result.RestoreSize, result.Restorable = size.String(), true
	}
	return result, content
}

func recoveryContentMatches(item *snapshot.VolumeSnapshot, content *snapshot.VolumeSnapshotContent, name string) bool {
	ref := content.Spec.VolumeSnapshotRef
	if !recoveryIdentity(content.ObjectMeta, "", name) || !recoveryPolicy(content.Spec.DeletionPolicy) || !recoveryName(content.Spec.Driver) ||
		ref.Namespace != item.Namespace || ref.Name != item.Name || ref.UID != item.UID ||
		ref.Kind != "" && ref.Kind != "VolumeSnapshot" || ref.APIVersion != "" && ref.APIVersion != recoveryAPIVersion || ref.FieldPath != "" ||
		!recoveryStringEqual(content.Spec.VolumeSnapshotClassName, item.Spec.VolumeSnapshotClassName) {
		return false
	}
	source := item.Spec.Source
	if source.PersistentVolumeClaimName != nil {
		if !recoveryName(*source.PersistentVolumeClaimName) || source.VolumeSnapshotContentName != nil || item.Spec.VolumeSnapshotClassName == nil || !recoveryName(*item.Spec.VolumeSnapshotClassName) ||
			content.Spec.Source.VolumeHandle == nil || *content.Spec.Source.VolumeHandle == "" || content.Spec.Source.SnapshotHandle != nil {
			return false
		}
		return !recoveryOwnsSnapshot(item) || item.Annotations[recoverySourceKey] == recoverySourceDigest(content.Spec.Driver, *content.Spec.Source.VolumeHandle)
	}
	return source.VolumeSnapshotContentName != nil && *source.VolumeSnapshotContentName == name && content.Spec.Source.VolumeHandle == nil &&
		content.Spec.Source.SnapshotHandle != nil && *content.Spec.Source.SnapshotHandle != "" &&
		(content.Status == nil || content.Status.SnapshotHandle == nil || *content.Status.SnapshotHandle == *content.Spec.Source.SnapshotHandle)
}

func recoveryStringEqual(left, right *string) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

func recoverySnapshotHandle(content *snapshot.VolumeSnapshotContent) string {
	if content.Spec.Source.SnapshotHandle != nil {
		return *content.Spec.Source.SnapshotHandle
	}
	if content.Status != nil && content.Status.SnapshotHandle != nil {
		return *content.Status.SnapshotHandle
	}
	return ""
}

func recoveryRestoreSize(item *snapshot.VolumeSnapshot, content *snapshot.VolumeSnapshotContent) (resource.Quantity, bool) {
	if content.Status == nil || content.Status.RestoreSize == nil || *content.Status.RestoreSize <= 0 {
		return resource.Quantity{}, false
	}
	size := *resource.NewQuantity(*content.Status.RestoreSize, resource.BinarySI)
	if val := item.Status.RestoreSize; val != nil && val.Cmp(size) != 0 {
		return resource.Quantity{}, false
	}
	return size, true
}

func recoveryContentKind(content *snapshot.VolumeSnapshotContent) string {
	if content.Spec.Driver != recoveryLonghorn {
		return "snapshot"
	}
	handle := recoverySnapshotHandle(content)
	if handle == "" {
		return "unknown"
	}
	kind, id, ok := strings.Cut(handle, "://")
	volume, snapshot, valid := strings.Cut(id, "/")
	if !ok || !valid || !recoveryName(volume) || !recoveryName(snapshot) || kind == "" ||
		content.Spec.Source.VolumeHandle != nil && *content.Spec.Source.VolumeHandle != volume {
		return "unsupported"
	}
	switch kind {
	case "snap":
		return "snapshot"
	case "bak", "bs":
		return "backup"
	default:
		return "unsupported"
	}
}
