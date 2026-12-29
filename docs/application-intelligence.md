# Investigate a failing Deployment

Open **Workloads**, select a namespace and choose the Deployment. A Deployment alert also provides **Application health** when the resource identity is available. **Deployment details** opens the original resource view.

## What changed?

**Health** shows current workload and endpoint evidence alongside recent changes and the consumers of a selected configuration. Use **Timeline** for the full interval, source coverage and older pages. Choose 15 minutes, one hour or 24 hours. Selecting an observation opens its target, time, source, safe field changes and available links.

- Use occurrence times to order events. Observation time records when Cluster Desk read the source. Clock skew, denied access and expired Kubernetes events limit what can be reconstructed.
- A Deployment with ready Pods can still have a broken Service. Check **Network** before calling a repair complete. An incomplete history can accompany healthy current endpoints.
- Use **Read Pod logs** for an identified Pod. A replacement with the same name has a different UID. Reopen Workloads after replacement or start a new page sequence after a conflict.
- Use **Rollout and recovery** to compare revisions and review the appropriate repair. For managed resources, follow the controlling source. See [Rollouts](rollouts.md) and [Application traces](application-trace.md).

## Only some consumers restarted after a Secret change

1. Open **Configuration** and select the Secret. Inspect affected controllers, including scaled-down Deployments and scheduled Jobs. Managed ConfigMap and Secret editors also show impact before an edit or deletion.
2. Compare the confirmed edit time, resource version, latest observed Pod start and restart evidence. A start time alone cannot prove that an application loaded a particular version. External changes may have no authoritative edit time. Missing evidence leaves usage unknown.
3. Check how each consumer obtains configuration.

| Use | What to do |
| --- | --- |
| Environment, environment imports, init containers or subPath mounts | New Pods are needed to consume the change. Check the owner and available capacity before replacing Pods. |
| Volume or projected source | Allow time for propagation. Confirm that the application reloads its files. |
| Image pull reference | Check a subsequent pull. Existing running processes do not demonstrate pull access. |
| Scheduled work or zero replicas | Check the next run or scale-up. Inspect any Jobs already running separately. |
| Managed or otherwise ineligible controller | Follow its owner. ExternalSecret links require the resource definition to be available to the explorer. |

4. Where enabled, select up to eight eligible rolling Deployments. Choose **Review restart**. Save the request ID. Confirm the displayed Deployment name for one target or the namespace for multiple targets. Editing configuration never automatically restarts a workload.
5. Choose **Read receipt** to check submitted steps. A verified step means the controller reported the expected rollout and available replicas. Check an application health marker separately. After a lost response, use **Find a restart receipt** in Configuration with the original account and request ID. A receipt for an earlier configuration revision is read-only. Use **Retry remaining** for a transient failure within a current review. After reopening or a blocked step, **Review remaining** creates a fresh review restricted to unchanged pending targets. Refresh after replacement, a conflicting edit or an expired review. Resolve unknown outcomes before starting another action.
6. Refresh Health and retest the relevant request path. To reverse a bad configuration, restore the intended revision through its owner, review the resulting impact and verify the new rollout. Configuration recovery never requires displaying a previous Secret value.

## Where did the request fail?

Choose **Network** and select a path. Inspect the first confirmed failure and the evidence for each hop. **Review Services and Ingresses** moves to the existing [publishing controls](workload-services.md). Use a reviewed change or edit the managing source, then choose **Refresh paths** and explicitly repeat the approved checks.

Service and HTTPS Ingress tests originate from Cluster Desk. A successful test through that Ingress still leaves independent outside-client access unverified. Test from the actual client network for split DNS, private routing and public exposure. See [configuring diagnostics](route-diagnostics.md) for target restrictions, checks and revocation.

## Permissions, storage and recovery

The Workloads module supplies the namespaced APIs. The current identity needs read access to the relevant Deployment, ReplicaSets, Pods, events, Services, EndpointSlices, Ingresses and workload templates. Policies, certificates, claims, delivery controllers and logs have separate visibility. Reference discovery uses the metadata media type for Secrets. Kubernetes still authorizes a Secret get by resource, so grant it only to an appropriate identity. Missing permissions appear as gaps.

The chart defaults keep these optional functions disabled. Enable only the required controls, with persistent Cluster Desk database storage for restart receipts and history.

| Helm value | Standalone setting | Scope |
| --- | --- | --- |
| `operations.configRollouts` | `CLUSTERDESK_CONFIG_ROLLOUTS=true` | Requires authorized writes, active namespace identity, scoped Deployment reads, patch permission and admission review. Reviews expire after five minutes. |
| `operations.configMapHistory` | `CLUSTERDESK_CONFIGMAP_HISTORY=true` | Also requires a directly managed, non-sensitive ConfigMap annotated `clusterdesk.local/retain-config-history=true`. Applies to subsequent confirmed console edits. |
| `routeProbes` | `CLUSTERDESK_ROUTE_PROBES` | Operator-approved HTTP targets and exact identities. An empty list disables all active tests. |

The edit journal retains up to 256 identity and revision timestamps. The restart journal holds 128 reviews and receipts, protects unresolved outcomes and reconciles submitted work under capacity pressure. Keep request IDs until recovery has been verified. Opted-in ConfigMap comparisons retain up to eight changes per object and 128 records in total, with an 8 KiB record limit. Protect database backups accordingly. Turning off retention stops collection and access. It does not purge existing backups or the stored comparisons.

For a rollback, stop new restart submissions, verify pending generations, retain the database and receipt IDs, and remove probe approvals. Revert the matching image and chart through their installation owner. Existing Kubernetes workloads continue independently. No external observer, controller or background history collector is installed.
