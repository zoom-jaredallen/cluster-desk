import { observeChart } from "./chart-appearance";
import { RefreshCw } from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { memo, useEffect, useId, useMemo, useRef, useState } from "react";
import type {
  ResourceHistory as HistoryReport,
  ResourceHistorySeries,
} from "./api/generated";
import { PageActions } from "./components";
import { useData } from "./use-data";
import "./resource-history.css";

const windowChoices = [
  ["1h", "Last hour"],
  ["6h", "Last 6 hours"],
  ["24h", "Last 24 hours"],
  ["7d", "Last 7 days"],
] as const;

const historyState = {
  available: "",
  partial: "Some historical readings are missing or unavailable.",
  disabled: "Prometheus history is not configured.",
  denied: "Prometheus history requires local access or unrestricted managed administration.",
  unavailable: "Prometheus history could not be read. Refresh to try again.",
  noSamples: "No historical samples are available for this time range.",
  unattributed: "The resource creation time is unknown. Historical samples cannot be attributed to this resource.",
} satisfies Record<HistoryReport["state"], string>;

const historyScope = {
  pod: "Pod samples match the current UID.",
  node: "Node samples match the node name and are limited to the current object's lifetime.",
  namespace: "Namespace totals include workloads as they existed in this window.",
  cluster: "Cluster totals cover the hosts reporting at each interval.",
} satisfies Record<HistoryReport["scope"], string>;

const currentState = {
  available: "",
  partial: "Current readings cover only part of this scope.",
  empty: "Metrics Server returned no current readings.",
  missing: "Metrics Server did not return a reading for this scope. Its API or the selected reading may be absent.",
  denied: "Kubernetes denied access to current metrics.",
  stale: "Metrics Server readings are more than two minutes old.",
  unavailable: "Current readings could not be verified.",
} satisfies Record<HistoryReport["currentState"], string>;

const axisTime = new Intl.DateTimeFormat(undefined, {
  month: "short",
  day: "numeric",
  hour: "numeric",
  minute: "2-digit",
});
const sampleTime = new Intl.DateTimeFormat(undefined, {
  year: "numeric",
  month: "short",
  day: "numeric",
  hour: "numeric",
  minute: "2-digit",
  second: "2-digit",
  timeZoneName: "short",
});
const number = new Intl.NumberFormat(undefined, { maximumSignificantDigits: 4 });
const byteUnits = ["B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"];

function format(value: number | undefined, unit: ResourceHistorySeries["unit"]) {
  if (value === undefined) return "Unavailable";
  if (unit === "cores") return number.format(value) + " cores";
  const exponent = Math.min(
    byteUnits.length - 1,
    Math.max(0, Math.floor(Math.log2(value || 1) / 10)),
  );
  return number.format(value / 1024 ** exponent) + " " + byteUnits[exponent];
}

function sampleAge(timestamp: string, generatedAt: string) {
  const seconds = Math.max(
    0,
    Math.floor((Date.parse(generatedAt) - Date.parse(timestamp)) / 1000),
  );
  if (seconds < 60) return seconds + " sec old";
  if (seconds < 3600) return Math.floor(seconds / 60) + " min old";
  if (seconds < 86400) return Math.floor(seconds / 3600) + " hr old";
  return Math.floor(seconds / 86400) + " days old";
}

function scopedPage(
  page: string,
  globalNamespace: string,
  values: Record<string, string> = {},
) {
  const params = new URLSearchParams(values);
  if (globalNamespace) params.set("namespace", globalNamespace);
  return "#/" + page + (params.size ? "?" + params : "");
}

function chartTitle(report: HistoryReport, metric: ResourceHistorySeries["metric"]) {
  if (metric === "cpu") return "CPU usage";
  if (metric === "memory")
    return ["node", "cluster"].includes(report.scope)
      ? "Host memory used"
      : "Memory working set";
  return report.scope === "namespace" ? "PVC storage used" : "Root filesystem used";
}

function chartGrid(report: HistoryReport, trace: ResourceHistorySeries) {
  const start = Date.parse(report.start);
  const end = Date.parse(report.end);
  const step = report.stepSeconds * 1000;
  const length = (end - start) / step + 1;
  if (!Number.isInteger(length) || length < 1 || length > 361) return [];
  const byTime = new Map(trace.samples.map((s) => [Date.parse(s.timestamp), s.value]));
  return Array.from({ length }, (_, index) => {
    const at = start + index * step;
    return { at, value: byTime.get(at) };
  });
}

type Grid = ReturnType<typeof chartGrid>;

function Timeline({ report }: { report: HistoryReport }) {
  const plots = useMemo(() => report.series.map((trace) => ({
    trace,
    points: chartGrid(report, trace),
  })), [report]);
  const [selected, select] = useState<number>();
  const last = (plots[0]?.points.length ?? 0) - 1;
  const index = Math.min(selected ?? last, last);
  const active = last > 0 && plots.some(({trace}) => trace.samples.length);
  const time = active ? sampleTime.format(plots[0].points[index].at) : "";
  const readings = plots.map(({trace, points}) => {
    const value = points[index]?.value;
    return [chartTitle(report, trace.metric), value === undefined ? "No sample" : format(value, trace.unit)];
  });
  return (
    <>
      <div className="history-plot-grid">
        {plots.map(({ trace, points }) => (
          <Chart key={trace.metric} report={report} trace={trace} points={points} index={index} select={select} />
        ))}
      </div>
      {active && (
        <div className="history-time">
          <label htmlFor="sample-time">Sample time</label>
          <span>{time}</span>
          <input
            type="range"
            id="sample-time"
            min={0}
            max={last}
            value={index}
            aria-valuetext={[time, ...readings.map((pair) => pair.join(" "))].join(", ")}
            onChange={(event) => select(event.currentTarget.valueAsNumber)}
          />
          <dl>
            {readings.map(([title, reading]) => (
              <div key={title}><dt>{title}</dt><dd>{reading}</dd></div>
            ))}
          </dl>
        </div>
      )}
    </>
  );
}

function Chart({
  report, trace, points, index, select,
}: {
  report: HistoryReport;
  trace: ResourceHistorySeries;
  points: Grid;
  index: number;
  select: (index: number) => void;
}) {
  const chart = useRef<HTMLCanvasElement>(null);

  const id = useId();
  const title = chartTitle(report, trace.metric);
  const latest = trace.samples.at(-1);

  const gaps = points.length - trace.samples.length;
  const peak = useMemo(() => Math.max(...trace.samples.map((sample) => sample.value)), [trace]);
  useEffect(() => {
    const canvas = chart.current;
    if (!canvas || !latest || points.length < 2) return;
    return observeChart(canvas, () => {
      const context = canvas.getContext("2d");
      const { width, height } = canvas.getBoundingClientRect();
      if (!context || width < 120 || height < 100) return;
      const ratio = Math.min(2, window.devicePixelRatio || 1);
      canvas.width = Math.round(width * ratio);
      canvas.height = Math.round(height * ratio);
      context.scale(ratio, ratio);
      const styles = getComputedStyle(canvas);
      context.font = "12px " + styles.fontFamily;
      context.textBaseline = "middle";

      const maximum = peak || 1;
      const ticks = [0, maximum / 2, maximum];
      const left = Math.max(...ticks.map((n) => context.measureText(format(n, trace.unit)).width)) + 8;
      canvas.parentElement?.style.setProperty("--plot-start", left + "px");
      const right = width - 6;
      const top = 12;
      const bottom = height - 21;
      const x = (index: number) => left + (index / (points.length - 1)) * (right - left);
      const y = (value: number) => bottom - (value / maximum) * (bottom - top);

      context.fillStyle = styles.getPropertyValue("--muted");
      context.strokeStyle = styles.getPropertyValue("--line");
      context.textAlign = "right";
      for (const tick of ticks) {
        context.fillText(format(tick, trace.unit), left - 6, y(tick));
        context.beginPath();
        context.moveTo(left, y(tick));
        context.lineTo(right, y(tick));
        context.stroke();
      }
      context.textAlign = "left";
      context.fillText(axisTime.format(points[0].at), left, bottom + 13);
      const lastLabel = axisTime.format(points.at(-1)?.at);
      if (right - left >= context.measureText(lastLabel).width + context.measureText(axisTime.format(points[0].at)).width + 8) {
        context.textAlign = "right";
        context.fillText(lastLabel, right, bottom + 13);
      }

      const color = styles.getPropertyValue("--accent");
      context.fillStyle = color;
      context.strokeStyle = color;
      context.lineWidth = 2;
      context.beginPath();
      points.forEach(({ value }, i) => {
        if (value === undefined) return;
        if (points[i - 1]?.value === undefined) {
          context.moveTo(x(i), y(value));
        } else {
          context.lineTo(x(i), y(value));
        }
      });
      context.stroke();
      points.forEach(({ value }, i) => {
        if (value === undefined || points[i - 1]?.value !== undefined ||
            points[i + 1]?.value !== undefined) return;
        context.beginPath();
        context.arc(x(i), y(value), 2.5, 0, 2 * Math.PI);
        context.fill();
      });
    });
  }, [latest, points, trace, peak]);
  return (
    <figure className="history-chart" aria-labelledby={id}>
      <figcaption id={id}>{title}</figcaption>
      {latest ? (
        <>
          <p className="history-latest">
            Latest <strong>{format(latest.value, trace.unit)}</strong>{" "}
            <time dateTime={latest.timestamp} title={sampleTime.format(new Date(latest.timestamp))}>
              {sampleAge(latest.timestamp, report.generatedAt)}
            </time> at the last read
          </p>
          <div className="history-plot">
            <canvas ref={chart} aria-hidden="true" />
            {points.length > 1 && (
              <div
                className="history-overlay"
                aria-hidden="true"
                onClick={(event) => {
                  const box = event.currentTarget.getBoundingClientRect();
                  const fraction = Math.max(0, Math.min(1, (event.clientX - box.left) / box.width));
                  select(Math.round(fraction * (points.length - 1)));
                }}
              >
                <i style={{ left: 100 * index / (points.length - 1) + "%" }} />
              </div>
            )}
          </div>
          <div className="history-peak">Peak {format(peak, trace.unit)}</div>
          <Samples title={title} trace={trace} points={points} />
          {gaps > 0 && <p className="history-caption">{gaps} of {points.length} intervals have no sample.</p>}
          {trace.state === "partial" && <p className="history-caption">Prometheus reported an incomplete result.</p>}
        </>
      ) : (
        <p className="history-caption">
          {trace.state === "unavailable" ? "Readings could not be retrieved." : "No samples in this range."}
        </p>
      )}
    </figure>
  );
}

const Samples = memo(function Samples({title, trace, points}: {
  title: string;
  trace: ResourceHistorySeries;
  points: Grid;
}) {
  const [samplesOpen, setSamplesOpen] = useState(false);
  return (
    <details className="history-sample-table" onToggle={(event) => setSamplesOpen(event.currentTarget.open)}>
      <summary>View {title.toLowerCase()} samples</summary>
      {samplesOpen && <div className="table-wrap">
        <table aria-label={title + " samples"}>
          <thead>
            <tr><th scope="col">Time</th><th scope="col">Reading</th></tr>
          </thead>
          <tbody>
            {points.map(({ at, value }) => (
              <tr key={at}>
                <td><time dateTime={new Date(at).toISOString()}>{sampleTime.format(at)}</time></td>
                <td>{value === undefined ? "No sample" : format(value, trace.unit)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>}
    </details>
  );
});

function Capacity({ report, subject }: { report: HistoryReport; subject: string }) {
  const { current, capacity } = report;
  const pod = report.scope === "pod";
  const allocatable = report.scope === "cluster" || report.scope === "node";
  const note = currentState[report.currentState];
  const rows = [
    ["CPU", current?.cpu, capacity?.cpu, capacity?.cpuRequest, capacity?.cpuLimit, "cores"],
    ["Memory", current?.memory, capacity?.memory, capacity?.memoryRequest, capacity?.memoryLimit, "bytes"],
  ] as const;
  return (
    <section className="panel history-capacity" aria-label={subject + " capacity"}>
      <div className="panel-head"><h2>Current readings and capacity</h2></div>
      {note && <p className="history-note" role="status">{note}</p>}
      {current && (
        <p className="history-note">
          Metrics Server ·{" "}
          <time dateTime={current.timestamp} title={sampleTime.format(new Date(current.timestamp))}>
            {sampleAge(current.timestamp, report.generatedAt)}
          </time> at the last read
          {report.scope === "cluster" || report.scope === "namespace" ? " (oldest reading)" : ""}
        </p>
      )}
      <div className="history-capacity-grid">
        {rows.map(([label, usage, cap, request, limit, unit]) => (
          <dl key={label}>
            <dt>{label} usage</dt>
            <dd>{format(usage, unit)}</dd>
            {allocatable && <><dt>{label} allocatable</dt><dd>{format(cap, unit)}</dd></>}
            {pod && <>
              <dt>{label} request</dt><dd>{format(request, unit)}</dd>
              <dt>{label} limit</dt><dd>{format(limit, unit)}</dd>
            </>}
          </dl>
        ))}
        {allocatable && (
          <dl>
            <dt>Ephemeral storage allocatable</dt>
            <dd>{format(capacity?.ephemeralStorage, "bytes")}</dd>
          </dl>
        )}
      </div>
      {allocatable && (
        <p className="history-note">
          Host usage includes system processes. Allocatable resources are available to pods.
        </p>
      )}
      {pod && (
        <p className="history-note">
          Compare CPU with the request and peak memory with the limit.
        </p>
      )}
      {report.scope === "namespace" && (
        <p className="history-note">
          CPU and memory add the pod readings returned by Metrics Server.
          Check namespace quotas for configured ceilings.
        </p>
      )}
    </section>
  );
}

function errorMessage(status: number | undefined, pod: string, scope: string, uid: string) {
  if (pod && (!scope || !uid)) return "Open the pod from its inventory to select its namespace and current identity.";
  if (status === 400) return "The history target is invalid. Reopen it from the inventory.";
  if (status === 403)
    return "This target is outside your Kubernetes scope. Select a namespace or open a resource you can read.";
  if (status === 404) return "Kubernetes could not find the selected resource.";
  if (status === 409) return "The resource identity changed. Reopen it from the inventory.";
  return "Resource history could not be read. Refresh to try again.";
}

export function ResourceHistory({
  namespace,
  revision,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
}) {
  const [range, setRange] = useState<HistoryReport["window"]>("1h");
  const [refresh, setRefresh] = useState(0);
  const hash = window.location.hash;
  const route = new URLSearchParams(hash.split("?")[1]);
  const node = route.get("node") ?? "";
  const pod = route.get("pod") ?? "";
  const uid = route.get("uid") ?? "";
  const scope = pod ? (route.get("scope") ?? "") : node ? "" : namespace;
  const subject = pod || node || namespace || "Cluster";

  const params = new URLSearchParams({ window: range });
  if (scope) params.set("namespace", scope);
  if (node) params.set("node", node);
  if (pod) params.set("pod", pod);
  if (uid) params.set("uid", uid);
  const missingIdentity = !!pod && (!scope || !uid);
  const result = useData<HistoryReport>(
    missingIdentity ? "" : "/api/v1/operations/resource-history?" + params,
    revision + refresh,
  );
  const report = result.data;
  const step = report?.stepSeconds ?? 0;
  const resolution = step < 60 ? step + " seconds" : step / 60 + " minutes";
  const dashboard = scopedPage("dashboard", namespace);
  const diagnostics = scopedPage(
    "diagnostics",
    namespace,
    pod && scope && uid ? { scope, pod, uid } : node ? { node, uid } : {},
  );

  return (
    <div className="resource-history" aria-busy={result.busy}>
      <PageActions>
        <IconButton
          name="Refresh history"
          icon={<RefreshCw />}
          description={missingIdentity ? "Reopen the pod from its inventory." : result.busy ? "Reading…" : ""}
          disabled={result.busy || missingIdentity}
          onClick={() => setRefresh((n) => n + 1)}
        />
      </PageActions>
      <section className="panel history-series" aria-label={subject + " history"}>
        <div className="panel-head history-heading">
          <h2>{pod ? "Pod history" : node ? "Node history" : scope ? "Namespace history" : "Cluster history"}{scope && <span> · {scope}</span>}</h2>
          <label>
            Time range{" "}
            <select value={range} onChange={(event) => setRange(event.currentTarget.value as HistoryReport["window"])}>
              {windowChoices.map(([key, label]) => <option key={key} value={key}>{label}</option>)}
            </select>
          </label>
        </div>
        {(result.error || missingIdentity) && (
          <p className="history-note" role="alert">{errorMessage(result.status, pod, scope, uid)}</p>
        )}
        {result.busy && !report && <p className="history-note" role="status">Reading resource history…</p>}
        {report && (
          <>
            {historyState[report.state] && <p className="history-note" role="status">{historyState[report.state]}</p>}
            {report.series.length > 0 && (
              <Timeline key={[report.scope, report.uid, subject, report.window, report.start].join("/")} report={report} />
            )}
            {report.series.some((series) => series.samples.length > 0) && (
              <p className="history-note">
                Prometheus · {resolution} per interval. {historyScope[report.scope]}
              </p>
            )}
          </>
        )}
      </section>
      {report && <Capacity report={report} subject={subject} />}
      <nav className="history-related" aria-label="Related views">
        <a href={dashboard}>Dashboard session history</a>
        <a href={diagnostics}>{pod ? "Pod diagnostics" : node ? "Node diagnostics" : "Browse nodes"}</a>
        {!pod && !node && <a href={scopedPage("workloads", namespace)}>Browse workloads</a>}
        {scope && !pod && <a href={scopedPage("limits", namespace)}>Namespace quotas</a>}
        {((scope && !pod) || node) && <a href={scopedPage("storage", namespace)}>Storage overview</a>}
        {pod && scope && uid && <a href={scopedPage("logs", namespace, { scope, pod, uid })}>Pod logs</a>}
      </nav>
    </div>
  );
}
