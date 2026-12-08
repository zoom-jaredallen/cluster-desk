# Advanced VM management · 0.4

A solo operator should be able to create a guest on the right architecture, change its hardware, and see what will happen before changing a running workload. Keep the existing VM drawer, namespace scope and caller identity. Load optional data when requested. A missing optional API must leave the rest of the drawer usable.

## Implementation and acceptance

1. Guide creation through media, architecture, sizing, placement and review. Keep reusable browser templates and add native instance types. Verify stale choices and architecture mismatches.
2. Extend stopped hardware settings with topology and firmware. Show guest agent data and interfaces separately for running guests. Verify incomplete data and denied permissions.
3. Check running VM placement and disk eligibility before requesting migration or hotplug. Let KubeVirt decide final admission. Exercise positive and blocked paths separately.
4. Offer an explicit YAML editor for the guest template. Keep volume sources outside the editor, preserve unfamiliar fields and bind a server dry run to the revision and reviewed changes. Reject stale edits, active instances and malformed YAML.
5. Regenerate the public contracts, check existing workflows in Chromium and run both native builds. Exercise disposable workloads in the mixed lab. Track hardware, storage and version combinations separately. Never change shared controllers or node runtime settings to make a test pass.


## Operator guide

For replicated stateless workloads, see [VM pools](vm-pools.md). For transfer status and reviewed cancellation, see [live operations](runtime.md).

Open **Virtual machines → Create VM** for the [boot media, placement and instance types](templates.md). Select an existing VM to open its workspace. A stopped guest offers [hardware settings](hardware.md). Running guests offer agent details and [live operations](runtime.md). Each optional view uses the current caller's permissions.

### Review a YAML edit

1. Choose **View template YAML**. The editor shows the guest configuration under `spec.template.spec`. Keep the architecture unchanged. Manage volume sources separately in Disks. The editor omits those sources, including inline cloud-init. Treat other fields as potentially sensitive.
2. Stop the VM before editing. Use a single YAML mapping. Quote dates and numeric-looking labels. The editor rejects duplicate keys, anchors, aliases, custom tags and documents it cannot round-trip safely.
3. Choose **Preview changes**. Kubernetes validates a JSON Patch with strict field validation and server dry run. Inspect the admitted before and after values, including defaults. Array changes show the whole array. Comments and formatting are local to the draft.
4. Choose **Apply reviewed changes**. The server repeats the dry run and compares its result with the review. UID and resource-version tests protect the actual patch. The cluster still performs final admission and can reject or mutate the write. Refresh to verify the saved state. Changes affect the next start.

Closing the drawer loses unsaved edits. If another controller changes the VM, reopen the document and review again. Viewing requires VM read access. Preview and apply additionally need VM patch and instance read permissions and a write-enabled server. GitOps controllers may revert direct edits.

## Repeat the lab checks

Use a dedicated test context. The scripts create and delete temporary namespaces, VMs, disks and scoped test identities. Use a storage class with the Delete reclaim policy. Start a loopback write-enabled Cluster Desk against that context. For service mode, also deploy a matching chart release with writes enabled. Run the following from the repository root with the environment variables set for your lab.

```sh
python3 -B scripts/e2e/advanced.py --kubeconfig "$KUBECONFIG" \
  --local-port "$LOCAL_PORT" --service --app-namespace "$APP_NS" --release "$RELEASE" \
  --arch arm64 --storage-class "$STORAGE_CLASS" --migrate --hotplug
```

Migration requires a second eligible worker and uses the loopback caller for node discovery. Omit that flag on single-host architectures. For an AMD64 worker with delayed binding, supply `--arch amd64 --node "$NODE"`. The fixture has a blank boot device, no guest filesystem activity and no agent. It checks hardware admission, guarded edits and the VM controller's observed disk and migration state. Use the [media harness](../scripts/e2e/media.py) with `--boot-arch` and `--boot-cycles 3` to verify actual guest boot, unique instance identities, serial output and VNC reconnect on each cycle. See [raw block testing](raw-block.md) and [ISO installation](installer-validation.md) for separate storage and OS checks.

### Run the suite

The [qualification runner](../scripts/e2e/qualify.py) chains namespace isolation, networks, snapshot recovery, guarded upload deletion, VM settings, advanced operations and repeated native boots. It returns a nonzero exit status and names failed checks. Install the Python WebSocket dependency for the console probe. Pass a cloud-init capable QCOW2 with a serial login prompt. The digest covers the expanded raw image. Use the same cluster for the local profile, kubeconfig and service release.

```sh
python3 -B scripts/e2e/qualify.py --kubeconfig "$KUBECONFIG" \
  --local-port "$LOCAL_PORT" --app-namespace "$APP_NS" --release "$RELEASE" \
  --arch arm64 --storage-class "$STORAGE_CLASS" --qcow2 "$QCOW2" \
  --raw-sha256 "$RAW_SHA256" --iso "$ISO" --boot-cycles 3
```

A replacement VMI during startup produces a warning. Record retries separately even when the final guest reaches its login prompt. Add `--migrate` for a second compatible host. To require an exact destination, run the advanced fixture separately with `--migrate --destination "$NODE"`. A soft source preference is available through `--prefer-node`. For delayed binding use `--guest-storage-class local-path --node "$NODE"` and omit migration. Keep the primary snapshot class immediate-binding. Run each architecture separately. Public CI checks the suite configuration. Actual lab execution remains local so the GitHub runners need no cluster credentials.

## Dedicated ARM64 placement

Set the Helm environment entry `CLUSTERDESK_ARM64_DEDICATED` to `"true"` on clusters that need [KubeVirt dedicated CPUs](https://kubevirt.io/user-guide/compute/dedicated_cpu_resources/). This affects newly created ARM64 VMs and pool templates. AMD64 and existing guests retain their placement.

Manual sizing requests whole CPUs, equal resource requests and limits, and CPU Manager nodes. An instance type must request dedicated placement itself. Explicit node selection checks the CPU Manager label. Ensure enough unallocated CPU requests and memory for the guest and launcher overhead. A pending guest can require more capacity even when measured CPU utilization is low.

For an existing guest, schedule downtime and update its owning template before the next start. Review topology, CPU requests and limits, memory, placement and available nodes together. The simple sizing editor leaves dedicated topology under its owner's control. Removing the environment setting changes the default for future creations only.

The single-vCPU RK3588 test does not establish that several pinned CPUs share a core type, that migration is reliable or that every guest image boots. Qualify these separately.
