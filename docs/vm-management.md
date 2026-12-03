# Managing a VM

## Investigate a launch

Open a VM from **Dashboard → Needs attention** or **Virtual machines**. The drawer refreshes diagnostics every 15 seconds while visible. CPU and memory measure the whole launcher pod, including virtualization overhead. Guest addresses and operating system depend on what KubeVirt reports.

Expand **Conditions** for current state and **Recent events** for history. The view combines the VM, its owned instance and launcher pods, and the previous failed instance when KubeVirt retains its UID. Kubernetes expires events. The reader requests up to 100 events per source and shows up to 30 of the returned events, newest first. A warning from a previous launch can outlive the underlying problem.

**Download report** saves the displayed projection as JSON. Review guest addresses, node names and free-text messages before sharing. Reports omit VM templates and cloud-init data fields. Kubernetes messages can still contain sensitive details.

## Install from local media

1. In **Disks**, upload an ISO built for the intended guest architecture. Wait for CDI to finish.
2. Select **Create blank disk** and choose capacity and storage class. A first-consumer class may defer binding until a guest uses the disk. Keep node-local disks on the same compatible worker.
3. In **Virtual machines**, select **Create VM**, choose installation from ISO and select the separate target. Confirm that it may be overwritten. A disk created blank can contain data today. Use a fresh disk when unsure.
4. Review the architecture and placement, create the stopped VM, start it and open the console. Complete the guest installer.
5. Shut down and wait for **Stopped**. Open **Edit VM settings**, give the installed disk first priority and save. Detach the installer and start the guest again. Detaching preserves the claim and DataVolume.

The target check looks for existing VM, instance and pod references in the namespace. It cannot reserve storage across concurrent requests. Avoid concurrent edits and check external consumers. KubeVirt references disks by name after creation.

For an existing cloud image, choose a ready disk instead. Optional NoCloud settings supply a hostname and one SSH public key to a compatible guest on first boot. Never enter a private key. The image determines its default user and whether initialization runs.

## Edit a stopped guest

The editor checks the VM UID and resource version. Reopen it after a conflict. Simple CPU topology and matching whole-MiB memory fields are editable. Managed or complex resource configurations show why a field is unavailable. Boot priorities are independent of CPU and memory. Leave devices out of the explicit order when they should not boot. The server protects explicitly ordered hard disks and checks for another boot disk before removing an ordered installer.

## Kubernetes permissions

Grant only the operations needed by the caller. Inventory, uploads, placement, lifecycle and console permissions still apply separately.

| Operation | Additional access |
| --- | --- |
| Diagnostics | Get VM. Optional get VMI, list core events and pods, get pods in metrics.k8s.io |
| Discover storage classes | Cluster-wide list on storageclasses.storage.k8s.io. Manual entry works without it |
| Create blank media | Create DataVolumes in the target namespace |
| Install from ISO | Create VM, get both DataVolumes, list VMs, VMIs and pods in that namespace |
| Review or edit settings | Get VM and VMI. Saving also needs patch on the VM |
| Attach or detach | Get VM, VMI and DataVolume, patch VM |

Writes require the server write switch. Blank disk creation works without an upload proxy. Local file transfers still require the proxy.

## Repeat the integration check

Use a test deployment with writes and the CDI upload proxy enabled. The harness creates a disposable namespace, checks uploaded ISO bytes on a filesystem PVC, tests stopped VM changes and requests namespace deletion on exit. Supply an immediate-binding storage class and a small ISO. This test leaves the guest halted throughout.

```sh
python3 -B scripts/e2e/vm_management.py --kubeconfig "$KUBECONFIG" \
  --app-namespace desk-qualification --release cluster-desk \
  --arch arm64 --storage-class my-csi-class --iso fixture.iso
```

### Verify first boot inside a guest

Use a trusted NoCloud-compatible QCOW2 with SSH and cloud-init installed. The harness generates a temporary key pair, sends only the public key to the app, and opens a local SSH client through `virtctl port-forward --stdio`. The first host key is trusted only for that disposable fixture. The test checks the hostname, native architecture and cloud-init completion inside the guest. The workstation needs OpenSSH, virtctl and permission to forward the guest port.

```sh
python3 -B scripts/e2e/first_boot.py --kubeconfig "$KUBECONFIG" \
  --app-namespace desk-qualification --release cluster-desk \
  --arch arm64 --storage-class my-csi-class --image guest.qcow2 --user alpine
```

For delayed binding, also supply `--placement-node` and `--placement-port` for a local write-enabled profile connected to the same test cluster. Allow enough capacity for the expanded disk. The harness deletes its namespace on exit. Check the storage class reclaim policy before running.
