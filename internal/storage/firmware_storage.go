package storage

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Backend storage is independent of the OS disk. Only block known conflicts.
// Missing discovery privileges or a non-CSI provisioner do not prove failure.
func FirmwareStorage(ctx context.Context, c *http.Client, base, arch, node string) client.FirmwareStorage {
	result := func(state, message string) client.FirmwareStorage {
		return client.FirmwareStorage{State: state, Message: message}
	}
	unknown := result("unknown", "Cannot verify VM state storage. Check the KubeVirt storage class and host support before enabling persistence.")
	kv, err := kube.Core(base, c)
	if err != nil {
		return unknown
	}
	installs, err := kv.KubeVirts("").List(ctx, meta.ListOptions{Limit: 2})
	if err != nil || len(installs.Items) != 1 || installs.Continue != "" {
		return unknown
	}
	name := installs.Items[0].Spec.Configuration.VMStateStorageClass
	sc, err := kube.Storage(base, c)
	if err != nil {
		return unknown
	}
	if name == "" {
		classes, err := sc.StorageClasses().List(ctx, meta.ListOptions{Limit: 200})
		if err != nil || classes.Continue != "" {
			return unknown
		}
		// Match KubeVirt backend storage precedence. Multiple defaults
		// at the winning level make the controller's choice ambiguous.
		for _, key := range []string{"storageclass.kubevirt.io/is-default-virt-class", "storageclass.kubernetes.io/is-default-class"} {
			for _, v := range classes.Items {
				if v.Annotations[key] == "true" {
					if name != "" {
						return unknown
					}
					name = v.Name
				}
			}
			if name != "" {
				break
			}
		}
		if name == "" {
			return unknown
		}
	}
	if !kube.Name(name) {
		return unknown
	}
	class, err := sc.StorageClasses().Get(ctx, name, meta.GetOptions{})
	if apierrors.IsNotFound(err) {
		return result("blocked", "The configured VM state storage class "+name+" is missing.")
	}
	if err != nil || !kube.Name(class.Provisioner) {
		return unknown
	}
	driver := class.Provisioner
	unknown.Message = "VM state storage uses " + name + ". Verify host access to " + driver + " before enabling persistence."
	if _, err := sc.CSIDrivers().Get(ctx, driver, meta.GetOptions{}); err != nil {
		return unknown
	}
	registered := func(n *storagev1.CSINode) bool {
		return slices.ContainsFunc(n.Spec.Drivers, func(d storagev1.CSINodeDriver) bool { return d.Name == driver })
	}
	if node != "" {
		n, err := sc.CSINodes().Get(ctx, node, meta.GetOptions{})
		if err != nil {
			return unknown
		}
		if !registered(n) {
			return result("blocked", "VM state uses "+name+". CSI driver "+driver+" is not registered on "+node+". Leave persistence off or choose a compatible host.")
		}
		return result("registered", "VM state uses "+name+". Its driver is registered on "+node+".")
	}
	if arch != "amd64" && arch != "arm64" {
		return unknown
	}
	core, err := kube.NewClients(base, c).CoreV1()
	if err != nil {
		return unknown
	}
	nodes, err := core.Nodes().List(ctx, meta.ListOptions{LabelSelector: "kubernetes.io/arch=" + arch, Limit: 500})
	if err != nil || nodes.Continue != "" || len(nodes.Items) == 0 {
		return unknown
	}
	drivers, err := sc.CSINodes().List(ctx, meta.ListOptions{Limit: 500})
	if err != nil || drivers.Continue != "" {
		return unknown
	}
	available := map[string]bool{}
	for i := range drivers.Items {
		n := &drivers.Items[i]
		available[n.Name] = registered(n)
	}
	count := 0
	for _, n := range nodes.Items {
		ok, known := available[n.Name]
		if !known {
			return unknown
		}
		if ok {
			count++
		}
	}
	if count == 0 {
		return result("blocked", "VM state uses "+name+". No "+arch+" node has "+driver+" registered. Leave persistence off or configure compatible storage.")
	}
	message := fmt.Sprintf("VM state uses %s. Its driver is registered on %d of %d %s nodes.", name, count, len(nodes.Items), arch)
	if count != len(nodes.Items) {
		return result("unknown", message+" Confirm placement on a compatible node.")
	}
	return result("registered", message)
}

func VerifyFirmwareStorage(ctx context.Context, c *http.Client, base, arch, node string) error {
	if r := FirmwareStorage(ctx, c, base, arch, node); r.State == "blocked" {
		return kube.E(409, r.Message)
	}
	return nil
}
