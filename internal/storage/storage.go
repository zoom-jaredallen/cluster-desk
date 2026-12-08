// Package storage implements CDI upload and persistent VM configuration operations.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
	upload "kubevirt.io/containerized-data-importer-api/pkg/apis/upload/v1beta1"
)

type Create struct {
	Name         string `json:"name"`
	VolumeMode   string `json:"volumeMode,omitempty"`
	CapacityGiB  int    `json:"capacityGiB"`
	StorageClass string `json:"storageClass"`
	Format       string `json:"format"`
}
type Attachment struct {
	ExpectedVMUID   string `json:"expectedVmUID"`
	ExpectedDiskUID string `json:"expectedDiskUID"`
	Disk            string `json:"disk"`
	Format          string `json:"format"`
}
type Status struct {
	BlockedReason string `json:"blockedReason,omitempty"`
	Guidance      string `json:"guidance,omitempty"`
	CanDiscard    bool   `json:"canDiscard,omitempty"`
	UID           string `json:"uid"`
	Phase         string `json:"phase"`
	Format        string `json:"format,omitempty"`
}
type object = map[string]any

func validFormat(s string) bool { return s == "QCOW2" || s == "ISO" }
func Start(ctx context.Context, c *http.Client, base, ns string, in Create) (string, error) {
	if !validFormat(in.Format) {
		return "", kube.E(400, "Invalid disk format")
	}
	storage, err := requestedStorage(in.Name, in.CapacityGiB, in.StorageClass, in.VolumeMode)
	if err != nil {
		return "", err
	}
	if err := resolveUploadDefaults(ctx, c, base, storage); err != nil {
		return "", err
	}
	return createVolume(ctx, c, base, &cdi.DataVolume{
		ObjectMeta: metav1.ObjectMeta{Name: in.Name, Namespace: ns, Annotations: map[string]string{"clusterdesk.local/format": in.Format}},
		Spec: cdi.DataVolumeSpec{
			Source:  &cdi.DataVolumeSource{Upload: &cdi.DataVolumeSourceUpload{}},
			Storage: storage,
		},
	})
}

func createVolume(ctx context.Context, c *http.Client, base string, dv *cdi.DataVolume) (string, error) {
	client, err := kube.CDI(base, c)
	if err != nil {
		return "", err
	}
	created, err := client.DataVolumes(dv.Namespace).Create(ctx, dv, metav1.CreateOptions{})
	if err != nil {
		return "", kube.SDKError(err)
	}
	if created.UID == "" {
		return "", kube.E(502, "CDI returned no disk identity. Check inventory before retrying.")
	}
	return string(created.UID), nil
}

func get(ctx context.Context, c *http.Client, base, ns, name string) (*cdi.DataVolume, error) {
	client, err := kube.CDI(base, c)
	if err != nil {
		return nil, err
	}
	d, err := client.DataVolumes(ns).Get(ctx, name, metav1.GetOptions{})
	return d, kube.SDKError(err)
}

func State(ctx context.Context, c *http.Client, base, ns, name string) (Status, error) {
	d, err := get(ctx, c, base, ns, name)
	if err != nil {
		return Status{}, err
	}
	return Status{UID: string(d.UID), Phase: string(d.Status.Phase), Format: d.Annotations["clusterdesk.local/format"], BlockedReason: blockedReason(d), Guidance: TransferGuidance(d), CanDiscard: discardable(d)}, nil
}

type Proxy struct {
	URL    string
	Client *http.Client
}

func NewProxy(endpoint, ca string) (*Proxy, error) {
	if endpoint == "" {
		return nil, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("upload proxy must be a fixed HTTPS URL")
	}
	tr, err := kube.TLSClientTransport(ca)
	if err != nil {
		return nil, err
	}
	return &Proxy{strings.TrimRight(endpoint, "/") + "/v1beta1/upload-async", &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (p *Proxy) Stream(ctx context.Context, c *http.Client, base, ns, name, expectedUID string, body io.Reader, n int64) error {
	if p == nil {
		return kube.E(503, "Configure the CDI HTTPS upload proxy before transferring files")
	}
	d, err := get(ctx, c, base, ns, name)
	if err != nil {
		return err
	}
	if expectedUID != "" && string(d.UID) != expectedUID {
		return kube.E(409, "Disk was replaced; reopen it before uploading")
	}
	if d.Spec.Source == nil || d.Spec.Source.Upload == nil || d.Status.Phase != cdi.UploadReady {
		return kube.E(409, "DataVolume is not ready for an upload")
	}
	claim := d.Status.ClaimName
	if claim == "" {
		claim = name
	}
	client, err := kube.Upload(base, c)
	if err != nil {
		return err
	}
	reply, err := client.UploadTokenRequests(ns).Create(ctx, &upload.UploadTokenRequest{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec:       upload.UploadTokenRequestSpec{PvcName: claim},
	}, metav1.CreateOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	if reply.Status.Token == "" {
		return kube.E(502, "CDI returned an empty upload token")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", p.URL, body)
	if err != nil {
		return err
	}
	req.ContentLength = n
	req.Header.Set("Authorization", "Bearer "+reply.Status.Token)
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := p.Client.Do(req)
	if err != nil {
		return fmt.Errorf("CDI transfer: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		detail, _ := io.ReadAll(io.LimitReader(res.Body, 8192))
		if msg := transferGuidance(string(detail)); msg != "" {
			return kube.E(422, msg)
		}
		if res.StatusCode == 401 || res.StatusCode == 403 {
			return kube.E(502, "CDI rejected the upload token. Check the disk phase, then retry to obtain a new token.")
		}
		return kube.E(502, fmt.Sprintf("CDI upload proxy returned HTTP %d. Check the DataVolume events before retrying.", res.StatusCode))
	}
	return nil
}

func group(o object, key string) object  { v, _ := o[key].(map[string]any); return v }
func entries(o object, key string) []any { v, _ := o[key].([]any); return v }

var deviceName = regexp.MustCompile("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$")

func Attach(ctx context.Context, c *http.Client, base, ns, vm string, in Attachment) error {
	if !kube.Label(in.Disk) || !deviceName.MatchString(in.Disk) || (!validFormat(in.Format) && in.Format != "Blank") {
		return kube.E(400, "Choose a valid disk name and device format")
	}
	if in.ExpectedVMUID == "" || in.ExpectedDiskUID == "" {
		return kube.E(400, "Expected VM and disk UIDs are required")
	}
	dv, err := get(ctx, c, base, ns, in.Disk)
	if err != nil {
		return err
	}
	if string(dv.UID) != in.ExpectedDiskUID {
		return kube.E(409, "Disk was replaced; reopen it before attaching")
	}
	blank := dv.Spec.Source != nil && dv.Spec.Source.Blank != nil
	// Existing callers used QCOW2 to request a VirtIO device for ready disks
	// without an image annotation, including externally created blank volumes.
	legacyDisk := blank && in.Format == "QCOW2" && dv.Status.Phase == cdi.Succeeded
	if dv.DeletionTimestamp != nil || (!legacyDisk && blank != (in.Format == "Blank")) {
		return kube.E(409, "The disk source changed or is being deleted. Review it again.")
	}
	if dv.Status.Phase != cdi.Succeeded && !(blank && dv.Status.Phase == cdi.WaitForFirstConsumer) {
		return kube.E(409, "Wait until the disk is ready")
	}
	if known := dv.Annotations["clusterdesk.local/format"]; known != "" && known != in.Format {
		return kube.E(409, "The requested format conflicts with the stored format")
	}

	var obj object
	if err := kube.ReadVM(ctx, c, base, ns, vm, &obj); err != nil {
		return err
	}
	if group(obj, "metadata")["uid"] != in.ExpectedVMUID {
		return kube.E(409, "VM was replaced; reopen it before attaching")
	}
	spec := group(obj, "spec")
	tmpl := group(group(spec, "template"), "spec")
	dom := group(tmpl, "domain")
	if tmpl == nil || dom == nil {
		return kube.E(422, "VM template has no domain")
	}
	dev := group(dom, "devices")
	vols := entries(tmpl, "volumes")
	devices := entries(dev, "disks")
	volumeName := in.Disk
	foundVolume, foundDevice := false, false
	for _, raw := range vols {
		v, _ := raw.(map[string]any)
		if group(v, "dataVolume")["name"] == in.Disk || group(v, "persistentVolumeClaim")["claimName"] == in.Disk {
			volumeName, _ = v["name"].(string)
			foundVolume = true
			break
		}
	}
	if !foundVolume {
		for _, raw := range vols {
			v, _ := raw.(map[string]any)
			if v["name"] == volumeName {
				return kube.E(409, "A different volume already uses this device name")
			}
		}
	}
	kind, bus := "disk", "virtio"
	if in.Format == "ISO" {
		kind = "cdrom"
		bus = "scsi"
	}
	for _, raw := range devices {
		v, _ := raw.(map[string]any)
		if v["name"] == volumeName {
			existing := group(v, kind)
			if existing == nil || existing["bus"] != bus || (kind == "cdrom" && existing["readonly"] == false) {
				return kube.E(409, "A different device already uses this disk name")
			}
			foundDevice = true
		}
	}
	if foundVolume && foundDevice {
		return nil
	}
	if err := requireStopped(ctx, c, base, ns, vm, obj); err != nil {
		return err
	}
	if !foundVolume {
		vols = append(vols, object{"name": in.Disk, "dataVolume": object{"name": in.Disk}})
	}
	if !foundDevice {
		item := object{"bus": bus}
		if kind == "cdrom" {
			item["readonly"] = true
		}
		devices = append(devices, object{"name": volumeName, kind: item})
	}
	meta := group(obj, "metadata")
	if meta["resourceVersion"] == nil {
		return kube.E(502, "VM resource version is missing")
	}
	patch := object{"metadata": object{"resourceVersion": meta["resourceVersion"]}, "spec": object{"template": object{"spec": object{"volumes": vols, "domain": object{"devices": object{"disks": devices}}}}}}
	return kube.PatchVM(ctx, c, base, ns, vm, types.MergePatchType, patch)
}
