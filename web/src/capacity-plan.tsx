import { RefreshCw } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";
import type {
  CapacityNode,
  CapacityReport,
  CapacityTarget,
} from "./api/generated";
import { capacityDraft, capacitySummary, type DraftFields } from "./capacity-draft";
import { Badge, Drawer, PageActions } from "./components";
import { observationLink } from "./diagnostics-navigation";
import { ExchangeUnavailable, requestJSON } from "./json-request";
import { RowTable, useRows, type Column } from "./resource-table";
import { useData } from "./use-data";
import "./capacity-plan.css";

type Props = {
  namespace: string;
  kind?: string;
  name?: string;
  uid?: string;
  replicas?: number;
  surge?: number;
  rollout?: boolean;
  architecture?: string;
  cpu?: string;
  memory?: string;
  preview?: boolean;
};

function Amounts({ values }: { values?: Record<string, string> }) {
  if (!values || Object.keys(values).length === 0) return <>Unknown</>;
  return (
    <>
      {values.cpu ?? "?"} CPU · {values.memory ?? "?"} memory
      {values.pods !== undefined && <small>{values.pods} pod slots</small>}
    </>
  );
}

function Contributors({ node, close }: { node: CapacityNode; close: () => void }) {
  return (
    <Drawer title={node.name} onClose={close}>
      <h3>Top contributors</h3>
      <p>Up to three direct pod controllers or individual pods, ordered by requested CPU and memory.</p>
      {!node.contributors.length && <p>No contributors in the visible inventory.</p>}
      {node.contributors.map((owner, index) => (
        <div className="capacity-owner" key={index}>
          <strong>{owner.kind} · {owner.namespace}/{owner.name}</strong>
          <div><Amounts values={owner.requests} /></div>
        </div>
      ))}
      {node.findings.map((f, index) => (
        <p key={index}>{f.message} {f.nextStep}</p>
      ))}
      <p><a href={observationLink("monitoring", { node: node.name, uid: node.uid })}>
        Node resource history
      </a></p>
    </Drawer>
  );
}

function NodeTable({ report, architecture }: { report: CapacityReport; architecture: string }) {
  const [selected, setSelected] = useState("");
  const preview = report.outcome !== "snapshot";
  const rows = report.nodes.filter((n) => !architecture || n.architecture === architecture);
  const current = rows.find((n) => n.uid === selected);
  const columns: Column<CapacityNode>[] = [{
    key: "node", label: "Node", value: (n) => n.name,
    render: (n) => (
      <>
        <button className="text" onClick={() => setSelected(n.uid)}
          aria-label={`Contributors on ${n.name}`}>{n.name}</button>
        <small>{n.architecture} · {n.ready}</small>
      </>
    ),
  }];
  if (preview) columns.push({
    key: "result", label: "Placement checks",
    value: (n) => n.findings.map((f) => f.message).join(" "),
    render: (n) => (
      <>
        {n.placed > 0 && <strong>{n.placed} tentatively placed</strong>}
        {n.findings.map((finding, index) => <div key={index}>{finding.message}</div>)}
        {!n.placed && !n.findings.length && (report.outcome === "unknown" ? "Unverified" : "No node blocker found")}
      </>
    ),
  });
  for (const [key, label] of [
    ["allocatable", "Allocatable"], ["requested", "Requested"],
    ["remaining", preview ? "After placement" : "Remaining"],
  ] as const) {
    columns.push({
      key, label, value: (n) => Object.values(n[key] ?? {}).join(" "),
      render: (n) => <Amounts values={n[key]} />,
    });
  }
  if (report.metricsState !== "disabled") columns.push({
    key: "usage", label: "Measured usage", value: (n) => n.usage?.cpu,
    render: ({ usage }) => usage?.cpu !== undefined && usage.memory !== undefined
      ? <>{Math.round(usage.cpu * 1000)}m CPU · {Math.round(usage.memory / 1048576)} MiB
        <small>{new Date(usage.timestamp).toLocaleTimeString()}</small></>
      : "Unavailable",
  });
  const view = useRows({ name: "Capacity by node", rows, columns, share: true, queryPrefix: "capacity" });
  return (
    <section className="panel" aria-label="Capacity by node">
      <RowTable view={view} rowKey={(n) => n.uid}
        empty="No matching nodes in this part of the inventory." />
      {current && <Contributors node={current} close={() => setSelected("")} />}
    </section>
  );
}

function Evidence({ report }: { report: CapacityReport }) {
  const incomplete = report.coverage !== "cluster" || report.podsState !== "available";
  const warnings = [
    ["Nodes", report.nodesState], ["Pods", report.podsState],
    ["Metrics", report.metricsState], ["Volume topology", report.volumeState],
    ["Quota", report.quotaState], ["Namespace defaults", report.defaultsState],
  ].filter(([, state]) => !["available", "unchecked", "disabled"].includes(state));
  return (
    <>
      {incomplete && <p className="capacity-warning">
        Only visible pod requests are counted. Remaining capacity requires a complete cluster-wide pod list.
      </p>}
      {warnings.length > 0 && <p className="capacity-warning">
        {warnings.map(([source, state]) => source + " " + state).join(" · ")}
      </p>}
      {report.findings.map((f, index) => <p key={index} className="capacity-warning">
        {f.message} {f.nextStep}
      </p>)}
    </>
  );
}

function CapacityResults({ report }: { report: CapacityReport }) {
  const [filter, setFilter] = useState("");
  const preview = report.outcome !== "snapshot";
  return (
    <>
      <section className="panel capacity-summary" aria-label="Architecture totals">
        <h2 aria-live="polite">{capacitySummary(report)}</h2>
        {preview && <>
          <p>Current target {report.current} · Additional pods at peak {report.additional} ·
            Tentative placements {report.placed}</p>
          <p>Each additional pod requests {report.requests?.cpu ?? "?"} CPU and {report.requests?.memory ?? "?"} memory.
            The scheduler may place pods differently. No capacity is reserved.</p>
        </>}
        <Evidence report={report} />
        <div className="capacity-architectures">
          {report.architectures.map((row) => (
            <button key={row.architecture} aria-pressed={row.architecture === filter}
              aria-label={`Filter nodes by ${row.architecture}`}
              onClick={() => setFilter(filter === row.architecture ? "" : row.architecture)}>
              <span><Badge value={row.architecture} /> {row.nodes} {row.nodes === 1 ? "node" : "nodes"}</span>
              <span>Allocatable <Amounts values={row.allocatable} /></span>
              <span>Requested <Amounts values={row.requested} /></span>
              <span>{preview ? "After placement" : "Remaining"} <Amounts values={row.remaining} /></span>
            </button>
          ))}
        </div>
        <small>Observed {new Date(report.observedAt).toLocaleString()}. Select a node to inspect contributors.</small>
      </section>
      <NodeTable report={report} architecture={filter} />
    </>
  );
}

function Workspace(props: Props) {
  const { namespace, name, uid, kind } = props;
  const target: CapacityTarget | undefined = name && uid &&
    (kind === "Deployment" || kind === "StatefulSet" || kind === "ReplicaSet")
    ? { name, uid, kind } : undefined;
  const invalid = !!(name || kind || uid) && !target;
  const [open, setOpen] = useState(!!(props.preview || name || invalid));
  const [metrics, setMetrics] = useState(false);
  const [revision, setRevision] = useState(0);
  const [pages, setPages] = useState<string[]>([]);
  const [preview, setPreview] = useState<CapacityReport>();
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const query = new URLSearchParams();
  if (metrics) query.set("metrics", "true");
  if (pages.length) query.set("continue", pages[pages.length - 1]);
  const inventory = useData<CapacityReport>(
    "/api/v1/operations/capacity" + (query.size ? "?" + query : ""), revision, namespace, 20000,
  );
  function reset() {
    request.current?.abort();
    setPending(false);
    setPreview(undefined);
    setError("");
  }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    reset();
    const controller = new AbortController();
    request.current = controller;
    const fields = Object.fromEntries(new FormData(event.currentTarget)) as DraftFields;
    try {
      const body = capacityDraft(fields, target);
      if (props.rollout && target?.kind === "Deployment" && body.surge === undefined) body.rollout = true;
      if (metrics) body.metrics = true;
      setPending(true);
      const report = await requestJSON<CapacityReport>(
        "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/operations/capacity/preview",
        { method: "POST", body, signal: controller.signal, timeoutMs: 20000,
          failure: (_, message) => new Error(message || "Could not estimate placement. Check the namespace and workload.") },
      );
      if (!controller.signal.aborted) setPreview(report);
    } catch (e) {
      if (!controller.signal.aborted)
        setError(e instanceof Error && !(e instanceof ExchangeUnavailable)
          ? e.message : "The estimate was unavailable. Retry the preview.");
    } finally {
      if (!controller.signal.aborted) setPending(false);
    }
  }
  const report = preview ?? inventory.data;
  return (
    <div className="capacity-plan">
      <PageActions>
        <button type="button" disabled={inventory.busy} onClick={() => {
          reset(); setPages([]); setRevision((n) => n + 1);
        }}><RefreshCw size={15} aria-hidden /> Refresh</button>
      </PageActions>
      <div className="capacity-tools">
        <button type="button" className={open ? "" : "primary"} aria-expanded={open}
          onClick={() => { reset(); setOpen(!open); }}>
          {open ? "Close preview" : "Preview change"}
        </button>
        <label><input type="checkbox" checked={metrics} onChange={(event) => {
          reset(); setPages([]); setMetrics(event.target.checked);
        }} /> Show measured usage</label>
      </div>
      {open && <form className="panel capacity-form" onSubmit={submit} onChange={reset}>
        <h2>{target ? target.kind + " · " + target.name : "New workload"}{namespace && " in " + namespace}</h2>
        {target && <p>Leave requests and replicas blank to use the live template and target. Surge adds pods while old replicas remain.</p>}
        {props.rollout && <p>Leave surge blank to use the Deployment’s live rollout strategy.</p>}
        <div className="capacity-fields">
          <label>Architecture
            <select name="architecture" defaultValue={props.architecture ?? ""}>
              <option value="">{target ? "Use template" : "Any architecture"}</option>
              <option value="amd64">AMD64</option><option value="arm64">ARM64</option>
            </select>
          </label>
          <label>Replicas<input name="replicas" type="number" min="0" max="1000" required={!target}
            defaultValue={props.replicas ?? (target ? "" : 1)} placeholder="Current target" /></label>
          <label>Surge<input name="surge" type="number" min="0" max="1000" defaultValue={props.surge ?? (props.rollout ? "" : 0)} placeholder={props.rollout ? "Live strategy" : undefined} /></label>
          <label>CPU request<input name="cpu" placeholder={target ? "Use template" : "250m"}
            required={!target} defaultValue={props.cpu} /></label>
          <label>Memory request<input name="memory" placeholder={target ? "Use template" : "256Mi"}
            required={!target} defaultValue={props.memory} /></label>
          <label>Required selectors<input name="selectors" placeholder="pool=apps, zone=east" /></label>
          <label>Tolerations<input name="tolerations" placeholder="pool=apps:NoSchedule" /></label>
          <label>Claims<input name="claims" placeholder="data, logs" /></label>
        </div>
        <p>Enter requests per pod. Separate selectors, tolerations and claim names with commas.</p>
        {!namespace && <p className="capacity-warning">Select a namespace to check placement and quotas.</p>}
        {invalid && <p role="alert">Choose a current Deployment, ReplicaSet or StatefulSet from Workloads.</p>}
        {error && <p role="alert">{error}</p>}
        <button className="primary" disabled={pending || !namespace || invalid}>
          {pending ? "Estimating…" : "Estimate placement"}
        </button>
      </form>}
      {!preview && inventory.error && <p role="alert">{inventory.error}</p>}
      {!report && inventory.busy && <p role="status">Reading capacity…</p>}
      {report && <CapacityResults report={report} key={report.observedAt} />}
      {!preview && (pages.length > 0 || inventory.data?.next) && (
        <div className="capacity-tools">
          <button disabled={!pages.length || inventory.busy}
            onClick={() => setPages(pages.slice(0, -1))}>Previous nodes</button>
          <button disabled={!inventory.data?.next || inventory.busy}
            onClick={() => setPages([...pages, inventory.data!.next!])}>Next nodes</button>
        </div>
      )}
    </div>
  );
}

export function CapacityPlan(props: Props) {
  return <Workspace key={JSON.stringify(props)} {...props} />;
}
