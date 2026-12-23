package storage

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

type BlankCreate struct {
	Name         string `json:"name"`
	CapacityGiB  int    `json:"capacityGiB"`
	StorageClass string `json:"storageClass,omitempty"`
	VolumeMode   string `json:"volumeMode,omitempty"`
}

func requestedStorage(name string, capacityGiB int, storageClass, volumeMode string) (*cdi.StorageSpec, error) {
	if !kube.Label(name) || capacityGiB < 1 || capacityGiB > 65536 || (storageClass != "" && !kube.Name(storageClass)) {
		return nil, kube.E(400, "Choose a valid disk name, storage class and capacity (1–65536 GiB)")
	}
	storage := &cdi.StorageSpec{
		Resources: corev1.VolumeResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceStorage: *resource.NewQuantity(int64(capacityGiB)<<30, resource.BinarySI)},
		},
	}
	if volumeMode != "" {
		mode := corev1.PersistentVolumeMode(volumeMode)
		if mode != corev1.PersistentVolumeFilesystem && mode != corev1.PersistentVolumeBlock {
			return nil, kube.E(400, "Invalid volume mode")
		}
		// With an explicit mode, request one writer even on profiles without defaults.
		storage.VolumeMode = &mode
		storage.AccessModes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
	}
	if storageClass != "" {
		storage.StorageClassName = &storageClass
	}
	return storage, nil
}

func CreateBlank(ctx context.Context, c *http.Client, base, ns string, in BlankCreate) (string, error) {
	storage, err := requestedStorage(in.Name, in.CapacityGiB, in.StorageClass, in.VolumeMode)
	if err != nil {
		return "", err
	}
	return createVolume(ctx, c, base, &cdi.DataVolume{
		ObjectMeta: metav1.ObjectMeta{Name: in.Name, Namespace: ns},
		Spec: cdi.DataVolumeSpec{
			Source:  &cdi.DataVolumeSource{Blank: &cdi.DataVolumeBlankImage{}},
			Storage: storage,
		},
	})
}

type StorageClassInfo struct {
	UploadDefaults *UploadDefaults `json:"uploadDefaults,omitempty"`
	Name           string          `json:"name"`
	IsDefault      bool            `json:"isDefault"`
	Provisioner    string          `json:"provisioner"`
	BindingMode    string          `json:"bindingMode"`
	AllowExpansion bool            `json:"allowExpansion"`
}

func StorageClasses(ctx context.Context, c *http.Client, base string) ([]StorageClassInfo, error) {
	var list struct {
		Items []struct {
			Metadata struct {
				Name        string
				Annotations map[string]string
			}
			Provisioner, VolumeBindingMode string
			AllowVolumeExpansion           bool
		}
	}
	if err := kube.JSON(ctx, c, "GET", base+"/apis/storage.k8s.io/v1/storageclasses", "", nil, &list); err != nil {
		return nil, err
	}
	out := make([]StorageClassInfo, 0, len(list.Items))
	for _, sc := range list.Items {
		a := sc.Metadata.Annotations
		out = append(out, StorageClassInfo{
			Name:           sc.Metadata.Name,
			IsDefault:      a["storageclass.kubernetes.io/is-default-class"] == "true" || a["storageclass.beta.kubernetes.io/is-default-class"] == "true",
			Provisioner:    sc.Provisioner,
			BindingMode:    sc.VolumeBindingMode,
			AllowExpansion: sc.AllowVolumeExpansion,
		})
	}
	slices.SortFunc(out, func(a, b StorageClassInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

type Detachment struct {
	Disk            string `json:"disk"`
	ExpectedVMUID   string `json:"expectedVmUID"`
	ExpectedDiskUID string `json:"expectedDiskUID"`
}

func requireStopped(ctx context.Context, c *http.Client, base, ns, vm string, obj object) error {
	var metadata kube.VMMetadata
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(group(obj, "metadata"), &metadata); err != nil {
		return kube.E(502, "Cannot verify VM ownership")
	}
	if reason := metadata.EditRestriction(); reason != "" {
		return kube.E(409, reason)
	}
	spec := group(obj, "spec")
	halted := spec["runStrategy"] == "Halted" || spec["runStrategy"] == "Manual" || (spec["runStrategy"] == nil && spec["running"] == false)
	status := group(obj, "status")
	if state, _ := status["printableStatus"].(string); state != "" && state != "Stopped" {
		return kube.E(409, "Wait until the VM reports Stopped")
	}
	if !halted || group(obj, "metadata")["deletionTimestamp"] != nil || len(entries(status, "stateChangeRequests")) != 0 || len(entries(status, "volumeRequests")) != 0 {
		return kube.E(409, "Stop the VM with a Halted or Manual run strategy before changing storage")
	}
	err := kube.CheckInstance(ctx, c, base, ns, vm)
	if hasCode(err, 404) {
		return nil
	}
	if err != nil {
		return err
	}
	return kube.E(409, "Wait for the running VMI to stop")
}

// Remove exactly one device and its matching external DataVolume reference.
// JSON Patch keeps every unrelated field intact, including future KubeVirt fields.
// A changed VM invalidates both array indices before either removal is applied.
func Detach(ctx context.Context, c *http.Client, base, ns, vm string, in Detachment) error {
	if !kube.Name(in.Disk) || in.ExpectedVMUID == "" || in.ExpectedDiskUID == "" {
		return kube.E(400, "A disk name and both resource identities are required")
	}
	dv, err := get(ctx, c, base, ns, in.Disk)
	if err != nil {
		return err
	}
	if string(dv.UID) != in.ExpectedDiskUID || dv.DeletionTimestamp != nil {
		return kube.E(409, "The disk changed. Review it again.")
	}
	for _, owner := range dv.OwnerReferences {
		if owner.Kind == "VirtualMachine" {
			return kube.E(409, "This DataVolume is managed by a VM. Review its ownership before changing the VM.")
		}
	}

	var obj object
	if err := kube.ReadVM(ctx, c, base, ns, vm, &obj); err != nil {
		return err
	}
	meta := group(obj, "metadata")
	rv, _ := meta["resourceVersion"].(string)
	if meta["uid"] != in.ExpectedVMUID || rv == "" {
		return kube.E(409, "The VM changed or lacks a resource version. Review it again.")
	}
	vi, di, err := secondaryDisk(group(obj, "spec"), in.Disk)
	if err != nil {
		return err
	}
	if err := requireStopped(ctx, c, base, ns, vm, obj); err != nil {
		return err
	}
	patch := []object{
		{"op": "test", "path": "/metadata/uid", "value": in.ExpectedVMUID},
		{"op": "test", "path": "/metadata/resourceVersion", "value": rv},
		{"op": "remove", "path": fmt.Sprintf("/spec/template/spec/domain/devices/disks/%d", di)},
		{"op": "remove", "path": fmt.Sprintf("/spec/template/spec/volumes/%d", vi)},
	}
	return kube.PatchVM(ctx, c, base, ns, vm, types.JSONPatchType, patch)
}

func secondaryDisk(spec object, name string) (int, int, error) {
	for _, raw := range entries(spec, "dataVolumeTemplates") {
		t, _ := raw.(object)
		if group(t, "metadata")["name"] == name {
			return 0, 0, kube.E(409, "This disk belongs to the VM's DataVolume template")
		}
	}
	tmpl := group(group(spec, "template"), "spec")
	vi, di := -1, -1
	alias := ""
	ambiguous := kube.E(409, "Choose one directly referenced DataVolume with a matching disk device. Refresh the VM and check its volume references.")
	for i, raw := range entries(tmpl, "volumes") {
		v, _ := raw.(object)
		if group(v, "persistentVolumeClaim")["claimName"] == name {
			return 0, 0, ambiguous
		}
		if group(v, "dataVolume")["name"] != name {
			continue
		}
		if vi != -1 {
			return 0, 0, ambiguous
		}
		vi = i
		alias, _ = v["name"].(string)
	}
	if alias == "" {
		return 0, 0, ambiguous
	}
	for i, raw := range entries(tmpl, "volumes") {
		v, _ := raw.(object)
		if i != vi && v["name"] == alias {
			return 0, 0, ambiguous
		}
	}
	devices := group(group(tmpl, "domain"), "devices")
	for _, raw := range entries(devices, "filesystems") {
		f, _ := raw.(object)
		if f["name"] == alias {
			return 0, 0, ambiguous
		}
	}
	boot := kube.E(409, "Keep the boot disk attached. An installer can be removed when another disk has an explicit boot order.")
	// Without an explicit order, protect the first disk. The installer flow
	// uses a read-only CD-ROM followed by an explicitly ordered hard disk.
	var selected object
	remainingBootDisk := false
	for i, raw := range entries(devices, "disks") {
		d, _ := raw.(object)
		if d["name"] != alias {
			if d["bootOrder"] != nil && group(d, "disk") != nil {
				remainingBootDisk = true
			}
			continue
		}
		if di != -1 {
			return 0, 0, ambiguous
		}
		di = i
		selected = d
	}
	if di < 0 {
		return 0, 0, ambiguous
	}
	if selected["bootOrder"] != nil {
		if !remainingBootDisk || group(selected, "cdrom")["readonly"] != true {
			return 0, 0, boot
		}
	} else if di == 0 && !remainingBootDisk {
		return 0, 0, boot
	}
	return vi, di, nil
}
