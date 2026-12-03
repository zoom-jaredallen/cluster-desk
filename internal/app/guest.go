package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
)

func (s *Server) vmGuest(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	uid, name := r.Header.Get("X-ClusterDesk-VM-UID"), r.PathValue("name")
	if uid == "" {
		return kube.E(400, "Select a VM with a known UID")
	}
	core, err := kube.Core(s.Cluster.Base, c)
	if err != nil {
		return err
	}
	instances := core.VirtualMachineInstances(r.PathValue("ns"))
	read := func() (*virt.VirtualMachineInstance, error) {
		v, err := instances.Get(r.Context(), name, metav1.GetOptions{})
		if err != nil {
			return nil, kube.SDKError(err)
		}
		owner := metav1.GetControllerOf(v)
		if owner == nil || owner.Kind != "VirtualMachine" || owner.Name != name || string(owner.UID) != uid || v.UID == "" || v.Status.Phase != virt.Running || v.DeletionTimestamp != nil {
			return nil, kube.E(409, "Reopen the VM and wait for its instance to be running.")
		}
		return v, nil
	}
	v, err := read()
	if err != nil {
		return err
	}
	out := client.GuestDetails{Agent: "unknown", Interfaces: []client.GuestInterface{}}
	for _, cond := range v.Status.Conditions {
		if cond.Type == virt.VirtualMachineInstanceAgentConnected {
			switch cond.Status {
			case "True":
				out.Agent = "connected"
			case "False":
				out.Agent = "disconnected"
			}
		}
	}
	for _, network := range v.Status.Interfaces {
		addresses := []string{}
		for _, ip := range append([]string{network.IP}, network.IPs...) {
			if ip != "" && !slices.Contains(addresses, ip) {
				addresses = append(addresses, ip)
			}
		}
		out.Interfaces = append(out.Interfaces, client.GuestInterface{Name: network.Name, Device: network.InterfaceName, Mac: network.MAC, Addresses: addresses, Source: network.InfoSource, State: network.LinkState})
	}
	applyGuestOS(&out, v.Status.GuestOSInfo)
	if out.Agent == "disconnected" {
		out.Warning = "The guest agent is disconnected. Instance details may be out of date."
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		info, err := instances.GuestOsInfo(ctx, name)
		cancel()
		if err != nil {
			out.Warning = "Guest agent details are unavailable. Showing the last reported instance details."
			var status *kube.Error
			if errors.As(kube.SDKError(err), &status) && status.Code == http.StatusForbidden {
				out.Warning = "Access to guest agent details was denied. Showing the last reported instance details."
			}
		} else {
			// guestosinfo addresses a name only. Discard the result if the instance changed.
			current, err := read()
			if err != nil {
				return err
			}
			if current.UID != v.UID {
				return kube.E(409, "The VM restarted. Refresh guest details.")
			}
			out.Agent = "connected"
			out.AgentVersion = info.GAVersion
			out.Hostname = info.Hostname
			out.Timezone = info.Timezone
			applyGuestOS(&out, info.OS)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	output(w, 200, out)
	return nil
}

func applyGuestOS(out *client.GuestDetails, os virt.VirtualMachineInstanceGuestOSInfo) {
	name := os.PrettyName
	if name == "" {
		name = strings.TrimSpace(os.Name + " " + os.Version)
	}
	if name != "" {
		out.Os = name
	}
	if os.KernelRelease != "" {
		out.Kernel = os.KernelRelease
	} else if os.KernelVersion != "" {
		out.Kernel = os.KernelVersion
	}
	if os.Machine != "" {
		out.Machine = os.Machine
	}
}
