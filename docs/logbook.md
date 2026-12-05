# Search workload logs

Open **Logs** under **Workloads**, or open the log workspace from a Pod. Choose up to eight streams by namespace, Pod and container. The picker includes regular, init and ephemeral containers. A Pod link preselects a stream when its Pod UID and container still match.

Choose **Current** or **Previous** under **Container instance**. Previous logs are available when Kubernetes retains the last terminated instance for that container. Enter optional case-sensitive text and select **Search Pod logs**. Results are oldest first, with a UTC timestamp and stream on each line. Check the stream statuses when a result is incomplete or a container has no previous logs.

Use **Refresh results** to read another snapshot. **Start auto-refresh** reads a snapshot every ten seconds while the page is visible. **Pause auto-refresh** keeps the last snapshot on screen. A replacement Pod has a new UID. Return to **Browse all Pod streams** to select the replacement.

Each request reads up to 200 lines and 64 KiB per stream. The merged view keeps up to the newest 300 lines within a 256 KiB text budget. Kubernetes can rotate logs before they are read, so a search covers the bounded snapshots. Look for the response limit notice when some text or lines were dropped.

## Loki archive

An operator can set `CLUSTERDESK_LOKI_URL` to the HTTP or HTTPS origin of a Loki service for the connected cluster. The service must accept form POST requests to `/loki/api/v1/query_range` and label records with `namespace`, plus `pod` and `container` for name-based filters. Cluster Desk uses a fixed endpoint and does not forward caller credentials or follow redirects. Remove the setting to disable the archive.

The archive is available in trusted local mode and to unrestricted managed administrators. A caller-token session or namespace-scoped managed role cannot query the shared archive. Kubernetes logs still work when the archive is disabled or unavailable.

Choose **Loki archive**, a namespace and a range from 15 minutes to 24 hours. Optionally enter exact Pod and container names and literal, case-sensitive message text. Each search requests up to 300 entries and reads at most 1 MiB from Loki. Archived records use names and can include earlier Pods that shared a name. They carry no current Pod UID.

## Access and sensitive data

Kubernetes reads require access to list or get Pods and to get the `pods/log` subresource. Managed Kubernetes log reads retain the namespace administrator requirement and installation write enablement of the existing Pod logs action. Proxy viewers cannot use the log workspace.

Cluster Desk sends search text in a read-only POST body and does not save search terms or log results. Common credential patterns and recognisable private-key blocks are masked on a best-effort basis. Logs can still contain sensitive data. Review any output before sharing it.
