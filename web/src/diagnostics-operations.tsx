import { observationLink } from "./diagnostics-navigation";
import { RefreshCw } from "lucide-react";
import { lazy, Suspense, useState, type ReactNode } from "react";
import type {
  OperationCandidate,
  OperationCapacity,
  OperationCondition,
  OperationEvent,
  OperationEventList,
  OperationFinding,
  OperationNode,
  OperationNodeDetail,
  OperationNodeList,
  OperationNodePod,
  OperationPod,
  OperationPodDetail,
  OperationPodList,
} from "./api/generated";
import { Badge, PageActions, Pair, Status } from "./components";
import {
  diagnosticBack,
  diagnosticDetailLink,
  diagnosticRoute,
  diagnosticViewLink,
  diagnosticViews,
  type DiagnosticView,
} from "./diagnostics-navigation";
import { RowTable, useRows, type Column } from "./resource-table";
import { useData } from "./use-data";
import "./diagnostics-operations.css";

const NodeMaintenance = lazy(() =>
  import("./node-maintenance").then(m => ({ default: m.NodeMaintenance })),
);
const Evacuation = lazy(() => import("./evacuation-review"));
const root = "/api/v1/operations/";
const namePart = encodeURIComponent;
type ReadState = OperationNodeList["state"];

function apiURL(path: string, params: Record<string, string> = {}) {
  const query = new URLSearchParams(
    Object.entries(params).filter(([, v]) => v),
  );
  return root + path + (query.size ? "?" + query : "");
}

function nodeLink(name: string, uid: string) {
  return diagnosticDetailLink(location.hash, {
    view: "nodes",
    node: name,
    uid,
  });
}

function podLink(name: string, scope: string, uid: string) {
  return diagnosticDetailLink(location.hash, {
    view: "pods",
    scope,
    pod: name,
    uid,
  });
}

function shortTime(value?: string) {
  if (!value) return "Time unavailable";
  const date = new Date(value);
  return Number.isFinite(date.getTime())
    ? date.toLocaleString()
    : "Time unavailable";
}

function When({ value }: { value?: string }) {
  if (!value) return <>Time unavailable</>;
  return <time dateTime={value}>{shortTime(value)}</time>;
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="panel operation-diagnostic-section" aria-label={title}>
      <div className="panel-head">
        <h2>{title}</h2>
      </div>
      {children}
    </section>
  );
}

function ReadNotice({
  resource,
  state,
}: {
  resource: string;
  state: ReadState;
}) {
  const text = {
    available: "",
    partial: `${resource} are incomplete. The available results are shown here.`,
    denied: `Kubernetes denied access to ${resource.toLowerCase()}.`,
    missing: `Kubernetes did not serve the API for ${resource.toLowerCase()}.`,
    unavailable: `${resource} could not be read.`,
  }[state];
  return text ? (
    <p className="operation-diagnostic-notice" role="status">
      {text}
    </p>
  ) : null;
}

function FetchNotice({ error, busy }: { error?: string; busy: boolean }) {
  if (error)
    return (
      <div className="panel empty" role="alert">
        {error}
      </div>
    );
  if (busy)
    return (
      <div className="panel empty" role="status">
        Reading diagnostics…
      </div>
    );
  return null;
}

function Refresh({ busy, refresh }: { busy: boolean; refresh: () => void }) {
  return (
    <button type="button" disabled={busy} onClick={refresh}>
      <RefreshCw size={15} aria-hidden /> {busy ? "Refreshing…" : "Refresh"}
    </button>
  );
}

const nodeColumns: Column<OperationNode>[] = [
  {
    key: "name",
    label: "Name",
    value: (n) => n.name,
    render: (n) => <a href={nodeLink(n.name, n.uid)}>{n.name}</a>,
  },
  {
    key: "architecture",
    label: "Architecture",
    value: (n) => n.architecture,
    render: (n) => <Badge value={n.architecture} />,
  },
  {
    key: "health",
    label: "Health",
    value: (n) => n.ready,
    render: (n) => <Status value={n.ready} />,
  },
  {
    key: "scheduling",
    label: "Scheduling",
    value: (n) => (n.unschedulable ? "Cordoned" : "Enabled"),
  },
];

const podColumns: Column<OperationPod>[] = [
  {
    key: "name",
    label: "Name",
    value: (p) => p.name,
    render: (p) => <a href={podLink(p.name, p.namespace, p.uid)}>{p.name}</a>,
  },
  { key: "namespace", label: "Namespace", value: (p) => p.namespace },
  { key: "scheduling", label: "Scheduling", value: (p) => p.scheduling },
  {
    key: "node",
    label: "Node",
    value: (p) => p.node || "Unassigned",
    render: (p) =>
      p.node ? <a href={nodeLink(p.node, "")}>{p.node}</a> : "Unassigned",
  },
  {
    key: "created",
    label: "Created",
    value: (p) => p.createdAt,
    sort: (p) => (p.createdAt ? Date.parse(p.createdAt) : null),
    render: (p) => <When value={p.createdAt} />,
  },
];

const codeLabels: Record<string, string> = {
  "insufficient-cpu": "Insufficient CPU",
  "insufficient-memory": "Insufficient memory",
  "insufficient-ephemeral-storage": "Insufficient ephemeral storage",
  "pod-slots": "No pod slots",
  "node-affinity": "Node affinity or selector mismatch",
  taint: "Untolerated taint",
  cordoned: "Unschedulable node",
  storage: "Volume binding or affinity",
  "host-ports": "Host port conflict",
  topology: "Topology spread constraint",
};

function EventSummary({ event }: { event: OperationEvent }) {
  return (
    <>
      {event.summary}
      {!!event.codes.length && (
        <small>
          {event.codes
            .map((code) => codeLabels[code])
            .filter(Boolean)
            .join(" · ")}
        </small>
      )}
    </>
  );
}

function eventReference(e: OperationEvent) {
  const label = e.objectName || "Resource unavailable";
  if (e.objectName && e.objectKind === "Pod")
    return (
      <a href={podLink(e.objectName, e.namespace, e.objectUID ?? "")}>
        {label}
      </a>
    );
  if (e.objectName && e.objectKind === "Node")
    return <a href={nodeLink(e.objectName, e.objectUID ?? "")}>{label}</a>;
  return label;
}

const eventColumns: Column<OperationEvent>[] = [
  {
    key: "summary",
    label: "Event",
    value: (e) => e.summary,
    render: (e) => <EventSummary event={e} />,
  },
  {
    key: "resource",
    label: "Resource",
    value: (e) => e.objectName,
    render: (e) => (
      <>
        {eventReference(e)}
        {e.objectKind && (
          <small>
            {e.objectKind} · {e.namespace}
          </small>
        )}
      </>
    ),
  },
  {
    key: "type",
    label: "Type",
    value: (e) => e.type,
    render: (e) => <Status value={e.type} />,
  },
  { key: "source", label: "Source", value: (e) => e.source },
  {
    key: "observed",
    label: "Last observed",
    value: (e) => e.observedAt,
    sort: (e) => (e.observedAt ? Date.parse(e.observedAt) : null),
    render: (e) => <When value={e.observedAt} />,
  },
  { key: "count", label: "Count", value: (e) => e.count },
];

function DirectoryTable<T>({
  data,
  title,
  resource,
  columns,
  rowKey,
  empty,
  facets,
  initialOrder,
  extra,
}: {
  data: { state: ReadState; items: T[] };
  title: string;
  resource: string;
  columns: Column<T>[];
  rowKey: (item: T) => string;
  empty: string;
  facets?: Parameters<typeof useRows<T>>[0]["facets"];
  initialOrder?: string;
  extra?: (item: T) => string[];
}) {
  const view = useRows({
    name: title,
    rows: data.items,
    columns,
    facets,
    initialOrder,
    extra,
    share: true,
  });
  return (
    <section className="panel" aria-label={title}>
      <ReadNotice resource={resource} state={data.state} />
      {(data.state === "available" || data.state === "partial") && (
        <RowTable
          view={view}
          rowKey={rowKey}
          empty={
            data.state === "partial" ? "No rows in the completed reads." : empty
          }
        />
      )}
    </section>
  );
}

function Directory({
  section,
  namespace,
  revision,
  refresh,
}: {
  section: DiagnosticView;
  namespace: string;
  revision: number;
  refresh: () => void;
}) {
  const { data, error, busy } = useData<
    OperationNodeList | OperationPodList | OperationEventList
  >(apiURL(section, section === "nodes" ? {} : { namespace }), revision);
  return (
    <>
      <PageActions>
        <Refresh busy={busy} refresh={refresh} />
      </PageActions>
      {!data && <FetchNotice error={error} busy={busy} />}
      {data && section === "nodes" && (
        <DirectoryTable
          data={data as OperationNodeList}
          title="Nodes"
          resource="Nodes"
          columns={nodeColumns}
          rowKey={(n) => n.uid}
          empty="No visible nodes."
          facets={[
            {
              key: "arch",
              label: "Architecture",
              all: "All architectures",
              value: (n) => n.architecture,
            },
          ]}
        />
      )}
      {data && section === "pods" && (
        <DirectoryTable
          data={data as OperationPodList}
          title="Pending pods"
          resource="Pending pods"
          columns={podColumns}
          rowKey={(p) => p.uid}
          empty="No pending pods in this scope."
          facets={[
            {
              key: "scheduling",
              label: "Scheduling state",
              all: "All states",
              value: (p) => p.scheduling,
            },
          ]}
        />
      )}
      {data && section === "events" && (
        <DirectoryTable
          data={data as OperationEventList}
          title="Events"
          resource="Events"
          columns={eventColumns}
          rowKey={(e) => e.uid}
          empty="No retained events in this scope."
          initialOrder="observed:desc"
          facets={[
            {
              key: "eventType",
              label: "Event type",
              all: "All event types",
              value: (e) => e.type,
            },
          ]}
          extra={(e) => [
            e.namespace,
            e.objectKind ?? "",
            ...e.codes.map((code) => codeLabels[code]).filter(Boolean),
          ]}
        />
      )}
    </>
  );
}

function Conditions({ conditions }: { conditions: OperationCondition[] }) {
  return (
    <Section title="Conditions">
      {conditions.length ? (
        <dl className="operation-diagnostic-pairs">
          {conditions.map((c) => (
            <div key={c.type}>
              <dt>{c.type}</dt>
              <dd>
                <Status value={c.status} />
                <small>
                  <When value={c.observedAt} />
                </small>
              </dd>
            </div>
          ))}
        </dl>
      ) : (
        <p className="operation-diagnostic-notice">No conditions reported.</p>
      )}
    </Section>
  );
}

function resourceName(name: string) {
  switch (name) {
    case "cpu":
      return "CPU";
    case "memory":
      return "Memory";
    case "ephemeral-storage":
      return "Ephemeral storage";
    case "pods":
      return "Pod slots";
    default:
      return name;
  }
}

function Capacity({
  rows,
  allocatable,
}: {
  rows: OperationCapacity[];
  allocatable?: boolean;
}) {
  if (!rows.length)
    return (
      <p className="operation-diagnostic-notice">
        No capacity values reported.
      </p>
    );
  return (
    <dl className="operation-diagnostic-pairs">
      {rows.map((r) => (
        <div key={r.name}>
          <dt>{resourceName(r.name)}</dt>
          <dd>
            <strong>{r.requested ?? "Unavailable"}</strong>
            {allocatable && (
              <small>
                {r.allocatable
                  ? `of ${r.allocatable} allocatable`
                  : "Allocatable unavailable"}
              </small>
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}

const evictionLabels: Record<OperationNodePod["evictionState"], string> = {
  blocked: "Budget blocks eviction",
  unknown: "Budget impact unknown",
  "budget-available": "Budget has allowance",
  "budget-exempt": "Unhealthy pod exception",
  "no-matching-budget": "No matching budget",
  overlap: "Overlapping budgets",
  daemon: "DaemonSet pod",
  mirror: "Static mirror pod",
  deleting: "Deletion in progress",
  terminal: "Terminal pod",
  pending: "Pending pod",
};

const riskLabels: Record<string, string> = {
  unmanaged: "No controller can be identified",
  "empty-dir": "emptyDir data is lost when the pod is removed",
  "host-path": "hostPath data is tied to this host",
  "ephemeral-volume": "Ephemeral volume follows the pod lifecycle",
  "storage-locality-unknown": "Check claim or CSI volume locality",
  "more-budgets": "More matching budgets were observed",
};

const impactColumns: Column<OperationNodePod>[] = [
  {
    key: "pod",
    label: "Pod",
    value: (r) => r.pod.name,
    render: ({ pod: p }) => (
      <a href={podLink(p.name, p.namespace, p.uid)}>{p.name}</a>
    ),
  },
  { key: "namespace", label: "Namespace", value: (r) => r.pod.namespace },
  {
    key: "impact",
    label: "Disruption budget",
    value: (r) => evictionLabels[r.evictionState],
    render: (r) => (
      <>
        <Status value={evictionLabels[r.evictionState]} />
        {!!r.budgets.length && (
          <details className="operation-diagnostic-budget">
            <summary>
              {r.budgets.length === 1
                ? r.budgets[0].name
                : `${r.budgets.length} matching budgets`}
            </summary>
            <ul>
              {r.budgets.map((b) => (
                <li key={b.uid}>
                  <strong>{b.name}</strong>
                  <small>
                    {b.state === "current"
                      ? `${b.disruptionsAllowed} disruptions allowed · ${b.currentHealthy}/${b.desiredHealthy} required healthy · ${b.expectedPods} expected`
                      : "Waiting for current budget status"}
                  </small>
                  <small>
                    {b.matchingNodePods} matching on this node ·{" "}
                    {b.unhealthyPolicy}
                  </small>
                </li>
              ))}
            </ul>
          </details>
        )}
      </>
    ),
  },
  {
    key: "risks",
    label: "Pod risks",
    value: (r) =>
      r.risks
        .map((risk) => riskLabels[risk])
        .filter(Boolean)
        .join(" · ") || "—",
  },
];

function EvictionImpact({ data }: { data: OperationNodeDetail }) {
  const view = useRows({
    name: "Pods on node",
    rows: data.pods,
    columns: impactColumns,
  });
  return (
    <Section title="Eviction impact">
      <p className="operation-diagnostic-notice">
        Allowance can change as other pods are disrupted. Counts show current
        budget status and matching pods visible on this node.
      </p>
      <ReadNotice resource="Node pods" state={data.podsState} />
      <ReadNotice resource="Disruption budgets" state={data.budgetsState} />
      {(data.podsState === "available" || data.podsState === "partial") && (
        <RowTable
          view={view}
          rowKey={(r) => r.pod.uid}
          empty={
            data.podsState === "partial"
              ? "No assigned pods in the completed reads."
              : "No active assigned pods in the visible scope."
          }
        />
      )}
    </Section>
  );
}

function NodeDetail({
  name,
  uid,
  revision,
  refresh,
  canMaintain,
}: {
  name: string;
  uid: string;
  revision: number;
  refresh: () => void;
  canMaintain: boolean;
}) {
  const { data, busy, error } = useData<OperationNodeDetail>(
    apiURL("nodes/" + namePart(name), { uid }),
    revision,
  );
  const query = new URLSearchParams(location.hash.split("?")[1]);
  if (data && query.get("maintenance") === "1") {
    query.delete("maintenance");
    return <Suspense fallback={<p role="status">Opening maintenance…</p>}>
      <Evacuation key={data.node.uid} detail={data} revision={revision} refresh={refresh}
        back={"#/diagnostics?" + query} />
    </Suspense>;
  }
  query.set("maintenance", "1");
  if (data) query.set("uid", data.node.uid);
  return (
    <>
      <PageActions>
        <Refresh busy={busy} refresh={refresh} />
        {data && <a href={"#/diagnostics?" + query}>Plan maintenance</a>}
        {data && canMaintain && (
          <NodeMaintenance key={data.node.uid} node={data.node} refresh={refresh} />
        )}
      </PageActions>
      {!data ? (
        <FetchNotice busy={busy} error={error} />
      ) : (
        <>
          <Section title="Node status">
            <p>
              <a
                href={observationLink("monitoring", {
                  node: data.node.name,
                  uid: data.node.uid,
                })}
              >
                Node resource history
              </a>
            </p>
            <div className="operation-diagnostic-pair-block">
              <Pair name="Architecture">
                <Badge value={data.node.architecture} />
              </Pair>
              <Pair name="Health">
                <Status value={data.node.ready} />
              </Pair>
              <Pair name="Scheduling">
                {data.node.unschedulable ? "Cordoned" : "Enabled"}
              </Pair>
              <Pair name="Taints">
                {data.taints.length
                  ? data.taints.map((t) => (
                      <small key={t.key + "/" + t.effect}>
                        {t.key}
                        {t.value ? "=" + t.value : ""} · {t.effect}
                      </small>
                    ))
                  : "No taints reported"}
              </Pair>
            </div>
          </Section>
          <Section title="Requested capacity">
            <p className="operation-diagnostic-notice">
              {data.podCoverage === "managed-namespaces"
                ? "Requests cover only visible managed namespaces. Allocatable values are for the whole node."
                : "Requests from active assigned pods compared with node allocatable resources."}
            </p>
            <ReadNotice resource="Node pods" state={data.podsState} />
            <Capacity rows={data.capacity} allocatable />
          </Section>
          <Conditions conditions={data.conditions} />
          <EvictionImpact data={data} />
        </>
      )}
    </>
  );
}

function Findings({ items }: { items: OperationFinding[] }) {
  return (
    <ul className="operation-diagnostic-findings">
      {items.map((f, i) => (
        <li key={f.code + i}>
          {f.state === "blocker" ? (
            <span className="status red">
              <i />
              Blocker
            </span>
          ) : (
            <Status value="Unverified" />
          )}
          <div>
            <strong>{f.message}</strong>
            <small>{f.nextStep}</small>
          </div>
        </li>
      ))}
    </ul>
  );
}

const candidateColumns: Column<OperationCandidate>[] = [
  {
    key: "node",
    label: "Node",
    value: (c) => c.node,
    render: (c) => <a href={nodeLink(c.node, c.uid)}>{c.node}</a>,
  },
  {
    key: "arch",
    label: "Architecture",
    value: (c) => c.architecture,
    render: (c) => <Badge value={c.architecture} />,
  },
  {
    key: "findings",
    label: "Checks",
    value: (c) => c.findings.map((f) => f.message).join(" "),
    render: (c) =>
      c.findings.length ? (
        <Findings items={c.findings} />
      ) : (
        "No blocker found in these checks"
      ),
  },
];

function NodeChecks({ data }: { data: OperationPodDetail }) {
  const view = useRows({
    name: "Node checks",
    rows: data.candidates,
    columns: candidateColumns,
  });
  const placement =
    !data.pod.node &&
    !["Deleting", "Succeeded", "Failed"].includes(data.pod.scheduling) &&
    !data.findings.some((f) => f.code === "custom-scheduler");
  return (
    <Section title="Current node checks">
      <p className="operation-diagnostic-notice">
        Checks use visible Kubernetes objects. Scheduler policy, other pods’
        affinity, and in-flight placements can change the outcome.
      </p>
      {!!data.findings.length && <Findings items={data.findings} />}
      {placement && (
        <>
          <ReadNotice resource="Nodes" state={data.nodesState} />
          {data.podCoverage === "managed-namespaces" ? (
            <p className="operation-diagnostic-notice">
              Cluster-wide assigned pod requests are outside this session’s
              scope. Capacity checks use the node’s allocatable values.
            </p>
          ) : (
            <ReadNotice
              resource="Assigned pod requests"
              state={data.capacityState}
            />
          )}
          {(data.nodesState === "available" ||
            data.nodesState === "partial") && (
            <RowTable
              view={view}
              rowKey={(c) => c.uid}
              empty={
                data.nodesState === "partial"
                  ? "No nodes in the completed reads."
                  : "No visible nodes to check."
              }
            />
          )}
        </>
      )}
    </Section>
  );
}

function PodEvents({ data }: { data: OperationPodDetail }) {
  const eventDetailColumns = eventColumns.filter((c) => c.key !== "resource");
  const view = useRows({
    name: "Recent pod events",
    rows: data.events,
    columns: eventDetailColumns,
    initialOrder: "observed:desc",
  });
  return (
    <Section title="Recent pod events">
      <ReadNotice resource="Pod events" state={data.eventsState} />
      {(data.eventsState === "available" || data.eventsState === "partial") && (
        <RowTable
          view={view}
          rowKey={(e) => e.uid}
          empty={
            data.eventsState === "partial"
              ? "No events in the completed reads."
              : "No retained events for this pod identity."
          }
        />
      )}
    </Section>
  );
}

function PodDetail({
  name,
  scope,
  uid,
  revision,
  refresh,
}: {
  name: string;
  scope: string;
  uid: string;
  revision: number;
  refresh: () => void;
}) {
  const { data, busy, error } = useData<OperationPodDetail>(
    apiURL("pods/" + namePart(name), { namespace: scope, uid }),
    revision,
  );
  return (
    <>
      <PageActions>
        <Refresh busy={busy} refresh={refresh} />
      </PageActions>
      {!data ? (
        <FetchNotice busy={busy} error={error} />
      ) : (
        <>
          <Section title="Pod status">
            <p>
              <a
                href={observationLink("logs", {
                  scope: data.pod.namespace,
                  pod: data.pod.name,
                  uid: data.pod.uid,
                })}
              >
                Search pod logs
              </a>{" "}
              ·{" "}
              <a
                href={observationLink("monitoring", {
                  scope: data.pod.namespace,
                  pod: data.pod.name,
                  uid: data.pod.uid,
                })}
              >
                Pod resource history
              </a>
            </p>
            <div className="operation-diagnostic-pair-block">
              <Pair name="Namespace">{data.pod.namespace}</Pair>
              <Pair name="Phase">
                <Status value={data.pod.phase} />
              </Pair>
              <Pair name="Scheduling">{data.pod.scheduling}</Pair>
              <Pair name="Node">
                {data.pod.node ? (
                  <a href={nodeLink(data.pod.node, "")}>{data.pod.node}</a>
                ) : (
                  "Unassigned"
                )}
              </Pair>
            </div>
          </Section>
          <PodEvents data={data} />
          <NodeChecks data={data} />
          <Section title="Pod resource requests">
            <Capacity rows={data.requests} />
          </Section>
          <Conditions conditions={data.conditions} />
        </>
      )}
    </>
  );
}

export function Diagnostics({
  namespace,
  revision,
  writable,
  nodeMaintenance,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
  nodeMaintenance?: boolean;
}) {
  const [updated, setUpdated] = useState(0);
  const refresh = () => setUpdated((v) => v + 1);
  const hash = location.hash;
  const { view, detail } = diagnosticRoute(hash);
  const props = { revision: revision + updated, refresh };
  return (
    <div className="operation-diagnostics">
      {detail?.view === "nodes" && new URLSearchParams(hash.split("?")[1]).get("maintenance") === "1" ? null : detail ? (
        <a className="operation-diagnostic-back" href={diagnosticBack(hash)}>
          Back to diagnostics directory
        </a>
      ) : (
        <nav
          className="operation-diagnostic-tabs"
          aria-label="Diagnostic views"
        >
          {(Object.keys(diagnosticViews) as DiagnosticView[]).map((entry) => (
            <a
              key={entry}
              href={diagnosticViewLink(hash, entry)}
              aria-current={view === entry ? "page" : undefined}
            >
              {diagnosticViews[entry]}
            </a>
          ))}
        </nav>
      )}
      {detail?.view === "nodes" ? (
        <NodeDetail
          {...props}
          name={detail.node}
          uid={detail.uid}
          canMaintain={writable && !!nodeMaintenance}
        />
      ) : detail?.view === "pods" ? (
        <PodDetail
          {...props}
          name={detail.pod}
          scope={detail.scope}
          uid={detail.uid}
        />
      ) : (
        <Directory
          key={view + "/" + namespace}
          {...props}
          section={view}
          namespace={namespace}
        />
      )}
    </div>
  );
}
