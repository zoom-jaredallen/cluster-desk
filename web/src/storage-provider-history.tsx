import { observeChart } from "./chart-appearance";
import { useEffect, useRef, useState } from "react";
import type { LonghornMetrics, LonghornMetricSeries } from "./api/generated";
import { displayCapacity } from "./model";
import { useData } from "./use-data";

const chartGroups = [
  {
    title: "Throughput",
    units: "bytes/s",
    read: "readThroughput",
    write: "writeThroughput",
  },
  { title: "IOPS", units: "ops/s", read: "readIops", write: "writeIops" },
  { title: "Latency", units: "ms", read: "readLatency", write: "writeLatency" },
] as const;

type Group = (typeof chartGroups)[number];
const colors = [
  "blue", "amber", "violet", "green", "rose", "olive",
  "indigo", "red", "lime", "plum", "teal", "muted",
].map((key) => "--chart-" + key);
const numeric = new Intl.NumberFormat(undefined, {
  maximumSignificantDigits: 4,
});
const clockTime = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
});

function format(value: number, units: Group["units"]) {
  if (units === "bytes/s") return displayCapacity(String(value)) + "/s";
  return numeric.format(units === "ms" ? value / 1e6 : value) + " " + units;
}

function plot(
  canvas: HTMLCanvasElement,
  series: LonghornMetricSeries[],
  start: number,
  end: number,
  step: number,
  group: Group,
  nodes: string[],
) {
  const context = canvas.getContext("2d");
  if (!context || !series.length || start > end) return;
  const width = canvas.clientWidth;
  const height = canvas.clientHeight;
  const pixelRatio = window.devicePixelRatio || 1;
  canvas.width = width * pixelRatio;
  canvas.height = height * pixelRatio;
  context.scale(pixelRatio, pixelRatio);
  const styles = getComputedStyle(canvas);
  context.font = "12px system-ui";
  const maximum = series.reduce(
    (max, trace) =>
      trace.samples.reduce(
        (highest, point) => Math.max(highest, point.value),
        max,
      ),
    0,
  );
  const ticks = maximum ? [0, maximum / 2, maximum] : [0];
  const left =
    Math.max(
      ...ticks.map(
        (value) => context.measureText(format(value, group.units)).width,
      ),
    ) + 8;
  const right = width - 12;
  const top = 13;
  const bottom = height - 22;
  if (right <= left || bottom <= top) return;
  const x = (time: number) =>
    start === end
      ? (left + right) / 2
      : left + ((time - start) / (end - start)) * (right - left);
  const y = (n: number) => bottom - (n / (maximum || 1)) * (bottom - top);

  context.fillStyle = styles.getPropertyValue("--muted");
  context.strokeStyle = styles.getPropertyValue("--line");
  context.textBaseline = "middle";
  for (const tick of ticks) {
    context.textAlign = "right";
    context.fillText(format(tick, group.units), left - 7, y(tick));
    context.beginPath();
    context.moveTo(left, y(tick));
    context.lineTo(right, y(tick));
    context.stroke();
  }
  context.textAlign = "left";
  context.fillText(clockTime.format(new Date(start)), left, bottom + 13);
  if (end > start) {
    context.textAlign = "right";
    context.fillText(clockTime.format(new Date(end)), right, bottom + 13);
  }
  context.lineWidth = 2;
  for (const trace of series) {
    const key = colors[nodes.indexOf(trace.node || "") % colors.length];
    const color = styles.getPropertyValue(key);
    context.strokeStyle = color;
    context.fillStyle = color;
    context.setLineDash(trace.metric === group.write ? [5, 3] : []);
    let previous: number | undefined;
    context.beginPath();
    for (const point of trace.samples) {
      const time = Date.parse(point.timestamp);
      if (previous === undefined || time - previous > step * 1.5) {
        context.moveTo(x(time), y(point.value));
      } else {
        context.lineTo(x(time), y(point.value));
      }
      previous = time;
    }
    context.stroke();
    trace.samples.forEach((point, index) => {
      const time = Date.parse(point.timestamp);
      const before = trace.samples[index - 1]?.timestamp;
      const after = trace.samples[index + 1]?.timestamp;
      if (
        (!before || time - Date.parse(before) > step * 1.5) &&
        (!after || Date.parse(after) - time > step * 1.5)
      ) {
        context.beginPath();
        context.arc(x(time), y(point.value), 2.5, 0, 2 * Math.PI);
        context.fill();
      }
    });
  }
}

function HistoryChart({
  group,
  history,
}: {
  group: Group;
  history: LonghornMetrics;
}) {
  const chart = useRef<HTMLCanvasElement>(null);
  const series = history.series.filter(
    (trace) => trace.metric === group.read || trace.metric === group.write,
  );
  const nodes = [...new Set(series.map((trace) => trace.node || ""))].sort();
  useEffect(() => {
    const canvas = chart.current;
    if (!canvas || !history.start || !history.end || !history.stepSeconds)
      return;
    const start = Date.parse(history.start);
    const end = Date.parse(history.end);
    if (!Number.isFinite(start) || !Number.isFinite(end)) return;
    const step = history.stepSeconds * 1000;
    function redraw() {
      if (canvas) plot(canvas, series, start, end, step, group, nodes);
    }
    return observeChart(canvas, redraw);
  }, [group, history, nodes, series]);
  const hasRead = series.some((trace) => trace.metric === group.read);
  const hasWrite = series.some((trace) => trace.metric === group.write);
  return (
    <figure className="longhorn-chart">
      <figcaption>
        {group.title} ({group.units})
      </figcaption>
      {series.length ? (
        <>
          <canvas ref={chart} aria-hidden="true" />
          <ul aria-label={group.title + " latest observations"}>
            {series.map((trace) => {
              const last = trace.samples.at(-1);
              if (!last) return null;
              const write = trace.metric === group.write;
              return (
                <li key={trace.metric + "/" + (trace.node || "")}>
                  <span
                    className={"longhorn-chart-key" + (write ? " write" : "")}
                    style={{
                      borderColor:
                        "var(" + colors[nodes.indexOf(trace.node || "") % colors.length] + ")",
                    }}
                    aria-hidden
                  />
                  {write ? "Write" : "Read"}
                  {trace.node ? " · " + trace.node : ""} ·{" "}
                  {format(last.value, group.units)}
                  {" at "}
                  <time dateTime={last.timestamp}>
                    {clockTime.format(new Date(last.timestamp))}
                  </time>
                </li>
              );
            })}
            {!hasRead && <li>Read · No samples</li>}
            {!hasWrite && <li>Write · No samples</li>}
          </ul>
        </>
      ) : (
        <p>No samples in this window.</p>
      )}
    </figure>
  );
}

const messages = {
  disabled: "I/O history is unavailable because Prometheus is unconfigured.",
  unavailable: "Prometheus history could not be read. Refresh to retry.",
  noSamples: "No I/O samples in this window.",
  unbound: "No current Longhorn claim binding is available for I/O history.",
  partial: "Some I/O series could not be read.",
  available: "",
} satisfies Record<LonghornMetrics["state"], string>;

export function LonghornHistory({
  path,
  namespace,
  uid,
  revision,
}: {
  path: string;
  namespace: string;
  uid: string;
  revision: number;
}) {
  const [window, select] = useState("1h");
  const [refresh, bump] = useState(0);
  const range = useRef<HTMLSelectElement>(null);
  useEffect(() => range.current?.focus({ preventScroll: true }), []);
  const query = new URLSearchParams({ uid, window });
  if (namespace) query.set("namespace", namespace);
  const result = useData<LonghornMetrics>(
    path + "/metrics?" + query,
    revision + refresh,
  );
  const history = result.data;
  const message =
    result.error ||
    (history ? messages[history.state] : "Loading I/O history…");
  return (
    <div aria-busy={result.busy}>
      <div className="longhorn-history-actions">
        <label>
          Time range
          <select
            ref={range}
            value={window}
            onChange={(event) => select(event.currentTarget.value)}
          >
            <option value="1h">Last hour</option>
            <option value="6h">Last 6 hours</option>
            <option value="24h">Last 24 hours</option>
          </select>
        </label>
        <button
          type="button"
          aria-disabled={result.busy}
          onClick={() => {
            if (!result.busy) bump((n) => n + 1);
          }}
        >
          Refresh history
        </button>
      </div>
      {message && <p role={result.error ? "alert" : "status"}>{message}</p>}
      {(history?.state === "available" || history?.state === "partial") && (
        <>
          <p>
            Charts show samples from each node. Gaps indicate missing samples.
          </p>
          <div className="longhorn-charts">
            {chartGroups.map((group) => (
              <HistoryChart key={group.title} group={group} history={history} />
            ))}
          </div>
        </>
      )}
    </div>
  );
}
