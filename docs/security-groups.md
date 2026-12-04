# VM security groups

Open **Security groups** in Infrastructure to manage one shared definition across namespaces. The namespace picker narrows the Interfaces view and sets the initial rollout scope. The library and its edits always span enrolled namespaces.

## Configure access

Enable the VM module and writes for changes. Managed mode requires the administrator role and uses the enrolled workload namespaces. Local and caller-token modes use the Kubernetes caller and need cluster-wide inventory reads. Proxy viewer mode excludes this feature.

* Choose a protected management namespace. The default is `cluster-desk`. Set `CLUSTERDESK_SECURITY_NAMESPACE` in the chart's `env` list to override it.
* Bind the [registry Role](../examples/managed/security-registry-role.yaml) there. The first save creates the ConfigMap. Remove the general ConfigMap create grant afterwards if other features permit.
* Bind the [workload Role](../examples/managed/security-workload-role.yaml) separately in each enrolled VM namespace. For inventory alone, retain the read verbs. A shared attachment must also be visible in an enrolled namespace.
* Use admission controls to reserve `security.clusterdesk.io/*` metadata for trusted writers, including KubeVirt label propagation. Restrict edits to the central registry and generated policies. Kubernetes RBAC grants VM patch and policy writes across a namespace. Group references depend on trustworthy pod labels.

The examples define Roles. Bind them to the managed application service account through your normal deployment process. Back up the registry before changing its namespace or replacing it. Its Kubernetes UID identifies its generated resources.

## Create and assign a group

1. Open **Security groups** and select a group name or **Create group**. Use the **Inbound rules** and **Outbound rules** tabs to choose isolation independently. The breadcrumb returns to the directory. The URL identifies the group and tab. Unsaved changes stay in this browser page. Each selected direction isolates the corresponding launcher traffic when the policy takes effect. An empty direction contributes zero allowances. Other policies selecting the same pod can still allow traffic.
2. Choose a common service such as SSH, HTTPS or DNS, or choose custom TCP or UDP. Enter the destination port and optionally a larger inclusive end port. Specify a canonical IPv4 CIDR or peer group as the inbound source or outbound destination. Self references work. Peer membership is direct. An empty peer contributes zero allowances.
3. Select the **Interfaces** tab, or open **Virtual machines → VM → Security groups**. A VM can have several groups. Assignments follow the VM UID and network name. Multus assignments also record the attachment UID. Recreated objects require fresh selection.
4. Review and save the library. The central `clusterdesk-security-groups` ConfigMap holds the current and previous definitions, capped together at 900 KiB. This design needs no additional database, CRD or continuously running controller.
5. Open **Rollout**. Inspect the proposed resources, choose one namespace for a staged change or all enrolled namespaces, then review the server dry run. Table filters affect display only. Confirm the reviewed scope within five minutes.

## Reuse rules and groups

Open **Templates** to start with web, SSH, remote desktop or DNS rules. Choose the allowed peers before saving. **Create template** stores a shared definition. **Save as template** starts from an existing group. Templates cannot carry VM assignments or serve as live peers.

**Use template** and **Duplicate group** make independent copies without assignments. Self references follow the copy. Other peer references still point to their original groups. Later template edits leave existing groups unchanged. **Duplicate rule** keeps the note and traffic settings. Change the traffic settings before saving. Two otherwise identical rules with different descriptions count as duplicates. Notes accept up to 240 printable characters.

Before downgrading, export the registry. Remove templates from the current and rollback definitions and preserve any notes you need separately. Older versions may interpret templates as groups or discard notes.

## Protocol and range support

* Single ports from 1 through 65535 work with both policy types. Service presets fill the protocol and numeric port. Editing those values changes the actual rule.
* Primary policies use Kubernetes `endPort`. Verify the first, middle and last ports on your network plugin. API admission alone cannot establish enforcement. A plugin without range support may honor only the first port.
* On configured secondary networks the compiler emits individual ports to avoid depending on a provider-specific range field. To bound generated policy size, Cluster Desk blocks rollout above 256 expanded ports per group on a secondary path. Unmanaged attachments remain intent only.
* ICMP appears disabled because [Kubernetes NetworkPolicy](https://kubernetes.io/docs/concepts/services-networking/network-policies/) has no ICMP selector. A separate provider integration would be needed to express a ping rule. ICMP has no TCP or UDP ports.
* Before downgrading to a release without range support, back up the registry and replace ranges in both the current and rollback definitions. Older clients can discard the optional `endPort` when rewriting the library.

## Interpret coverage

Filter **Interfaces** by enforcement. **Pending rollout** needs a resource update or launcher transition. Investigate **Blocked** in Rollout. **Unsupported network** means the app cannot apply policy on this path. **Policy applied** describes matching Kubernetes resources and launcher labels at the last refresh. Other policies and the network plugin still affect traffic.

The Interfaces directory refreshes every 30 seconds while visible. Editing pauses refresh to preserve drafts. **Automated check** identifies measurements supplied by a trusted workload runner. Open the interface for expected replies, unexpected replies, source and expiry. A matching automatic result takes precedence over a manual observation. Manual results remain local to the browser tab for up to an hour or until reload.

### Automated verification

Set `CLUSTERDESK_VERIFICATION_NAMESPACE` to a protected namespace to consume automated measurements. Give the application only `get` on the `clusterdesk-traffic-reports` ConfigMap for this integration. Restrict writes to trusted measurement publishers. Anyone who can edit this object can influence displayed results. Treat reports as operational evidence. They never change policy, approve rollout or authorize access.

A runner reads the current interface's opaque `observation` from `GET /api/v1/security-groups` before collecting results. Repeat the read afterwards and discard results if the observation changed. Store each report as a JSON string in the ConfigMap's `data`, keyed by the same observation. Merge concurrent publishers with a resource-version check and retire old keys. The following example shows one decoded value. Replace the placeholder and timestamp with actual observations.

```json
{"observation":"<current fingerprint>","at":1800000000,"source":"Application acceptance suite","allowed":6,"replies":6,"denied":4,"unexpected":0}
```

* Use UTC Unix seconds for the measurement time. Count expected successes and expected denials separately. Include positive controls so an unavailable service cannot establish isolation.
* The server requires both kinds of observation and all four counts. Every expected reply and zero unexpected replies yield **Verified**. A measured mismatch yields **Failed**. Missing, incomplete, future, expired or unrelated measurements cannot verify a policy.
* Automatic results expire after 15 minutes. Refreshing inventory invalidates results when the library, participating launchers or policy revisions change. Results cover only the checks performed by that runner.
* The paired qualification below includes a working publisher. Existing production interfaces need an appropriate workload measurement source. Cluster Desk never installs agents inside guests or initiates arbitrary network traffic.

For an existing application test suite, pipe its measurements through [the report converter](../scripts/e2e/traffic_report.py). It reads JSON on standard input and emits a ConfigMap merge patch. Publish that patch to the pre-created report object using a dedicated writer. Use the same fingerprint before and after the checks. A missing response from a broken fixture is inconclusive. Omit that run or pass a null observation to reject the entire batch.

```json
{
  "before": "<fingerprint before checks>",
  "after": "<fingerprint after checks>",
  "at": 1800000000,
  "source": "Application acceptance suite",
  "checks": [
    {"expected": true, "observed": true},
    {"expected": false, "observed": false}
  ]
}
```

```sh
python3 scripts/e2e/traffic_report.py < measurements.json > report-patch.json &&
  kubectl -n "$report_namespace" patch configmap clusterdesk-traffic-reports \
    --type merge --patch-file report-patch.json
```

Use one publisher per interface or serialize writes so an older sample cannot replace a newer one. Schedule checks more frequently than the 15-minute expiry when continuous coverage is required.

### Change history

**Security groups → History** shows recent saves, restorations and rollout outcomes across namespaces. Search by group, actor or change details, then open a row for the revision and additions or removals. The registry writes the journal atomically with each confirmed edit. Preview requests leave it untouched.

The library retains up to 50 group entries and 128 KiB within its existing 900 KiB ceiling. Each entry shows up to 40 differences. At capacity, older entries or an oversized entry can be omitted. Rollout results come from the caller-visible activity log and follow its retention. A failed rollout may have applied some resources. Inspect Rollout before retrying. History is a bounded operational record. Only the previous library snapshot supports one-step rollback. Back up the registry before downgrading because earlier writers discard history.

**Kubelab qualification** confirmed primary ingress and outbound isolation using separate policies per direction on the tested ARM64 and AMD64 masquerade guests. See the [candidate results and limits](candidate-qualification.md).

| Interface or observation | Meaning |
| --- | --- |
| Explicit masquerade on the pod network | Eligible for a namespaced Kubernetes NetworkPolicy targeting launcher pods |
| Automatic, bridge or other unqualified primary binding | Review required before assignment |
| Multus with a known attachment | Intent only by default |
| Configured secondary bridge | Eligible for MultiNetworkPolicy on the pinned attachment. Verify traffic separately |
| Missing or replaced interface | Remove the stale assignment and review its replacement |
| Template pending or awaiting instance | Inspect the VM template and active instance. Schedule a restart separately if necessary |
| Launcher matched | Observed binding, running launcher labels and desired policy specs agree. Secondary matches also require the attachment in every launcher network status |
| Revision matches | The generated object's policy spec matches the desired revision |

Refresh to resample observations. A matching spec or launcher leaves actual traffic enforcement unverified. Verify the cluster's policy engine and guest path separately. Review independent policies listed in the VM drawer, port translation, node traffic exceptions and any guest firewall. A group allowance creates no publication endpoint.

The compiler uses the official Kubernetes networking client and KubeVirt client. It emits one policy per direction, group and target namespace. A peer combines the namespace name and selected VM identities in the same selector entry. Primary peers use only primary assignments. Secondary peers use only members on the same attachment. Changes to peer membership can change another group's generated spec at the same group revision.

## Rollout and recovery

* Check DNS, guest access, management and migration dependencies before introducing isolation. Removing the final selecting policy can reopen a direction. Keep a separate isolation group assigned where a baseline is required.
* Cluster Desk stages policy creates and updates, changes VM template labels, then retires obsolete policies. Existing launchers can retain earlier labels. Check all launchers during migration. Schedule any necessary guest restart independently.
* Each confirmation rereads the plan and repeats admission dry runs. Changes use Kubernetes identity and version checks. Writes across objects are sequential. A namespace rollout can affect cross-namespace peers while other namespaces await rollout. On interruption, refresh and review remaining changes.
* For a Git-managed VM, apply the proposed template labels through its owner and refresh. Resolve foreign ownership or unexpected spec drift at the source. Refresh and review after corrections.
* **Restore previous** restores one library snapshot. Review and apply the resulting rollout separately. To retire a group, remove references and assignments, save, roll out cleanup, then delete the group. Complete cleanup before removing a namespace from enrolment.
* The REST entry point is `/api/v1/security-groups`. GET reads the plan. POST previews a save, rollback or rollout. Confirmation resubmits the same request with the returned review token, expiry and confirmation flag. See the [OpenAPI contract](../api/openapi.json).

## Upgrade existing primary groups

Review **Rollout** after upgrading. Inbound rules keep the original name. Outbound rules use the same name with an `-egress` suffix. Update any admission naming constraints first. The planner stages the new outbound policy before converting or retiring a combined or outbound-only object. Existing policies change only on confirmation. Recheck both directions after convergence. A partial rollout can leave overlapping allowances. Complete the migration before relying on isolation. Before reverting to an older binary, detach and retire the new policies using the current version.

## Optional secondary provider (experimental)

The following settings are specific to MultiNetworkPolicy. The [Kube-OVN guest trial](kube-ovn-qualification.md) used a separate native API directly. Enabling these settings does not add Kube-OVN SecurityGroup support to Cluster Desk.

See the [isolated provider qualification](multus-qualification.md) before enabling a secondary attachment.

Cluster Desk can write [MultiNetworkPolicy](https://github.com/k8snetworkplumbingwg/multi-networkpolicy) v1beta1 through the shared client-go dynamic client. An administrator must supply and qualify a compatible network controller. Installing the CRD alone does not enforce traffic. Leave this option unset for untested bridges, including guest-managed LAN addresses in Kubelab.

1. In an isolated environment, verify controller support for the exact CNI, KubeVirt binding, address allocation, node architectures, selector expressions, namespace peers, IPv4 CIDRs and independent directions. Include every possible guest destination node. A healthy DaemonSet can still omit a node. Use a disposable pair of guests and a timestamped application response on the secondary interface. Confirm allowance, isolation in each direction, restoration, restart and cleanup. Check that the primary interface remains independent. Repeat after any provider, node or network change.
2. Bind the [optional Roles](../examples/managed/security-multus-roles.yaml) separately, alongside the normal workload Role. Reserve membership labels, the policy target annotation and generated policy names with admission controls. The default chart installs no controller or secondary write grants.
3. Pin the attachment UID, SHA-256 of the exact UTF-8 `spec.config` bytes (without an added newline), and the provider DaemonSet identity and generation. Replace all sample values. Each key must name an enrolled namespace and its own attachment.

```yaml
env:
  - name: CLUSTERDESK_MULTUS_POLICIES
    value: >-
      {"lab/blue":{"uid":"attachment-uid","configSHA256":"replace-with-64-hex-digits","controller":"network-system/secondary-policy-controller","controllerUID":"daemonset-uid","generation":1}}
```

4. Review **Interfaces** and **Rollout**, including previously saved intent. Only a unique, non-default Multus attachment with a bridge binding in the guest namespace is eligible. Policies carry a single local `k8s.v1.cni.cncf.io/policy-for` target. The separate `security.clusterdesk.io/secondary` VM identity keeps primary and secondary memberships independent. Empty peer sets grant nothing. Shared definitions can generate separate policies on several networks.
5. Confirm the dry run, inspect actual launcher attachment status and repeat traffic checks. Cluster Desk reports observed selection only. It does not monitor packets, move guests or continuously reconcile policies. Missing permissions or APIs can prevent loading inventory. Changed pins or incomplete controller readiness block rollout. Existing objects remain until explicitly reconciled.
6. Before removing a pin, provider, namespace or grant, detach assignments, confirm retirement and verify cleanup. Restore the original configuration to reconcile leftover objects. If an attachment has been replaced, review orphaned objects manually before enrolling the replacement.

For a repeatable API lifecycle check, install the upstream CRD in a disposable K3s instance and run the following from the repository. The test creates and removes a temporary namespace. It checks server dry runs and persistence for create, update and delete on both directions. It does not install a network controller or certify traffic.

```sh
CLUSTERDESK_TEST_MULTUS_KUBECONFIG=/path/to/isolated.yaml \
  go test -count=1 ./internal/app -run TestSecondaryAPISandbox
```

## Repeat the mixed-architecture qualification

Use a test cluster with KubeVirt, primary masquerade networking, NetworkPolicy enforcement, cluster DNS, and native AMD64 and ARM64 capacity. The ARM64 guest requests a dedicated core on a CPU Manager node. The fixture needs access to the pinned CirrOS and BusyBox images. Run from the repository root with Go, Python 3, kubectl and virtctl available. Use a kubeconfig authorized to create two disposable namespaces and their test resources.

```sh
cfg=/path/to/test-kubeconfig
work="$(mktemp -d)/paired"
python3 -B scripts/e2e/security_groups.py setup --work "$work" --kubeconfig "$cfg"
go build -o "$work/desk" ./cmd/clusterdesk
CLUSTERDESK_VERIFICATION_NAMESPACE="$(cat "$work/name")-arm64" \
CLUSTERDESK_SECURITY_NAMESPACE="$(cat "$work/name")-arm64" \
  "$work/desk" -listen 127.0.0.1:18746 -allow-writes -kubeconfig "$cfg" &
desk_pid=$!
python3 -B scripts/e2e/security_groups.py qualify --publish --work "$work" --kubeconfig "$cfg"
kill "$desk_pid"
python3 -B scripts/e2e/security_groups.py cleanup --work "$work" --kubeconfig "$cfg"
```

If required, add `--tolerate key=value` to setup for a NoSchedule taint. Keep the work directory until cleanup finishes. Even after a failed run, stop the local server and run cleanup. It checks namespace identity before requesting deletion. Confirm both namespaces disappear.

The paired guests exchange application replies over TCP and UDP across namespaces. Each stage requires three fresh matching reports in both directions. The fixture checks ports 18081–18083 and both adjacent ports, isolates each direction separately, restarts both guests, checks that previous observations no longer match and restores the five test ports. A separate report service stays available to the reader. This exercise covers only the primary guest path.

## Managed verification schedules

The Helm chart can run a dedicated CronJob in its release namespace. It defaults to off. In a Flux installation, commit the following under HelmRelease values to process a trusted external measurement feed.

```yaml
verification:
  enabled: true
  intervalMinutes: 5
  suspend: false
  inputConfigMap: clusterdesk-verification-inputs
```

Choose 1, 2, 3, 5 or 10 minutes. The schedule uses UTC, forbids overlapping scheduled jobs and retains at most two successes and three failures for up to a day. Set `suspend` in Git to pause new jobs and hide scheduled evidence. A running job may finish. Disable the feature to remove its chart resources. Keep the worker-owned output data out of Git.

In **Security groups → Interfaces**, inspect the schedule and follow **View jobs** for the CronJob and its runs. The summary counts processed measurements across the installation. Each interface independently requires a current matching observation. The page refreshes every 30 seconds while visible. A successful empty input run means the publisher is waiting. An overdue run (one interval plus two minutes) suppresses scheduled evidence. Check scheduling, image pulls, runner logs and publisher permissions when runs stop.

### Measurement contract

Only trusted administrators and application test services should write the input, output or fixture configuration, or control these jobs. These are trusted observations. Cluster Desk cannot independently establish their origin. Restrict workload creation in the release namespace too. Never include credentials or guest payloads.

Supply a JSON array in ConfigMap key `measurements.json`. Each item uses the following shape. Substitute actual Unix seconds and the 64-character observation from the security groups API immediately before and after the application test.

```json
[{"before":"<observation>","after":"<observation>","at":1796370904,"source":"paired guest application","checks":[{"expected":true,"observed":true},{"expected":false,"observed":false}]}]
```

Use a working control on the same interface, establish a healthy baseline, and repeat after restoring the rule. Omit inconclusive measurements. A broken service alone cannot establish a deny. The worker rejects changed identities, duplicate observations, incomplete pairs, future dates and samples aged 15 minutes or more. Each batch replaces the previous snapshot (256 items and 512 KiB maximum). Reprocessing preserves the sample time. Failed expectations are published and the Job fails. Invalid batches clear scheduled results. If a runner cannot start or publish, the previous results remain subject to expiry and the overdue check. A change in the current observation immediately invalidates matching evidence. The separate RC7 report feed remains supported. Newer valid evidence wins, with failures taking precedence on a tie.

### Run an application test with each job

Set `verification.runnerImage` to a trusted multi-platform image pinned by digest. Its entrypoint runs as UID 65532 with a read-only root and writes the array to `/measurements/measurements.json` in memory. Optionally set `verification.runnerConfigMap` for read-only, non-sensitive settings at `/fixture`. Return zero after recording conclusive observations, including failed expectations, so the publisher can record the outcome. Missing or empty runner results fail. This mode replaces the external input mount. The whole job has 110 seconds.

Only the publisher mounts a short-lived Kubernetes token. Its dedicated service account can read and update one named output ConfigMap. The chart grants the application read access to that output. The workload denies inbound traffic and needs outbound access to the API and any trusted application fixture. Review namespace policies and restrict destinations for your installation. No guest login, VM modification or provider installation is performed by the schedule.

See [the isolated guest example](../scripts/e2e/guestfixture/README.md) and [actual provider results](multus-qualification.md). Never infer guest isolation from a successful pod test.
