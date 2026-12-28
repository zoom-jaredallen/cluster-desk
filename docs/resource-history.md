# Resource history

For per-container request recommendations and storage growth estimates, see [Deployment → Resources](resilience-and-infrastructure.md#review-resource-requests).

Open **Resource history** to inspect CPU, memory and storage over the last hour, 6 hours, 24 hours or 7 days. Use the namespace picker to switch between cluster and namespace readings. Follow a history link from node or pod diagnostics to open that resource directly. Expand **View samples** below a graph to inspect the same values and missing intervals with a keyboard or screen reader.

The graphs show historical readings from Prometheus. A gap means there was no usable reading at that evaluation time. A chart's sample age measures the time since its latest Prometheus evaluation, which can carry forward a recent scrape. The current readings come separately from Metrics Server and show its measurement age. The Dashboard continues to record short history from the snapshots read during the current browser session.

| Scope | History | Current capacity context |
| --- | --- | --- |
| Cluster | Hosts reporting to node-exporter. CPU in busy cores, used host memory and the used portion of root filesystems. | Node allocatable totals for CPU, memory and ephemeral storage when the bounded inventory is complete. Metrics Server contributes current CPU and memory. |
| Node | The same host measurements for the selected node, from its current lifetime. | CPU, memory and ephemeral storage allocatable. Compare host measurements with node conditions and workload requests in node diagnostics. |
| Namespace | Container CPU in cores, memory working set and PVC usage for claims with filesystem statistics. | Current CPU and memory from available pod samples. Follow **Namespace quotas** for configured ceilings and **Storage overview** for claims and capacity. |
| Pod | Container CPU and memory working set for the current pod UID. | Compare Metrics Server CPU and memory with current requests and limits. Follow pod diagnostics for scheduling, restarts and recent events. |

Prometheus host metrics include system processes. Kubernetes allocatable is the capacity available to schedule pods. PVC usage can omit offline volumes and drivers without volume statistics, and storage can be shared across pods. Namespace and cluster history include the resources that reported at each point in the window. Declared capacity and pod resources describe the current configuration.

## Configure Prometheus

Set `CLUSTERDESK_PROMETHEUS_URL` to a trusted, single-cluster Prometheus endpoint, for example `http://prometheus.monitoring.svc:9090`. Allow egress to that service. Clear the setting and restart Cluster Desk to disable historical queries. Current readings, capacity context and Dashboard history remain available according to each session's Kubernetes rights.

The fixed queries expect these scrape labels and metrics.

| Job | Metrics and labels |
| --- | --- |
| `node-exporter` | `node_cpu_seconds_total`, `node_memory_MemTotal_bytes`, `node_memory_MemAvailable_bytes`, `node_filesystem_size_bytes` and `node_filesystem_free_bytes`. Apply a `node` label matching the Kubernetes node name. The storage series uses the root mountpoint. |
| `kubernetes-cadvisor` | `container_cpu_usage_seconds_total` and `container_memory_working_set_bytes`, with `namespace`, `pod` and `container`. Pod detail also requires the UID in the cgroup `id` label. Both cgroupfs and systemd path forms are supported. |
| `kubernetes-nodes` | `kubelet_volume_stats_used_bytes` with `namespace` and `persistentvolumeclaim`. Multiple observations of a claim contribute one value per evaluation. |

Node and namespace queries start after the current resource's creation plus a five-minute lookback allowance. Node exporter labels can be reused if a host is reprovisioned while the Kubernetes node object is retained. Pod history requires both the namespace and pod name and matches the current UID's cgroup segment. Missing population, gaps, delayed scrapes and name-label attribution can limit the series.

Prometheus is optional and read-only. The service uses the official Go query client with fixed expressions, up to 361 evaluation points per metric, four seconds per history read, a 256 KiB response limit per metric and at most eight simultaneous provider requests. Provider credentials, redirect responses and client-selected query expressions are rejected. Provider readings are available to trusted local sessions and unrestricted managed administrators. Kubernetes reads use the caller transport and required scope. The current usage API is `metrics.k8s.io/v1beta1`. Large current inventories are bounded and may produce partial readings.
