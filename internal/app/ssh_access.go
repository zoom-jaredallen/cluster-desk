package app

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
	virt "kubevirt.io/api/core/v1"
	kvapi "kubevirt.io/client-go/kubevirt/typed/core/v1"
)

const sourcePrefix = "clusterdesk-ssh-"

var guestAccount = regexp.MustCompile("^[a-z_][a-z0-9_-]{0,31}$")

func externallyManaged(m meta.ObjectMeta) bool {
	for _, fields := range []map[string]string{m.Labels, m.Annotations} {
		for k := range fields {
			if k == "clusterdesk.local/protected" || k == "app.kubernetes.io/managed-by" && fields[k] != "clusterdesk" || strings.Contains(k, "fluxcd.io/") || strings.Contains(k, "argocd") || strings.Contains(k, "helm.sh/") {
				return true
			}
		}
	}
	for _, f := range m.ManagedFields {
		if slices.Contains([]string{"kustomize-controller", "helm-controller", "argocd-controller", "argocd-application-controller", "helm"}, f.Manager) {
			return true
		}
	}
	return m.DeletionTimestamp != nil
}
func credentials(name, user string) []virt.AccessCredential {
	return []virt.AccessCredential{{SSHPublicKey: &virt.SSHPublicKeyAccessCredential{
		Source:            virt.SSHPublicKeyAccessCredentialSource{Secret: &virt.AccessCredentialSecretSource{SecretName: name}},
		PropagationMethod: virt.SSHPublicKeyAccessCredentialPropagationMethod{QemuGuestAgent: &virt.QemuGuestAgentSSHPublicKeyAccessCredentialPropagation{Users: []string{user}}},
	}}}
}

// Only follow our own single-account source. Never expose Secret contents or
// adopt a pre-existing credential, even when the caller can read it.
func managedSource(ctx context.Context, c typed.CoreV1Interface, vm *virt.VirtualMachine) (*core.Secret, string, []string, error) {
	bad := kube.E(409, "This VM has an external or incompatible credential source. Manage it through its owner.")
	a := vm.Spec.Template.Spec.AccessCredentials
	if len(a) == 0 {
		return nil, "", []string{}, nil
	}
	p := a[0].SSHPublicKey
	if p == nil || p.Source.Secret == nil || p.PropagationMethod.QemuGuestAgent == nil || len(p.PropagationMethod.QemuGuestAgent.Users) != 1 {
		return nil, "", nil, bad
	}
	user, name := p.PropagationMethod.QemuGuestAgent.Users[0], p.Source.Secret.SecretName
	if !guestAccount.MatchString(user) || !strings.HasPrefix(name, sourcePrefix) || !reflect.DeepEqual(a, credentials(name, user)) {
		return nil, "", nil, bad
	}
	sec, err := c.Secrets(vm.Namespace).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return nil, "", nil, kube.SDKError(err)
	}
	owner := meta.GetControllerOf(sec)
	if owner == nil || owner.Kind != "VirtualMachine" || owner.APIVersion != "kubevirt.io/v1" || owner.Name != vm.Name || owner.UID != vm.UID || len(sec.OwnerReferences) != 1 || sec.Type != core.SecretTypeOpaque || sec.Labels[sshLabel] != "guest" || sec.Labels[ownerKey] != "true" || sec.ResourceVersion == "" || externallyManaged(sec.ObjectMeta) || sec.Annotations["clusterdesk.local/account"] != user {
		return nil, "", nil, bad
	}
	fps := []string{}
	for file, data := range sec.Data {
		line, fp, _, err := publicLine(string(data))
		if err != nil || line != string(data) || !strings.HasSuffix(file, ".pub") || slices.Contains(fps, fp) {
			return nil, "", nil, bad
		}
		fps = append(fps, fp)
	}
	slices.Sort(fps)
	return sec, user, fps, nil
}
func (s *Server) sshUsage(ctx context.Context, c *http.Client, api typed.CoreV1Interface, ns string, keys []client.SSHKey) error {
	kv, err := kube.Core(s.Cluster.Base, c)
	if err != nil {
		return err
	}
	opts := meta.ListOptions{Limit: 40}
	var partial error
	for {
		list, err := kv.VirtualMachines(ns).List(ctx, opts)
		if err != nil {
			return err
		}
		for j := range list.Items {
			vm := &list.Items[j]
			if vm.Spec.Template == nil {
				continue
			}
			for i := range keys {
				if vm.Annotations[bootFingerprint] == keys[i].Fingerprint {
					keys[i].FirstBoot = append(keys[i].FirstBoot, vm.Name)
				}
			}
			a := vm.Spec.Template.Spec.AccessCredentials
			if len(a) == 0 || a[0].SSHPublicKey == nil || a[0].SSHPublicKey.Source.Secret == nil || !strings.HasPrefix(a[0].SSHPublicKey.Source.Secret.SecretName, sourcePrefix) {
				continue
			}
			_, _, fps, err := managedSource(ctx, api, vm)
			if err != nil {
				partial = err
				continue
			}
			for i := range keys {
				if slices.Contains(fps, keys[i].Fingerprint) {
					keys[i].Assignments = append(keys[i].Assignments, vm.Name)
				}
			}
		}
		opts.Continue = list.Continue
		if opts.Continue == "" {
			return partial
		}
	}
}
func reviewGuest(vm *virt.VirtualMachine, vmi *virt.VirtualMachineInstance, out *client.SSHAccess) {
	out.Agent = "Not running"
	out.Delivery = "Next start · verify Linux and guest agent support"
	if len(vm.OwnerReferences) > 0 || externallyManaged(vm.ObjectMeta) {
		out.Blocked = "This VM is protected or managed externally."
		return
	}
	if vmi == nil {
		if vm.Status.Created || vm.Status.Ready {
			out.Blocked = "The instance is changing. Refresh before editing."
		}
		return
	}
	owner := meta.GetControllerOf(vmi)
	if owner == nil || owner.UID != vm.UID || owner.Kind != "VirtualMachine" || vmi.DeletionTimestamp != nil || vmi.Status.Phase != virt.Running || vmi.Status.MigrationState != nil && !vmi.Status.MigrationState.Completed {
		out.Blocked = "Wait for a stable running or stopped VM."
		return
	}
	out.Agent = "Unavailable"
	sync := "Awaiting guest report"
	for _, cond := range vmi.Status.Conditions {
		switch cond.Type {
		case virt.VirtualMachineInstanceAgentConnected:
			if cond.Status == core.ConditionTrue {
				out.Agent = "Connected"
			}
		case virt.VirtualMachineInstanceUnsupportedAgent:
			if cond.Status == core.ConditionTrue {
				out.Blocked = "The guest agent version is unsupported."
			}
		case virt.VirtualMachineInstanceAccessCredentialsSynchronized:
			if cond.Status == core.ConditionTrue {
				sync = "Agent reported sync · latest key revision unverified"
			} else if cond.Status == core.ConditionFalse {
				sync = "Agent reported a delivery failure. Check guest agent permissions."
			}
		}
	}
	if out.Agent != "Connected" {
		out.Blocked = "Connect a compatible QEMU guest agent before changing a running VM."
	}
	os := vmi.Status.GuestOSInfo
	if strings.Contains(strings.ToLower(os.Name+" "+os.PrettyName+" "+os.ID), "windows") {
		out.Blocked = "Only compatible Linux guests are supported."
	}
	live := vmi.Spec.AccessCredentials
	if len(live) == 0 {
		out.Delivery = "Restart required · the VM will stay running"
	} else if !reflect.DeepEqual(live, vm.Spec.Template.Spec.AccessCredentials) {
		out.Blocked = "Running credentials differ from the VM template. Reconcile them first."
	} else {
		out.Delivery = "Live update · " + sync
	}
}
func (s *Server) sshAccess(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ns, name := r.PathValue("ns"), r.PathValue("name")
	ctx := r.Context()
	if err := s.sshScope(r, ns); err != nil {
		return err
	}
	uid := r.Header.Get("X-ClusterDesk-VM-UID")
	if uid == "" {
		return kube.E(400, "Select a VM with a known UID")
	}
	api, err := kube.NewClients(s.Cluster.Base, c).CoreV1()
	if err != nil {
		return err
	}
	kv, err := kube.Core(s.Cluster.Base, c)
	if err != nil {
		return err
	}
	vm, err := kv.VirtualMachines(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return kube.SDKError(err)
	}
	if string(vm.UID) != uid || vm.ResourceVersion == "" || vm.Spec.Template == nil {
		return kube.E(409, "The VM changed. Reopen SSH access.")
	}
	vmi, err := kv.VirtualMachineInstances(ns).Get(ctx, name, meta.GetOptions{})
	if err != nil && !resourceMissing(err) {
		return kube.SDKError(err)
	}
	if err != nil {
		vmi = nil
	}
	sec, user, fps, err := managedSource(ctx, api, vm)
	if err != nil {
		return err
	}
	out := client.SSHAccess{Version: vm.ResourceVersion, Account: user, Fingerprints: fps, FirstBoot: vm.Annotations[bootFingerprint]}
	if sec != nil {
		out.Revision = sec.ResourceVersion
	}
	reviewGuest(vm, vmi, &out)
	if r.Method == "GET" {
		output(w, 200, out)
		return nil
	}
	var in client.SSHChange
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if out.Blocked != "" {
		return kube.E(409, out.Blocked)
	}
	if in.Version != out.Version || in.Revision != out.Revision {
		return kube.E(409, "Access changed. Refresh and review the full key set again.")
	}
	if !in.Confirmed || !guestAccount.MatchString(in.Account) || user != "" && user != in.Account || len(in.Fingerprints) < 1 || len(in.Fingerprints) > 32 {
		return kube.E(400, "Confirm the Linux account and select 1–32 keys. Keep a replacement before removing the last key.")
	}
	// A live update writes only the Secret. Still require permission on the target VM.
	ok, err := kube.Review(ctx, c, s.Cluster.Base, auth.ResourceAttributes{Namespace: ns, Group: "kubevirt.io", Resource: "virtualmachines", Name: name, Verb: "patch"})
	if err != nil {
		return err
	}
	if !ok {
		return kube.E(403, "VM patch permission is required")
	}
	_, library, err := readLibrary(ctx, api, ns)
	if err != nil {
		return err
	}
	lines := map[string]string{}
	for _, k := range library {
		lines[k.Fingerprint] = k.PublicKey
	}
	data := map[string][]byte{}
	for j, fp := range in.Fingerprints {
		if lines[fp] == "" {
			return kube.E(409, "Select distinct public keys from this namespace and review again.")
		}
		data[fmt.Sprintf("key-%02d.pub", j)] = []byte(lines[fp])
		delete(lines, fp)
	}
	secrets := api.Secrets(ns)
	if sec != nil {
		if err := exclusiveSource(ctx, kv, vm, sec.Name); err != nil {
			return err
		}
		patch, e := sshDataPatch(sec.ResourceVersion, data)
		if e != nil {
			return e
		}
		_, err = secrets.Patch(ctx, sec.Name, types.JSONPatchType, patch, meta.PatchOptions{})
		if err != nil {
			return kube.SDKError(err)
		}
	} else {
		// Generate a fresh object per attempt. A rejected or ambiguous VM patch
		// cannot change an existing source. The VM owns any unused object for GC.
		owner := meta.OwnerReference{APIVersion: "kubevirt.io/v1", Kind: "VirtualMachine", Name: name, UID: vm.UID, Controller: new(true)}
		created, err := secrets.Create(ctx, &core.Secret{ObjectMeta: meta.ObjectMeta{GenerateName: sourcePrefix, Namespace: ns, Labels: map[string]string{sshLabel: "guest", ownerKey: "true"}, Annotations: map[string]string{"clusterdesk.local/account": in.Account}, OwnerReferences: []meta.OwnerReference{owner}}, Type: core.SecretTypeOpaque, Data: data}, meta.CreateOptions{})
		if err != nil {
			return kube.SDKError(err)
		}
		patch := []map[string]any{{"op": "test", "path": "/metadata/uid", "value": uid}, {"op": "test", "path": "/metadata/resourceVersion", "value": out.Version}, {"op": "add", "path": "/spec/template/spec/accessCredentials", "value": credentials(created.Name, in.Account)}}
		if err := kube.PatchVM(ctx, c, s.Cluster.Base, ns, name, types.JSONPatchType, patch); err != nil {
			return kube.E(409, "Could not confirm VM attachment. Refresh before retrying. A VM-owned public key source may remain ("+created.Name+").")
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// A copied VM template may still refer to the original VM's source. Check
// both desired and running references before changing a shared object.
func exclusiveSource(ctx context.Context, kv *kvapi.KubevirtV1Client, vm *virt.VirtualMachine, name string) error {
	uses := func(a []virt.AccessCredential) bool {
		for _, entry := range a {
			if k := entry.SSHPublicKey; k != nil && k.Source.Secret != nil && k.Source.Secret.SecretName == name {
				return true
			}
		}
		return false
	}
	shared := kube.E(409, "Another guest references this source. Separate the guest configurations before changing keys.")
	found := false
	opts := meta.ListOptions{Limit: 40}
	for {
		page, err := kv.VirtualMachines(vm.Namespace).List(ctx, opts)
		if err != nil {
			return kube.SDKError(err)
		}
		for i := range page.Items {
			other := &page.Items[i]
			if other.UID == vm.UID {
				found = other.ResourceVersion == vm.ResourceVersion
				continue
			}
			if other.Spec.Template != nil && uses(other.Spec.Template.Spec.AccessCredentials) {
				return shared
			}
		}
		opts.Continue = page.Continue
		if opts.Continue == "" {
			break
		}
	}
	if !found {
		return kube.E(409, "The VM changed. Refresh SSH access.")
	}
	for {
		page, err := kv.VirtualMachineInstances(vm.Namespace).List(ctx, opts)
		if err != nil {
			return kube.SDKError(err)
		}
		for i := range page.Items {
			instance := &page.Items[i]
			owner := meta.GetControllerOf(instance)
			if uses(instance.Spec.AccessCredentials) && (owner == nil || owner.UID != vm.UID || instance.Name != vm.Name) {
				return shared
			}
		}
		opts.Continue = page.Continue
		if opts.Continue == "" {
			return nil
		}
	}
}
