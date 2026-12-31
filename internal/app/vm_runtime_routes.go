package app

import (
	"net/http"

	"clusterdesk.local/clusterdesk/internal/kube"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
)

func (s *Server) registerVMRuntime(vmRoute, vmDiskRoute registerAction) {
	vmDiskRoute("GET /api/v1/namespaces/{ns}/instance-types", false, s.instanceTypes)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/runtime", false, s.vmRuntime)
	vmRoute("DELETE /api/v1/namespaces/{ns}/vms/{name}/migration", true, s.cancelMigration)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/migrate", true, s.vmRuntime)
	vmDiskRoute("POST /api/v1/namespaces/{ns}/vms/{name}/hotplug", true, s.vmRuntime)
	vmRoute("GET /api/v1/security-groups", false, s.securityGroups)
	vmRoute("POST /api/v1/security-groups", true, s.securityGroups)
	vmRoute("GET /api/v1/ssh-keys", false, s.sshLibrary)
	vmRoute("POST /api/v1/namespaces/{ns}/ssh-keys", true, s.sshLibrary)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/ssh-access", false, s.sshAccess)
	vmRoute("PATCH /api/v1/namespaces/{ns}/vms/{name}/ssh-access", true, s.sshAccess)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/guest", false, s.vmGuest)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/template-yaml", false, s.templateYAML)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/template-yaml", true, s.templateYAML)
	vmRoute("PATCH /api/v1/namespaces/{ns}/vms/{name}/template-yaml", true, s.templateYAML)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/recovery", false, s.vmRecovery)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/recovery/{snapshot}/disks", false, s.recoveryDisks)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/recovery", true, s.vmRecovery)
	vmRoute("POST /api/v1/namespaces/{ns}/bridge-networks/manifest", true, s.bridgeManifest)
	vmRoute("GET /api/v1/firmware-storage", false, s.firmwareStorage)
	vmRoute("GET /api/v1/bridge-networks", false, s.bridgeNetworks)
	for _, method := range []string{"GET", "POST", "DELETE"} {
		vmRoute(method+" /api/v1/namespaces/{ns}/bridge-networks", method != "GET", s.bridgeNetworks)
	}
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/services", false, s.vmServices)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/services", true, s.vmServices)
	vmRoute("DELETE /api/v1/namespaces/{ns}/vms/{name}/services", true, s.vmServices)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/networks", false, s.vmNetworks)
	vmRoute("PATCH /api/v1/namespaces/{ns}/vms/{name}/networks", true, s.vmNetworks)
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/settings", false, s.vmSettings)
	vmRoute("PATCH /api/v1/namespaces/{ns}/vms/{name}/settings", true, s.vmSettings)
	for _, op := range []string{"start", "stop"} {
		vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/"+op, true, s.powerAction(op))
	}
}

func (s *Server) powerAction(op string) apiAction {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		core, err := kube.Core(s.Cluster.Base, c)
		if err != nil {
			return err
		}
		vms := core.VirtualMachines(r.PathValue("ns"))
		name := r.PathValue("name")
		expected := r.Header.Get("X-ClusterDesk-VM-UID")
		current, err := vms.Get(r.Context(), name, metav1.GetOptions{})
		if err != nil {
			return kube.SDKError(err)
		}
		if expected != "" && string(current.UID) != expected {
			return kube.E(409, "VM was replaced. Reopen it before changing power.")
		}
		if fluxOwner(current.Labels) != "" {
			return kube.E(409, "Flux manages this VM. Review its run strategy in Git.")
		}
		revision := r.Header.Get("X-ClusterDesk-VM-Version")
		if op == "stop" && (current.Status.PrintableStatus == "Provisioning" || current.Status.PrintableStatus == "ErrorUnschedulable" || revision != "") {
			a := &adminReview{}
			q := &a.q
			q.base, q.ns, q.name, q.uid, q.http, q.core = s.Cluster.Base, r.PathValue("ns"), name, expected, c, core
			if err := a.read(r.Context()); err != nil {
				return err
			}
			if !provisioningStop(a, revision, r.Header.Get("X-ClusterDesk-Instance-UID"), r.Header.Get("X-ClusterDesk-Instance-Version")) {
				return kube.E(409, "Review the current pending instance before stopping it.")
			}
		}
		if op == "start" {
			err = vms.Start(r.Context(), name, &virt.StartOptions{})
		} else {
			err = vms.Stop(r.Context(), name, &virt.StopOptions{})
		}
		if err != nil {
			return kube.SDKError(err)
		}
		w.WriteHeader(202)
		return nil
	}
}
