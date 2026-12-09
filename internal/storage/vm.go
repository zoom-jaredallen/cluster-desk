package storage

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"golang.org/x/crypto/ssh"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	virtv1 "kubevirt.io/api/core/v1"
	cdicore "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

type VMCreate struct {
	Firmware          string                   `json:"firmware,omitempty"`
	PersistentEFI     bool                     `json:"persistentEFI,omitempty"`
	BootOrder         map[string]int           `json:"bootOrder,omitempty"`
	NetworkPlan       *client.GuestNetworkPlan `json:"networkPlan,omitempty"`
	InstanceType      *client.InstanceTypeRef  `json:"instanceType,omitempty"`
	Placement         *Placement               `json:"placement,omitempty"`
	ExpectedDiskUID   string                   `json:"expectedDiskUID,omitempty"`
	Name              string                   `json:"name"`
	Architecture      string                   `json:"architecture"`
	CPU               int                      `json:"cpu"`
	MemoryGiB         int                      `json:"memoryGiB"`
	Disk              string                   `json:"disk"`
	InstallTarget     string                   `json:"installTarget,omitempty"`
	ExpectedTargetUID string                   `json:"expectedTargetUID,omitempty"`
	Hostname          string                   `json:"hostname,omitempty"`
	SSHPublicKey      string                   `json:"sshPublicKey,omitempty"`
}

// JSON is a YAML subset. Serialize only the two supported cloud-config fields,
// dropping the free-form comment so it never enters the readable VM template.
func (in VMCreate) firstBoot() (string, error) {
	config := object{}
	if in.Hostname != "" {
		if !kube.Label(in.Hostname) {
			return "", kube.E(400, "Use a lowercase hostname of up to 63 letters, digits or hyphens")
		}
		config["hostname"] = in.Hostname
	}
	if raw := in.SSHPublicKey; raw != "" {
		invalid := kube.E(400, "Enter one OpenSSH public key without options")
		if len(raw) > 8192 || strings.ContainsAny(raw, "\r\n") {
			return "", invalid
		}
		key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(raw))
		if err != nil || len(options) != 0 || len(rest) != 0 || strings.Fields(raw)[0] != key.Type() {
			return "", invalid
		}
		if _, cert := key.(*ssh.Certificate); cert {
			return "", invalid
		}
		config["ssh_authorized_keys"] = []string{strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))}
	}
	if len(config) == 0 {
		return "", nil
	}
	data, err := json.Marshal(config)
	if err != nil {
		return "", err
	}
	userData := "#cloud-config\n" + string(data) + "\n"
	if len(userData) > 2048 {
		return "", kube.E(400, "First-boot settings exceed the KubeVirt inline limit of 2048 bytes")
	}
	return userData, nil
}

// CDI records how a disk was created, not whether it still holds data.
// Check current consumers before offering it to the installer. These reads
// cannot reserve a disk against another concurrent Kubernetes operation.
func (in VMCreate) checkInstallTarget(ctx context.Context, c *http.Client, base, ns, sourceClaim string, source BootPlacement, node string) error {
	name, uid := in.InstallTarget, in.ExpectedTargetUID
	dv, err := get(ctx, c, base, ns, name)
	if err != nil {
		return err
	}
	if string(dv.UID) != uid || dv.DeletionTimestamp != nil {
		return kube.E(409, "Installation target changed. Select it again.")
	}
	ready := dv.Status.Phase == cdicore.Succeeded || dv.Status.Phase == cdicore.WaitForFirstConsumer
	if !ready || dv.Spec.Source == nil || dv.Spec.Source.Blank == nil || dv.Annotations["clusterdesk.local/format"] == "ISO" {
		return kube.E(409, "Select a disk created blank that is ready or waiting for its first consumer")
	}
	claim := cmp.Or(dv.Status.ClaimName, name)
	if claim == sourceClaim {
		return kube.E(409, "Installer and target must use separate storage claims")
	}
	if !compatiblePlacement(in.Architecture, node, source, topology(ctx, c, base, ns, claim, uid)) {
		return kube.E(409, "Installer and target need a common host matching the guest architecture. Check both disks and placement.")
	}
	return unusedDisk(ctx, c, base, ns, name, claim)
}
func unusedDisk(ctx context.Context, c *http.Client, base, ns, name, claim string) error {
	virt := base + "/apis/kubevirt.io/v1/namespaces/" + ns
	for _, list := range []string{virt + "/virtualmachines", virt + "/virtualmachineinstances", base + "/api/v1/namespaces/" + ns + "/pods"} {
		if err := checkConsumers(ctx, c, list, name, claim); err != nil {
			return err
		}
	}
	return nil
}

// VM templates, VMIs and pods share the same volume references. Decode only
// those fields on each page to avoid retaining entire guest and pod specs.
type volumeRefs struct {
	Volumes []struct {
		DataVolume            struct{ Name string }
		PersistentVolumeClaim struct{ ClaimName string }
	}
}

func checkConsumers(ctx context.Context, c *http.Client, list, name, claim string) error {
	next := ""
	for {
		var page struct {
			Metadata struct{ Continue string }
			Items    []struct {
				Spec struct {
					volumeRefs
					Template *struct{ Spec volumeRefs }
				}
				Status struct{ Phase string }
			}
		}
		if err := kube.JSON(ctx, c, "GET", list+"?limit=100&continue="+url.QueryEscape(next), "", nil, &page); err != nil {
			return err
		}
		if page.Items == nil {
			return kube.E(502, "Could not check disk usage")
		}
		for _, item := range page.Items {
			if strings.HasSuffix(list, "/pods") && (item.Status.Phase == "Succeeded" || item.Status.Phase == "Failed") {
				continue
			}
			volumes := item.Spec.Volumes
			if tmpl := item.Spec.Template; tmpl != nil {
				volumes = tmpl.Spec.Volumes
			}
			for _, volume := range volumes {
				if volume.DataVolume.Name == name || volume.PersistentVolumeClaim.ClaimName == claim {
					return kube.E(409, "Another VM, instance or pod references this disk. Choose an unused disk.")
				}
			}
		}
		next = page.Metadata.Continue
		if next == "" {
			return nil
		}
	}
}

func CreateVM(ctx context.Context, c *http.Client, base, ns string, in VMCreate) error {
	_, err := CreateVMWithUID(ctx, c, base, ns, in)
	return err
}
func CreateVMWithUID(ctx context.Context, c *http.Client, base, ns string, in VMCreate) (string, error) {
	if !kube.Label(ns) || !kube.Label(in.Name) || !kube.Name(in.Disk) || (in.Architecture != "arm64" && in.Architecture != "amd64") {
		return "", kube.E(400, "Invalid namespace, VM name, architecture or boot disk")
	}
	if err := in.validateSizing(); err != nil {
		return "", err
	}
	install := in.InstallTarget != ""
	if (install || in.ExpectedTargetUID != "") && (!kube.Name(in.InstallTarget) || in.InstallTarget == in.Disk || in.ExpectedTargetUID == "" || in.ExpectedDiskUID == "" || in.ExpectedTargetUID == in.ExpectedDiskUID) {
		return "", kube.E(400, "Select separate installer and target volumes with their current UIDs")
	}
	userData, err := in.firstBoot()
	if err != nil {
		return "", err
	}
	dv, err := get(ctx, c, base, ns, in.Disk)
	if err != nil {
		return "", err
	}
	if dv.DeletionTimestamp != nil || (in.ExpectedDiskUID != "" && string(dv.UID) != in.ExpectedDiskUID) {
		return "", kube.E(409, "Boot disk changed. Select it again.")
	}
	if dv.Status.Phase != cdicore.Succeeded {
		return "", kube.E(409, "The boot volume is not ready")
	}
	iso := dv.Annotations["clusterdesk.local/format"] == "ISO"
	if install && !iso {
		return "", kube.E(409, "Select an ISO as the installer")
	}
	if iso && userData != "" {
		return "", kube.E(400, "First-boot settings require a cloud-init compatible disk image")
	}

	if p := in.Placement; p != nil {
		if p.Architecture != in.Architecture {
			return "", kube.E(409, "The selected node must match the guest architecture")
		}
		if err := p.verify(ctx, c, base); err != nil {
			return "", err
		}
	}
	claim := cmp.Or(dv.Status.ClaimName, in.Disk)
	node := ""
	if in.Placement != nil {
		node = in.Placement.Node
	}
	source := topology(ctx, c, base, ns, claim, string(dv.UID))
	if !compatiblePlacement(in.Architecture, node, source) {
		return "", kube.E(409, "Boot storage changed or does not match the guest architecture and node. Review disk placement.")
	}
	if install {
		if err := in.checkInstallTarget(ctx, c, base, ns, claim, source, node); err != nil {
			return "", err
		}
	} else if !iso {
		if err := unusedDisk(ctx, c, base, ns, in.Disk, claim); err != nil {
			return "", err
		}
	}
	if in.InstanceType != nil {
		if err := in.verifyInstanceType(ctx, c, base, ns); err != nil {
			return "", err
		}
	}
	if err := in.verifyNetworks(ctx, c, base, ns, iso); err != nil {
		return "", err
	}
	client, err := kube.Core(base, c)
	if err != nil {
		return "", err
	}
	vm := in.virtualMachine(ns, iso, userData)
	if err := in.configureBoot(&vm.Spec.Template.Spec); err != nil {
		return "", err
	}
	if in.PersistentEFI {
		if err := VerifyFirmwareStorage(ctx, c, base, in.Architecture, node); err != nil {
			return "", err
		}
	}
	created, err := client.VirtualMachines(ns).Create(ctx, vm, metav1.CreateOptions{})
	if err != nil {
		return "", kube.SDKError(err)
	}
	return string(created.UID), nil
}

// DedicatedARM is a cluster deployment choice for heterogeneous CPU hosts.
func DedicatedARM() bool { return os.Getenv("CLUSTERDESK_ARM64_DEDICATED") == "true" }

// ConfigureDedicatedCPU gives manually sized guests the whole CPU requests
// and equal limits required by static CPU Manager. KubeVirt pins the vCPUs.
func ConfigureDedicatedCPU(guest *virtv1.VirtualMachineInstanceSpec, memory resource.Quantity) {
	if guest.Architecture != "arm64" || !DedicatedARM() {
		return
	}
	guest.Domain.CPU.DedicatedCPUPlacement = true
	guest.NodeSelector["kubevirt.io/cpumanager"] = "true"
	requests := corev1.ResourceList{
		corev1.ResourceCPU:    *resource.NewQuantity(int64(guest.Domain.CPU.Cores), resource.DecimalSI),
		corev1.ResourceMemory: memory,
	}
	guest.Domain.Resources.Requests = requests
	guest.Domain.Resources.Limits = requests.DeepCopy()
}

func (in VMCreate) virtualMachine(ns string, iso bool, userData string) *virtv1.VirtualMachine {
	guest := virtv1.VirtualMachineInstanceSpec{
		Architecture: in.Architecture,
		NodeSelector: map[string]string{corev1.LabelArchStable: in.Architecture},
		Domain: virtv1.DomainSpec{
			Devices: virtv1.Devices{Interfaces: []virtv1.Interface{podInterface()}},
		},
		Networks: []virtv1.Network{*virtv1.DefaultPodNetwork()},
	}
	if p := in.Placement; p != nil {
		guest.Affinity = p.affinity()
		guest.Tolerations = p.tolerations()
	}

	var matcher *virtv1.InstancetypeMatcher
	if ref := in.InstanceType; ref != nil {
		kind := "VirtualMachineInstancetype"
		if ref.Scope == "cluster" {
			kind = "VirtualMachineClusterInstancetype"
		}
		matcher = &virtv1.InstancetypeMatcher{Name: ref.Name, Kind: kind}
		// Leave nodeSelector available to the type. Constrain the architecture
		// in the same required affinity term as any explicitly reviewed node.
		guest.NodeSelector = nil
		if guest.Affinity == nil {
			guest.Affinity = &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
				RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
					NodeSelectorTerms: []corev1.NodeSelectorTerm{{}},
				},
			}}
		}
		term := &guest.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms[0]
		term.MatchExpressions = []corev1.NodeSelectorRequirement{{
			Key: corev1.LabelArchStable, Operator: corev1.NodeSelectorOpIn, Values: []string{in.Architecture},
		}}
	} else {
		guest.Domain.CPU = &virtv1.CPU{Cores: uint32(in.CPU)}
		memory := *resource.NewQuantity(int64(in.MemoryGiB)<<30, resource.BinarySI)
		guest.Domain.Resources.Requests = corev1.ResourceList{corev1.ResourceMemory: memory}
		ConfigureDedicatedCPU(&guest, memory)
	}

	attach := func(name string, device virtv1.DiskDevice, order *uint, source virtv1.VolumeSource) {
		guest.Domain.Devices.Disks = append(guest.Domain.Devices.Disks, virtv1.Disk{Name: name, DiskDevice: device, BootOrder: order})
		guest.Volumes = append(guest.Volumes, virtv1.Volume{Name: name, VolumeSource: source})
	}
	dataVolume := func(name string) virtv1.VolumeSource {
		return virtv1.VolumeSource{DataVolume: &virtv1.DataVolumeSource{Name: name}}
	}
	disk := virtv1.DiskDevice{Disk: &virtv1.DiskTarget{Bus: virtv1.DiskBusVirtio}}
	source, device := "boot", disk
	if iso {
		device = virtv1.DiskDevice{CDRom: &virtv1.CDRomTarget{Bus: virtv1.DiskBusSCSI, ReadOnly: new(true)}}
	}
	if in.InstallTarget != "" {
		source = "installer"
	}
	attach(source, device, new(uint(1)), dataVolume(in.Disk))
	if in.InstallTarget != "" {
		attach("boot", disk, new(uint(2)), dataVolume(in.InstallTarget))
	}
	networkData := in.configureNetworks(&guest)
	if networkData != "" && userData == "" {
		userData = "#cloud-config\n{}\n"
	}
	if userData != "" {
		attach("cloudinit", disk, nil, virtv1.VolumeSource{CloudInitNoCloud: &virtv1.CloudInitNoCloudSource{UserData: userData, NetworkData: networkData}})
	}
	var annotations map[string]string
	if userData != "" && in.SSHPublicKey != "" {
		if key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(in.SSHPublicKey)); err == nil {
			annotations = map[string]string{"clusterdesk.local/first-boot-key": ssh.FingerprintSHA256(key)}
		}
	}
	return &virtv1.VirtualMachine{
		ObjectMeta: metav1.ObjectMeta{Name: in.Name, Namespace: ns, Annotations: annotations},
		Spec: virtv1.VirtualMachineSpec{
			RunStrategy:  new(virtv1.RunStrategyHalted),
			Instancetype: matcher,
			Template:     &virtv1.VirtualMachineInstanceTemplateSpec{Spec: guest},
		},
	}
}
