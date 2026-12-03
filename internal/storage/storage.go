// Package storage implements CDI upload and persistent VM configuration operations.
package storage

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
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
	Guidance   string `json:"guidance,omitempty"`
	CanDiscard bool   `json:"canDiscard,omitempty"`
	UID        string `json:"uid"`
	Phase      string `json:"phase"`
	Format     string `json:"format,omitempty"`
}
type object = map[string]any
type DV struct {
	Metadata struct {
		Annotations       map[string]string
		ResourceVersion   string
		DeletionTimestamp string
		UID               string
	}
	Status struct {
		Phase, ClaimName string
		Conditions       []struct{ Type, Status, Reason, Message string }
	}
	Spec struct{ Source map[string]any }
}

func path(base, ns string) string {
	return base + "/apis/cdi.kubevirt.io/v1beta1/namespaces/" + ns + "/datavolumes"
}
func validFormat(s string) bool { return s == "QCOW2" || s == "ISO" }
func Start(ctx context.Context, c *http.Client, base, ns string, in Create) (string, error) {
	if in.VolumeMode != "" && in.VolumeMode != "Filesystem" && in.VolumeMode != "Block" {
		return "", kube.E(400, "Invalid volume mode")
	}
	if !kube.Label(in.Name) || in.CapacityGiB < 1 || in.CapacityGiB > 65536 || !validFormat(in.Format) || (in.StorageClass != "" && !kube.Name(in.StorageClass)) {
		return "", kube.E(400, "Invalid disk name, format, class or capacity (1–65536 GiB)")
	}
	storage := object{"resources": object{"requests": object{"storage": fmt.Sprintf("%dGi", in.CapacityGiB)}}}
	if in.VolumeMode != "" {
		storage["volumeMode"] = in.VolumeMode
		// A StorageProfile may omit defaults for the selected mode (including
		// local-path filesystems). These uploads target a single VM writer.
		storage["accessModes"] = []string{"ReadWriteOnce"}
	}
	if in.StorageClass != "" {
		storage["storageClassName"] = in.StorageClass
	}
	obj := object{"apiVersion": "cdi.kubevirt.io/v1beta1", "kind": "DataVolume", "metadata": object{"name": in.Name, "namespace": ns, "annotations": object{"clusterdesk.local/format": in.Format}}, "spec": object{"source": object{"upload": object{}}, "storage": storage}}
	var created DV
	err := kube.JSON(ctx, c, "POST", path(base, ns), "application/json", obj, &created)
	return created.Metadata.UID, err
}
func get(ctx context.Context, c *http.Client, base, ns, name string) (DV, error) {
	var d DV
	err := kube.JSON(ctx, c, "GET", path(base, ns)+"/"+name, "", nil, &d)
	return d, err
}
func State(ctx context.Context, c *http.Client, base, ns, name string) (Status, error) {
	d, err := get(ctx, c, base, ns, name)
	return Status{UID: d.Metadata.UID, Phase: d.Status.Phase, Format: d.Metadata.Annotations["clusterdesk.local/format"], Guidance: uploadGuidance(d), CanDiscard: discardable(d)}, err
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
	if expectedUID != "" && d.Metadata.UID != expectedUID {
		return kube.E(409, "Disk was replaced; reopen it before uploading")
	}
	if _, ok := d.Spec.Source["upload"]; !ok || d.Status.Phase != "UploadReady" {
		return kube.E(409, "DataVolume is not ready for an upload")
	}
	claim := d.Status.ClaimName
	if claim == "" {
		claim = name
	}
	var reply struct{ Status struct{ Token string } }
	err = kube.JSON(ctx, c, "POST", base+"/apis/upload.cdi.kubevirt.io/v1beta1/namespaces/"+ns+"/uploadtokenrequests", "application/json", object{"apiVersion": "upload.cdi.kubevirt.io/v1beta1", "kind": "UploadTokenRequest", "metadata": object{"name": name, "namespace": ns}, "spec": object{"pvcName": claim}}, &reply)
	if err != nil {
		return err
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
	if !kube.Label(in.Disk) || !deviceName.MatchString(in.Disk) || !validFormat(in.Format) {
		return kube.E(400, "Choose a valid disk name and device format")
	}
	if in.ExpectedVMUID == "" || in.ExpectedDiskUID == "" {
		return kube.E(400, "Expected VM and disk UIDs are required")
	}
	dv, err := get(ctx, c, base, ns, in.Disk)
	if err != nil {
		return err
	}
	if dv.Metadata.UID != in.ExpectedDiskUID {
		return kube.E(409, "Disk was replaced; reopen it before attaching")
	}
	if dv.Status.Phase != "Succeeded" {
		return kube.E(409, "Wait until the disk is ready")
	}
	if known := dv.Metadata.Annotations["clusterdesk.local/format"]; known != "" && known != in.Format {
		return kube.E(409, "The requested format conflicts with the stored format")
	}
	api := base + "/apis/kubevirt.io/v1/namespaces/" + ns
	uri := api + "/virtualmachines/" + vm
	var obj object
	if err := kube.JSON(ctx, c, "GET", uri, "", nil, &obj); err != nil {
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
	halted := spec["runStrategy"] == "Halted" || spec["runStrategy"] == "Manual" || (spec["runStrategy"] == nil && spec["running"] == false)
	if !halted {
		return kube.E(409, "Stop the VM with a Halted or Manual run strategy before attaching storage")
	}
	var vmi object
	err = kube.JSON(ctx, c, "GET", api+"/virtualmachineinstances/"+vm, "", nil, &vmi)
	if err == nil {
		return kube.E(409, "Wait for the running VMI to stop")
	}
	var e *kube.Error
	if !errors.As(err, &e) || e.Code != 404 {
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
	return kube.JSON(ctx, c, "PATCH", uri, "application/merge-patch+json", patch, nil)
}
