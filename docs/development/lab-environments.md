# Lab environments

Check [project lab access](testing.md#project-lab-access) and the current
request first. The configurations below describe the expected targets.
Confirm identity, ownership, available capacity and active tests on every run.
Keep addresses, credentials, kubeconfigs and raw observer records outside Git.

| Target | Intended use | Precautions |
| --- | --- | --- |
| Pi5 | Dedicated 8 GB ARM64 Raspberry Pi 5. First deployment for routine candidate comparisons, authenticated journeys and recovery exercises. | The rebuilt system uses NVMe for OS, K3s, containerd and PVCs. Check actual mount points and the bound volume. Preserve active measurements before any reset. |
| Kubelab ARM64 | Shared K3s lab with project-runtime workers. Check integrated behavior and the Flux-managed deployment. | Preserve workloads, VM state, claims, schedules, local approvals and access rules. Keep tests on workers. |
| Kubelab AMD64 | Isolated native tests on the shared virtualization worker. | Confirm the worker's taints and spare capacity. Measure a quiet thermal baseline and new throttle events. A Kubelab rollout alone supplies no AMD64 evidence. |

## Local browser checks on the development Mac

The owner can supply separate web console accounts in the primary checkout’s
ignored `.env` file. The variable names are `PI5_USERNAME` and `PI5_PASSWORD`
for Pi5, and `KUBELAB_USERNAME` and `KUBELAB_PASSWORD` for Kubelab. This is
independent of SSH. Keep the file readable only by its owner (mode `0600`)
and outside all commits, build contexts and test artifacts. Use only the
selected pair for an authorized test against its verified HTTPS origin.
Parse the file as data. Never source it as a shell script, print the values,
pass them on the command line or copy them into another worktree.

## SSH from the development Mac

Use the aliases in `~/.ssh/config`. OpenSSH selects the Linux account and
key for each host. The Pi and Kubelab use separate Ed25519 keys with
passphrases stored in macOS Keychain. The private inventory at
`~/.ssh/cluster-desk-lab.md` lists the expected usernames, endpoints and
key paths for this Mac.

| Target | Interactive login | Expected short hostname |
| --- | --- | --- |
| Dedicated Pi5 | `ssh pi5` | `pi5` |
| Kubelab ARM64 node 1 | `ssh radxa-cm5-1` or `ssh kubelab` | `radxa-cm5-1` |
| Kubelab ARM64 node 2 | `ssh radxa-cm5-2` | `radxa-cm5-2` |
| Kubelab ARM64 node 3 | `ssh radxa-cm5-3` | `radxa-cm5-3` |
| Kubelab ARM64 node 4 | `ssh radxa-cm5-4` | `radxa-cm5-4` |
| Kubelab ARM64 node 5 | `ssh radxa-cm5-5` | `radxa-cm5-5` |
| Kubelab ARM64 node 6 | `ssh radxa-cm5-6` | `radxa-cm5-6` |
| Kubelab AMD64 VM host | `ssh k3svmhost1` | `k3svmhost1` |

For an authorized task, set `target` to one alias. Check the effective
configuration locally, then verify the remote account and hostname with
a fresh, read-only connection. Keep the output private.

```sh
target=pi5
ssh -G "$target" | grep -E '^(hostname|user|identityfile) '
ssh -n -S none -o BatchMode=yes -o PreferredAuthentications=publickey \
  -o StrictHostKeyChecking=yes -o ConnectTimeout=8 "$target" 'id -un && hostname -s'
```

Stop if the inventory, account, hostname or host key disagrees. Confirm
unknown or changed host keys with the owner through the host console.
If the Mac lacks the alias or key, ask the owner to restore access.
Keep host key checking enabled and never request a private key in chat.

The `kubelab` alias opens a shell on node 1. For Kubernetes operations,
verify the cluster independently using the [checks below](#before-a-shared-test).
SSH access alone grants no additional permission to change either lab.

## Before a shared test

1. Run local checks first. Identify the target explicitly. On the development
   Mac, use `kubectl --context k3s-lab` for Kubelab. Compare the server below
   with the independently recorded kube-vip endpoint in the workstation
   instructions. Stop on a mismatch. Pi5 requires its own verified target.

   ```sh
   kubectl --context k3s-lab config view --minify -o jsonpath='{.clusters[0].cluster.server}'
   kubectl --context k3s-lab get nodes -L kubernetes.io/arch -o wide
   kubectl --context k3s-lab describe nodes
   ```

2. Check node conditions, controller health, restarts, leases, storage,
   thermal counters and ongoing maintenance. Record workload UIDs, desired
   and ready counts, volume identities and relevant GitOps revisions.
3. Assign one coordinator and a unique namespace per disposable exercise.
   Use a multi-architecture image. Select the intended worker architecture
   with `kubernetes.io/arch` for each test and keep fixtures off control-plane
   nodes. Scope any approved toleration to the fixture. Preserve node taints.
4. Verify the scheduled node, architecture and running image for both the
   console and the tested workload. Identify which component actually ran on
   each architecture. Record browser, ingress, port-forward and Service proxy
   evidence separately.

## Stop and recover

Pause load on a new throttle event, controller lease loss, unexpected restart,
resource pressure, timeouts caused by host instability or identity drift.
Save the timeline and check existing workloads. Distinguish an observer
failure from a host or application failure. Resume with a fresh window after
the cause is understood and the baseline is healthy.

The [RC98 AMD64 run](../candidate-qualification.md#15-rc98-mixed-architecture-qualification)
passed under a temporary `balance_power` policy. The original
`balance_performance` profile throttled and was restored. That trial conveyed
no standing permission to change the host. For an authorized trial, capture
and restore each original policy even if the run fails, then verify restoration.

Clean up only owned fixtures after checking UIDs. Check address release,
retained volumes, existing controller health and workload identities against
the baseline. Record intentionally retained installs and any remaining work
in [HANDOFF.md](../../HANDOFF.md). Use the [release runbook](release.md)
for an authorized rollout or rollback.
