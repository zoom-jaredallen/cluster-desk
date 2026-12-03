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
)

type Snapshot struct {
	Nodes    []Node   `json:"nodes"`
	VMs      []VM     `json:"vms"`
	Disks    []Disk   `json:"disks"`
	Warnings []string `json:"warnings"`
}
type Node struct {
	Name          string   `json:"name"`
	Arch          string   `json:"arch"`
	CPUCores      *float64 `json:"cpuCores"`
	MemoryGiB     *float64 `json:"memoryGiB"`
	CPUUsedCores  *float64 `json:"cpuUsedCores,omitempty"`
	MemoryUsedGiB *float64 `json:"memoryUsedGiB,omitempty"`
}
type VM struct {
	UID       string   `json:"uid"`
	Name      string   `json:"name"`
	Namespace string   `json:"namespace"`
	GuestArch string   `json:"guestArch"`
	Node      string   `json:"node"`
	HostArch  string   `json:"hostArch"`
	Status    string   `json:"status"`
	DiskNames []string `json:"diskNames"`
}
type Disk struct {
	UID          string `json:"uid"`
	Name         string `json:"name"`
	Namespace    string `json:"namespace"`
	Phase        string `json:"phase"`
	Capacity     string `json:"capacity"`
	StorageClass string `json:"storageClass"`
	Format       string `json:"format,omitempty"`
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
		name, path string
		optional   bool
	}{
		{"Nodes", "/api/v1/nodes", false},
		{"Node metrics", "/apis/metrics.k8s.io/v1beta1/nodes", true},
		{"Virtual machines", "/apis/kubevirt.io/v1" + scope + "/virtualmachines", true},
		{"Virtual machine instances", "/apis/kubevirt.io/v1" + scope + "/virtualmachineinstances", true},
		{"DataVolumes", "/apis/cdi.kubevirt.io/v1beta1" + scope + "/datavolumes", true},
	}
	results := make([]listResult, len(lists))
	var wg sync.WaitGroup
	for i, l := range lists {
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
		capacity := n.Status.Allocatable
		if capacity == nil {
			capacity = n.Status.Capacity
		}
		m := metrics[name]
		s.Nodes = append(s.Nodes, Node{name, n.Status.NodeInfo.Architecture, quantity(capacity["cpu"], 1), quantity(capacity["memory"], 1<<30), quantity(m.Usage["cpu"], 1), quantity(m.Usage["memory"], 1<<30)})
	}
	instances := map[string]object{}
	for _, i := range objects(3) {
		for _, owner := range i.Metadata.OwnerReferences {
			if owner.Controller && owner.Kind == "VirtualMachine" && strings.HasPrefix(owner.APIVersion, "kubevirt.io/") && owner.UID != "" {
				instances[i.Metadata.Namespace+"/"+owner.UID] = i
				break
			}
		}
	}
	for _, o := range objects(2) {
		i := instances[o.Metadata.Namespace+"/"+o.Metadata.UID]
		v := VM{UID: o.Metadata.UID, Name: o.Metadata.Name, Namespace: o.Metadata.Namespace, GuestArch: o.Spec.Template.Spec.Architecture, Status: o.Status.PrintableStatus, DiskNames: []string{}}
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
		s.VMs = append(s.VMs, v)
	}
	for _, o := range objects(4) {
		storage := o.Spec.Storage
		if storage == nil {
			storage = o.Spec.PVC
		}
		d := Disk{UID: o.Metadata.UID, Name: o.Metadata.Name, Namespace: o.Metadata.Namespace, Phase: o.Status.Phase}
		switch f := strings.ToUpper(o.Metadata.Annotations.Format); f {
		case "QCOW2", "ISO":
			d.Format = f
		}
		if d.Phase == "" {
			d.Phase = "Unknown"
		}
		if storage != nil {
			d.Capacity = storage.Resources.Requests["storage"]
			d.StorageClass = storage.StorageClassName
		}
		s.Disks = append(s.Disks, d)
	}
	slices.SortFunc(s.Nodes, func(a, b Node) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(s.VMs, func(a, b VM) int { return strings.Compare(a.Namespace+"/"+a.Name, b.Namespace+"/"+b.Name) })
	slices.SortFunc(s.Disks, func(a, b Disk) int { return strings.Compare(a.Namespace+"/"+a.Name, b.Namespace+"/"+b.Name) })
	return s, nil
}
