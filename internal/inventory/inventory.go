// Package inventory projects Kubernetes and KubeVirt list responses into the
// management UI's inventory. Each Read is isolated to its caller's HTTP client.
package inventory

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"k8s.io/apimachinery/pkg/util/validation"
)

type StorageClassUsage struct {
	Class        string   `json:"class"`
	Claims       int      `json:"claims"`
	RequestedGiB *float64 `json:"requestedGiB"`
}
type Snapshot struct {
	BoundStorage *[]StorageClassUsage `json:"boundStorage,omitempty"`
	Nodes        []Node               `json:"nodes"`
	VMs          []VM                 `json:"vms"`
	Disks        []Disk               `json:"disks"`
	Warnings     []string             `json:"warnings"`
}
type Node struct {
	CapacityBasis string   `json:"capacityBasis"`
	Name          string   `json:"name"`
	Arch          string   `json:"arch"`
	CPUCores      *float64 `json:"cpuCores"`
	MemoryGiB     *float64 `json:"memoryGiB"`
	CPUUsedCores  *float64 `json:"cpuUsedCores,omitempty"`
	MemoryUsedGiB *float64 `json:"memoryUsedGiB,omitempty"`
}
type ObservedNIC struct {
	Name    string `json:"name"`
	Device  string `json:"device,omitempty"`
	Address string `json:"address,omitempty"`
	MAC     string `json:"mac,omitempty"`
	Source  string `json:"source,omitempty"`
}

func fluxOwner(o *object) string {
	l := o.Metadata.Labels
	if l.FluxName == "" || l.FluxNamespace == "" {
		return ""
	}
	return l.FluxNamespace + "/" + l.FluxName
}

type VM struct {
	TemplateBoot     *client.BootConfiguration `json:"templateBoot,omitempty"`
	InstanceBoot     *client.BootConfiguration `json:"instanceBoot,omitempty"`
	FluxOwner        string                    `json:"fluxOwner,omitempty"`
	Application      string                    `json:"application,omitempty"`
	GuestMemory      string                    `json:"guestMemory,omitempty"`
	VCPUs            int                       `json:"vcpus,omitempty"`
	Ready            bool                      `json:"ready"`
	Interfaces       []ObservedNIC             `json:"interfaces,omitempty"`
	GraphicsDisabled bool                      `json:"graphicsDisabled,omitempty"`
	SerialDisabled   bool                      `json:"serialDisabled,omitempty"`
	InstanceUID      string                    `json:"instanceUID,omitempty"`
	SSHGateway       string                    `json:"sshGateway,omitempty"`
	RDPGateway       string                    `json:"rdpGateway,omitempty"`
	UID              string                    `json:"uid"`
	Name             string                    `json:"name"`
	Namespace        string                    `json:"namespace"`
	GuestArch        string                    `json:"guestArch"`
	Node             string                    `json:"node"`
	HostArch         string                    `json:"hostArch"`
	Status           string                    `json:"status"`
	NetworkRefs      []string                  `json:"networkRefs"`
	PodNetwork       bool                      `json:"podNetwork"`
	DiskNames        []string                  `json:"diskNames"`
}
type Disk struct {
	ProvisioningNode string `json:"provisioningNode,omitempty"`
	FluxOwner        string `json:"fluxOwner,omitempty"`
	ImageSource      string `json:"imageSource,omitempty"`
	TransferProgress string `json:"transferProgress,omitempty"`
	ClaimRequest     string `json:"claimRequest,omitempty"`
	Blank            bool   `json:"blank,omitempty"`
	VolumeMode       string `json:"volumeMode,omitempty"`
	UID              string `json:"uid"`
	Name             string `json:"name"`
	Namespace        string `json:"namespace"`
	Phase            string `json:"phase"`
	Capacity         string `json:"capacity"`
	StorageClass     string `json:"storageClass"`
	Format           string `json:"format,omitempty"`
}
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string { return e.Message }

var dnsLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$")

// Read returns authorized inventory with per-resource warnings for denied or
// unavailable capabilities. Authentication failures fail the whole request.
func Read(ctx context.Context, client *http.Client, base, namespace string) (Snapshot, error) {
	return ReadEnabled(ctx, client, base, namespace, func(string) bool { return true })
}
func ReadEnabled(ctx context.Context, client *http.Client, base, namespace string, enabled func(string) bool) (Snapshot, error) {
	if namespace != "" && (len(namespace) > 63 || !dnsLabel.MatchString(namespace)) {
		return Snapshot{}, &APIError{400, "invalid namespace"}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	scope := ""
	if namespace != "" {
		scope = "/namespaces/" + namespace
	}
	base = strings.TrimRight(base, "/")
	lists := []struct {
		name, path, feature string
		optional            bool
	}{
		{"Nodes", "/api/v1/nodes", "", false},
		{"Node metrics", "/apis/metrics.k8s.io/v1beta1/nodes", "", true},
		{"Virtual machines", "/apis/kubevirt.io/v1" + scope + "/virtualmachines", "vms", true},
		{"Virtual machine instances", "/apis/kubevirt.io/v1" + scope + "/virtualmachineinstances", "vms", true},
		{"DataVolumes", "/apis/cdi.kubevirt.io/v1beta1" + scope + "/datavolumes", "disks", true},
		{"Persistent volume claims", "/api/v1" + scope + "/persistentvolumeclaims", "disks", true},
	}
	results := make([]listResult, len(lists))
	var wg sync.WaitGroup
	for i, l := range lists {
		if l.feature != "" && !enabled(l.feature) {
			continue
		}
		wg.Add(1)
		go func() { defer wg.Done(); results[i] = list(ctx, client, base+l.path) }()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	s := Snapshot{Nodes: []Node{}, VMs: []VM{}, Disks: []Disk{}, Warnings: []string{}}
	available, denied := false, false
	for i, r := range results {
		if lists[i].feature != "" && !enabled(lists[i].feature) {
			continue
		}
		label := lists[i].name
		if r.status == http.StatusUnauthorized {
			return Snapshot{}, &APIError{401, "Kubernetes rejected the credential"}
		}
		if r.err != nil {
			return Snapshot{}, fmt.Errorf("read %s: %w", label, r.err)
		}
		switch {
		case r.status == http.StatusOK:
			available = true
		case r.status == http.StatusForbidden:
			denied = true
			s.Warnings = append(s.Warnings, label+": access denied")
		case lists[i].optional && r.status == http.StatusNotFound:
			s.Warnings = append(s.Warnings, label+": API is not installed")
		case lists[i].optional && r.status == http.StatusServiceUnavailable:
			s.Warnings = append(s.Warnings, label+": service unavailable")
		default:
			return Snapshot{}, &APIError{502, fmt.Sprintf("%s: Kubernetes returned HTTP %d", label, r.status)}
		}
	}
	if !available && denied {
		return Snapshot{}, &APIError{403, "access denied to cluster inventory"}
	}
	objects := func(i int) []object { return results[i].items }
	nodeByName := map[string]string{}
	metrics := map[string]object{}
	for _, m := range objects(1) {
		metrics[m.Metadata.Name] = m
	}
	for _, n := range objects(0) {
		name := n.Metadata.Name
		nodeByName[name] = n.Status.NodeInfo.Architecture
		basis := "allocatable"
		capacity := n.Status.Allocatable
		if capacity == nil {
			basis = "capacity"
			capacity = n.Status.Capacity
		}
		m := metrics[name]
		s.Nodes = append(s.Nodes, Node{basis, name, n.Status.NodeInfo.Architecture, quantity(capacity["cpu"], 1), quantity(capacity["memory"], 1<<30), quantity(m.Usage["cpu"], 1), quantity(m.Usage["memory"], 1<<30)})
	}
	s.VMs = projectVMs(objects(2), objects(3), nodeByName)
	s.Disks = projectDisks(objects(4))
	if results[5].status == http.StatusOK {
		attachClaims(s.Disks, objects(5))
		usage := boundStorage(objects(5), namespace)
		s.BoundStorage = &usage
	}
	slices.SortFunc(s.Nodes, func(a, b Node) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(s.VMs, func(a, b VM) int { return strings.Compare(a.Namespace+"/"+a.Name, b.Namespace+"/"+b.Name) })
	slices.SortFunc(s.Disks, func(a, b Disk) int { return strings.Compare(a.Namespace+"/"+a.Name, b.Namespace+"/"+b.Name) })
	return s, nil
}

func boundStorage(claims []object, ns string) []StorageClassUsage {
	byClass := map[string]*StorageClassUsage{}
	for _, p := range claims {
		if p.Status.Phase != "Bound" || p.Metadata.Namespace == "" || ns != "" && p.Metadata.Namespace != ns {
			continue
		}
		class := p.Spec.StorageClassName
		row := byClass[class]
		if row == nil {
			row = &StorageClassUsage{Class: class, RequestedGiB: new(float64)}
			byClass[class] = row
		}
		row.Claims++
		value := quantity(p.Spec.Resources.Requests["storage"], 1<<30)
		if value == nil {
			row.RequestedGiB = nil
		} else if row.RequestedGiB != nil {
			*row.RequestedGiB += *value
		}
	}
	rows := make([]StorageClassUsage, 0, len(byClass))
	for _, row := range byClass {
		rows = append(rows, *row)
	}
	slices.SortFunc(rows, func(a, b StorageClassUsage) int { return strings.Compare(a.Class, b.Class) })
	return rows
}

func projectVMs(vmObjects, instanceObjects []object, nodeByName map[string]string) []VM {
	rows := make([]VM, 0, len(vmObjects))
	instances := map[string]object{}
	for _, i := range instanceObjects {
		for _, owner := range i.Metadata.OwnerReferences {
			if owner.Controller && owner.Kind == "VirtualMachine" && strings.HasPrefix(owner.APIVersion, "kubevirt.io/") && owner.UID != "" {
				instances[i.Metadata.Namespace+"/"+owner.UID] = i
				break
			}
		}
	}
	for _, o := range vmObjects {
		i := instances[o.Metadata.Namespace+"/"+o.Metadata.UID]
		v := VM{FluxOwner: fluxOwner(&o), UID: o.Metadata.UID, Name: o.Metadata.Name, Namespace: o.Metadata.Namespace, GuestArch: o.Spec.Template.Spec.Architecture, Status: o.Status.PrintableStatus, DiskNames: []string{}}
		v.NetworkRefs = []string{}
		spec := o.Spec.Template.Spec
		auto := spec.Domain.Devices.AutoattachPodInterface
		v.PodNetwork = len(spec.Networks) == 0 && (auto == nil || *auto)
		for _, network := range spec.Networks {
			if network.Pod != nil {
				v.PodNetwork = true
			}
			if network.Multus != nil {
				ref := network.Multus.NetworkName
				if !strings.Contains(ref, "/") {
					ref = v.Namespace + "/" + ref
				}
				if !slices.Contains(v.NetworkRefs, ref) {
					v.NetworkRefs = append(v.NetworkRefs, ref)
				}
			}
		}

		// KubeVirt can keep reporting disk provisioning after a successful stop.
		if v.Status == "Provisioning" && o.Spec.RunStrategy == "Halted" && i.Metadata.UID == "" && !o.Status.Created && !o.Status.Ready && len(o.Status.StateChangeRequests) == 0 {
			v.Status = "Stopped"
		}
		v.Application = o.Metadata.Labels.Application
		if v.Application == "" {
			v.Application = o.Metadata.Labels.App
		}
		domain := o.Spec.Template.Spec.Domain
		v.TemplateBoot = domain.boot()
		v.GuestMemory = domain.Memory.Guest
		if c := domain.CPU; c != nil {
			v.VCPUs = max(1, c.Cores) * max(1, c.Sockets) * max(1, c.Threads)
		}
		v.Ready = o.Status.Ready
		if v.GuestArch == "" {
			v.GuestArch = i.Spec.Architecture
		}
		if v.Status == "" {
			v.Status = i.Status.Phase
		}
		if v.Status == "" {
			v.Status = "Unknown"
		}
		if v.Status != "Stopped" && i.Status.Phase != "Succeeded" && i.Status.Phase != "Failed" {
			v.InstanceUID = i.Metadata.UID
			if v.InstanceUID != "" {
				v.InstanceBoot = i.Spec.Domain.boot()
			}
			devices := i.Spec.Domain.Devices
			v.GraphicsDisabled = devices.AutoattachGraphicsDevice != nil && !*devices.AutoattachGraphicsDevice
			v.SerialDisabled = devices.AutoattachSerialConsole != nil && !*devices.AutoattachSerialConsole
			for _, nic := range i.Status.Interfaces {
				address := nic.IPAddress
				if len(nic.IPAddresses) > 0 {
					address = strings.Join(nic.IPAddresses, ", ")
				}
				v.Interfaces = append(v.Interfaces, ObservedNIC{Name: nic.Name, Device: nic.InterfaceName, Address: address, MAC: nic.MAC, Source: nic.InfoSource})
			}
			v.Node = i.Status.NodeName
			v.HostArch = nodeByName[v.Node]
		}
		for _, vol := range o.Spec.Template.Spec.Volumes {
			name := vol.DataVolume.Name
			if name == "" {
				name = vol.PersistentVolumeClaim.ClaimName
			}
			if name != "" && !slices.Contains(v.DiskNames, name) {
				v.DiskNames = append(v.DiskNames, name)
			}
		}
		rows = append(rows, v)
	}

	return rows
}

// A DataVolume's original requested capacity can differ from a resized PVC.
func attachClaims(disks []Disk, claims []object) {
	byUID := map[string]*Disk{}
	for i := range disks {
		if disks[i].UID != "" {
			byUID[disks[i].UID] = &disks[i]
		}
	}
	for _, p := range claims {
		for _, o := range p.Metadata.OwnerReferences {
			d := byUID[o.UID]
			if d != nil && o.Controller && o.Kind == "DataVolume" && d.Namespace == p.Metadata.Namespace && d.Name == p.Metadata.Name {
				d.ClaimRequest = p.Spec.Resources.Requests["storage"]
				// The provisioner's choice is a placement hint. Shared storage
				// can move, and the guest architecture still needs review.
				if node := p.Metadata.Annotations.SelectedNode; len(validation.IsDNS1123Subdomain(node)) == 0 {
					d.ProvisioningNode = node
				}
			}
		}
	}
}

var transferPercent = regexp.MustCompile(`^([0-9]{1,2}|100)(\.[0-9]{1,4})?%$`)

func projectDisks(diskObjects []object) []Disk {
	rows := make([]Disk, 0, len(diskObjects))
	for _, o := range diskObjects {
		storage := o.Spec.Storage
		if storage == nil {
			storage = o.Spec.PVC
		}
		d := Disk{FluxOwner: fluxOwner(&o), Blank: o.Spec.Source.Blank != nil, UID: o.Metadata.UID, Name: o.Metadata.Name, Namespace: o.Metadata.Namespace, Phase: o.Status.Phase}
		switch {
		case o.Spec.Source.HTTP != nil:
			d.ImageSource = "Web image"
		case o.Spec.Source.Registry != nil:
			d.ImageSource = "Registry image"
		case o.Spec.Source.PVC != nil:
			d.ImageSource = "Claim copy"
		}
		if transferPercent.MatchString(o.Status.Progress) {
			d.TransferProgress = o.Status.Progress
		}
		switch f := strings.ToUpper(o.Metadata.Annotations.Format); f {
		case "QCOW2", "ISO":
			d.Format = f
		}
		if d.Blank {
			d.Format = ""
		}
		if d.Phase == "" {
			d.Phase = "Unknown"
		}
		if storage != nil {
			d.VolumeMode = storage.VolumeMode
			d.Capacity = storage.Resources.Requests["storage"]
			d.StorageClass = storage.StorageClassName
		}
		rows = append(rows, d)
	}

	return rows
}
