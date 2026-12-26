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
