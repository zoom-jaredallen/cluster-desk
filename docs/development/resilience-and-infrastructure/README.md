# Milestone 6 · Resilience and infrastructure

[Compare the three interactive studies](index.html) · [Implementation plan](../../superpowers/plans/2026-12-28-resilience-and-infrastructure.md) · [Design review process](../../../DESIGN.md#design-review)

**Can I safely take this worker offline?** Keep worker-03 online. Fieldnotes has one serving Pod left on that worker. Its replacement on worker-01 is waiting for storage. A healthy Longhorn replica count alone cannot tell you whether the Pod mounted the volume.

Open the HTML files directly from this checkout. The studies use the shared Cluster Desk theme, symbols and workspace styles at `5e28940`. All names, checks, timings and results are simulated. No credentials, API requests, persistent changes or external services are involved. The sidebar shows the console in context. Only destinations relevant to this rehearsal are active.

## The choice

Today an administrator needs to relate host scheduling, workload recovery, volume health and resource history across separate views. These studies keep the same maintenance run visible from three starting points. They reuse KubeVirt's resource heading, grouped toolbar, icon tabs, inspector and recent tasks, with Longhorn's per-resource health and actionable detail.

| Start here | What it answers first | Trade-off |
| --- | --- | --- |
| [A · Worker maintenance](node.html) | Which eviction is held and what must pass to resume? | The queue keeps the worker and both Pods together. Service routing takes another click. |
| [B · Application recovery](recovery.html) | Which endpoint is serving traffic and has a private restore worked? | Best for a service owner. It takes another step to see the whole worker. |
| [C · Pod placement](placement.html) | Where is each Pod going and which destination is waiting for storage? | Best for diagnosing the move. Capacity bars compete with the immediate safety decision. |

**Recommendation pending owner selection.** Start in A from Host nodes. Open B from Fieldnotes and C from a destination row. Keep one run, one task history and one way to continue the drain. Leave resource changes in a separate review so an evacuation never depends on speculative savings.

## Try the storage pause

1. Open any design. Find `fieldnotes-k6q` on worker-03, `fieldnotes-r7x` on worker-01 and zero allowed disruptions. Check **Volume details**. The storage backend is healthy while the first mount is still pending.
2. Try **Stop evacuation** and **Review resume**. Confirm that one eviction was accepted and the serving Pod stays in place. Cancel or type `worker-03` to resume checks. No eviction is repeated.
3. Choose **Recheck mount**, then **Advance 30 seconds** and **Recheck mount** again. Elapsed time alone grants no permission to move the next Pod. Choose **Check replacement** and inspect the restored allowance.
4. Continue the evacuation. Inspect the second mount on worker-02 and verify the second replacement. Look for two ready endpoints, the expected response marker and a matching checksum before taking the worker offline.
5. Use **Verify after maintenance**. Review scheduling separately. Type the wrong worker name, then correct it. Inspect Recent tasks. A worker that started cordoned stays cordoned.

## Try the full rehearsal

Select **Full rehearsal** on the comparison page or **Reset** inside a design. Use **Simulation** in the footer or the phone menu to change scenarios. Reloading restores the starting point from the link.

| Roadmap feature | Exercise | Expected result |
| --- | --- | --- |
| F13 · Backup and recovery | Compare the off-cluster backup and local snapshot. The 4 MiB copy passes integrity checks but fails startup. Select `notes-reader-v2` in `garden-drill`, cancel review, then repeat and verify. Suspend the schedule. | The original stays live. The private copy needs matching bytes, HTTP 200 and `fieldnotes-v18`. Suspension retains the existing points. |
| F19 · Resource recommendations | Compare current requests against 250m CPU and 400 MiB per Pod. Try **Incomplete metrics**, then switch from seven to 30 days. | At 89% coverage the recommendation is withheld. With adequate coverage, the two-Pod request reduction is 500m CPU and 736 MiB. Usage stays unchanged. Evacuation uses the original requests. |
| F14 · Worker maintenance | Review the worker, cancel and then confirm. Try **Lost eviction response**, **Already cordoned** and **Single-node cluster**. | Read the original receipt before continuing, preserve the original cordon, and block evacuation without a destination. The normal rehearsal pauses at the first mount. |

## Critique and retest

Independent reviewers examined the rendered alternatives and the recovery logic. Impeccable guided the interaction and first-viewport review. The Keynote Critique tool was unavailable. Reviewers checked presentation and reading order manually.

| Surface | Observation and severity | Change and retest |
| --- | --- | --- |
| A | High · Stopping hid the pending mount. The resume review sounded like a second submission. | Keep the queue visible and show the recorded eviction, serving Pod and pending mount in **Resume checks**. Exercised stop, typed confirmation and resume on mobile in both themes. |
| B | High · A failed private restore could be mistaken for a live outage on a phone. | Name the private target and separate the live endpoints from the restore evidence. Checked both live and rehearsal states at 390 px. |
| C | High · Green capacity estimates could imply permission to drain. The second mount could inherit the first result. | Put the hold above placement, name the source and destination and verify worker-02 separately. Checked the second mount and single-node blocker. |
| Shared shell | Medium · Repeated toolbar actions returned focus to the wrong control. The comparison was too tall on phones. | Restore the actual opener, keep focus on screen and show compact text choices on phones. Retested keyboard navigation, dismissal, and both themes. |

## Reproduce

From the repository root with the existing web dependencies and Chrome installed, run the following commands.

```sh
mise exec -- node docs/development/resilience-and-infrastructure/study.browser.mjs
mise exec -- uv run --managed-python make framework FRAMEWORK_PYTHON=python
```

The final Chrome run passed 90 journeys and 884 layout checks without console errors or failed requests. All 20 framework tests and the handbook checks passed. The browser suite saves local captures under `bin/m6/`. It covers the full rehearsal and storage pause at 320, 390, 720, 1024, 1440, 2560 and 5120 CSS pixels in light and dark themes. It also checks keyboard navigation, cancellation, blocked actions, failed requests and console errors. Impeccable checked the primary action and content at 390 × 844 and 1440 × 900. Its source scan reported 32 type-size and 14 radius advisories against the design map's body and control values. The studies retain the workspace's heading, metadata, panel and diagram scales.

**Scope and recovery.** Close or reset a study to discard the run. No rollback is needed on a cluster. These checks cover offline Chrome interactions only. Production authorization, durable receipts, storage and architecture qualification, scheduler decisions, actual recovery and live service continuity still require the implementation plan's tests. No application build, live cluster, Firefox or Safari qualification is claimed.
