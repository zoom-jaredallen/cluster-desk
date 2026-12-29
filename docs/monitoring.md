# Monitoring and guest diagnostics

Open **Dashboard → Resource checks** to choose a CPU and memory threshold and open a node with high usage or missing samples. The selection lasts for the current view. Disk failures follow the namespace filter. Dashboard charts retain up to one hour of samples while the view is active.

Open a guest and scroll to **Diagnostics**. Findings group matching evidence by source. Compare timestamps, current state, the last failed instance identity, retry time and events before changing anything. A previous launch can have a different cause. A running instance can also retain a failed migration result after events expire. Check the destination and time under **Last migration** before retrying. A report can include failures for placement, storage, memory, image downloads, architecture, networking, quota or KVM register initialization. Missing evidence is inconclusive.

On main after RC2, a closed migration socket gets its own finding. It tells you the connection ended. Inspect earlier source and destination launcher events to identify why. Specific evidence such as a failed CPU register restore takes priority. Unknown failures still include follow-up steps. KubeVirt must report a successful abort before the app labels a transfer cancelled. Verify the host, console and workload independently.

The server consults authorized VM, instance, launcher status, event and metrics APIs. It checks both current and previous container exits. It does not request unrestricted pod logs. A QEMU error present only in a deleted launcher log may be unavailable. Use independent log retention for intermittent host problems. Review downloaded JSON before sharing it because Kubernetes event messages can contain operational details.

## Prometheus

GET `/api/v1/metrics` returns Prometheus text exposition using the same caller and module permissions as inventory. Append `?namespace=guests` to filter VMs, disks and requested storage. Node measurements remain cluster-wide. The dashboard download is a single sample. No database or collector runs inside Cluster Desk.

Use a dedicated read-only identity. For a managed deployment, configure a separate viewer login at the ingress and in the role map. Store the scraper password outside Git. Keep TLS verification enabled. For example, mount the password file in an existing Prometheus deployment and add this scrape job.

```yaml
scrape_configs:
  - job_name: cluster-desk
    scheme: https
    metrics_path: /api/v1/metrics
    scrape_interval: 60s
    scrape_timeout: 20s
    basic_auth:
      username: observer
      password_file: /etc/prometheus/credentials/desk
    static_configs:
      - targets: [desk.example.org]
```

Each scrape reads inventory. At most two run concurrently per process. Missing measurements are omitted. Track Prometheus up and clusterdesk_inventory_warnings alongside resource series. Capacity uses the inventory denominator, typically allocatable. Bound storage counts requested bytes, independent of filesystem usage. Node CPU is in cores and memory in bytes. VM status and disk phase are one-valued gauges with state labels.

Adapt the [example alert rules](../examples/monitoring/alerts.yaml) to your environment. Load them through the existing Prometheus rule_files configuration and route notifications through your own Alertmanager.

## Alerts

Open **Operations → Alerts** and choose a namespace. **Active** includes previously observed issues whose recovery is still unknown. Use **Incomplete sources** to see unavailable or denied checks. Filter by severity, source or namespace. **Recommendations** separates preventive advice, such as a certificate expiring in 8–30 days, from failures. **Resolved** needs positive recovery evidence. A replacement object starts a separate history. A Service without ready endpoints can be intentional when scaled to zero. Follow [Trace application](application-trace.md) to check the selector, controller and Pod readiness.

**Refresh alerts** runs authorized checks and refreshes provider status. Cluster Desk keeps bounded, in-memory observations for this session. No background evaluator runs in the console. A lost session, restart, evicted entry or missed observation can leave gaps. A missing object or inaccessible source cannot prove recovery.

| Coverage | Conditions |
| --- | --- |
| Namespace snapshot | Pending Pods, failed Deployment rollouts and Services without ready endpoints. Optional sources include expiring certificates, failed Flux reconciliation and guest failures. Application backup failures need backup access and a later verified snapshot receipt to clear. |
| Cluster snapshot | Clear the namespace filter for node pressure, Longhorn replica health, Desk backup state and a summary of sign-in throttling, subject to permissions and enabled integrations. No usernames or source addresses appear in that summary. |
| Continuous | Only rules installed and evaluated by an external monitoring system. The built-in export covers Pod container restarts. **Silenced** reflects current Alertmanager state. Local observations stay visible while notifications are paused. |

### Connect an existing monitoring installation

All three settings are optional. Use a trusted, dedicated installation for this cluster. Cluster Desk assumes the provider's Pod UIDs belong to this cluster. Limit service access and egress to the approved origins. Use HTTPS where available. The adapters accept HTTP on trusted networks. Supply an origin only, with no credentials, path, query or fragment. The browser never supplies the provider URL or channel credentials.

| Helm value | Server environment | Purpose |
| --- | --- | --- |
| `observability.prometheusURL` | `CLUSTERDESK_PROMETHEUS_URL` | Check for the restart counter when preparing a rule. |
| `observability.alertmanagerURL` | `CLUSTERDESK_ALERTMANAGER_URL` | Read current Pod alerts and assigned receivers. |
| `observability.alertSilences` | `CLUSTERDESK_ALERT_SILENCES` | Explicit boolean opt-in to silence writes. Defaults to false. Requires an Alertmanager origin and console write access. |

Only trusted local operators and unrestricted managed administrators have access to shared monitoring. The provider view shows up to 100 matching alerts with a rule, namespace, Pod and UID. A reachable provider or a receiver assignment cannot prove delivery. Verify routing and resolved messages with a disposable receiver. Keep credentials, retries, channel configuration and notification history in the monitoring system.

1. Select a namespace, open **Export a pod restart rule** and choose a threshold and duration. The draft checks the largest per-container increase over ten minutes for each Pod UID. A missing or unavailable metric means coverage is unverified. Check that kube-state-metrics exposes `kube_pod_container_status_restarts_total` with namespace, pod and uid labels.
2. Review the downloaded PrometheusRule, the monitoring namespace selectors and receiver routes. Install it through the existing monitoring source of truth. Exporting a draft performs no Kubernetes write.
3. To pause notifications, choose **Silence** on a current provider alert. Select 5, 15 or 60 minutes and a reason. Check the Pod UID and expiry, then type the rule name. The server rechecks the alert and matches every label exactly. It records the requesting actor and reason in the provider. The two-minute review belongs to one actor and one server process.
4. After an uncertain response use **Check receipt** on the same review. Cluster Desk checks for an existing silence without sending a new silence to Alertmanager. If the original confirmation never arrived, the check retires that review and reports **Silence not submitted**. Start a fresh review only if you still want to silence the alert. If the review expires, the server restarts or the drawer closes, check Alertmanager before starting another review. For early removal expire that specific silence at the provider.
5. To disconnect, turn off silence writes and clear the Alertmanager origin. Remove only rules and silences created for the integration through their owning systems. Local checks continue. Removing a connector does not revoke an existing silence.

The [server adapter](../internal/app/alert_delivery.go) reuses the existing Prometheus query client. For Alertmanager it implements just the [v2 API](https://github.com/prometheus/alertmanager/blob/main/api/v2/openapi.yaml) alert list and silence list/create operations with a bounded HTTP client. This avoids pulling the Alertmanager server module into the console for three calls. The adapter rejects redirects, limits responses to 512 KiB and projects selected fields. No new direct dependency or Kubernetes permission is required.
