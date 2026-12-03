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
