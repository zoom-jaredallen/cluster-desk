import { useEffect, useEffectEvent, useState, useId } from "react";
import { Activity } from "lucide-react";
import { record, series, windowed, type Sample } from "./history";
import "./history.css";

// No background sampler. Record only successful, authorized responses for the active scope.
export function useHistory(
  scope: string,
  at: number,
  values: Sample["values"],
) {
  const [history, setHistory] = useState<{ scope: string; rows: Sample[] }>({
    scope,
    rows: [],
  });
  // A render alone is not a new sample. Snapshot the readings only for
  // the response timestamp, preserving unsampled entries.
  const readings = useEffectEvent(() => values);
  useEffect(() => {
    const sample = readings();
    setHistory((old) => {
      const base = scope === old.scope ? old.rows : [];
      const rows = scope ? record(base, at, sample) : [];
      return old.scope === scope && old.rows === rows ? old : { scope, rows };
    });
  }, [scope, at]);
  return history.scope === scope ? history.rows : [];
}
const clock = (at: number) =>
  new Date(at).toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
const number = new Intl.NumberFormat(undefined, { maximumFractionDigits: 3 });
type Metric = [string, string];
export function History({
  rows,
  metrics,
  compact = false,
}: {
  rows: Sample[];
  metrics: Metric[];
  compact?: boolean;
}) {
  const [minutes, setMinutes] = useState(15);
  const [cursor, setCursor] = useState<number | null>(null);
  const id = useId();
  const samples = windowed(rows, minutes);
  const end = samples.at(-1)?.at ?? 0,
    start = end - minutes * 60000;
  const selected =
    cursor == null
      ? samples.length - 1
      : samples.findIndex((p) => p.at === cursor);
  const index = selected < 0 ? samples.length - 1 : selected;
  const current = samples[index];
  const x = (at: number) => 2 + (296 * (at - start)) / (end - start);
  function inspect(fraction: number) {
    const target = start + fraction * (end - start);
    if (samples.length)
      setCursor(
        samples.reduce((a, b) =>
          Math.abs(a.at - target) < Math.abs(b.at - target) ? a : b,
        ).at,
      );
  }
  return (
    <section
      className={"trends" + (compact ? " compact" : " panel")}
      aria-label={compact ? "Launcher performance" : "Cluster performance"}
    >
      <div className="trend-heading">
        <strong>
          <Activity size={17} /> {compact ? "Pod history" : "Session history"}
        </strong>
        <select
          aria-label="History range"
          value={minutes}
          onChange={(e) => {
            setMinutes(Number(e.target.value));
            setCursor(null);
          }}
        >
          {[5, 15, 60].map((n) => (
            <option key={n} value={n}>
              Last {n} minutes
            </option>
          ))}
        </select>
      </div>
      {compact && samples.length === 1 ? (
        <p className="first-reading" role="status">
          Waiting for a second reading
        </p>
      ) : (
        <div className="trend-grid">
          {metrics.map(([name, unit], i) => {
            const lines = series(samples, i, compact ? 60000 : 100000);
            const peak = Math.max(0, ...lines.flat().map((p) => p[1]));
            const y = (n: number) => 65 - (60 * n) / (peak || 1);
            const value = current?.values[i];
            return (
              <div className="trend" key={name}>
                <div>
                  {name}
                  <b>
                    {value == null
                      ? "No reading"
                      : number.format(value) + " " + unit}
                  </b>
                </div>
                <svg
                  viewBox="0 0 300 70"
                  preserveAspectRatio="none"
                  aria-hidden="true"
                  onPointerMove={(e) => {
                    const r = e.currentTarget.getBoundingClientRect();
                    inspect((e.clientX - r.left) / r.width);
                  }}
                  onPointerLeave={() => setCursor(null)}
                >
                  <path
                    d="M2 5H298M2 35H298M2 65H298"
                    stroke="var(--line)"
                    strokeDasharray="3 3"
                  />
                  {lines.map((line) => (
                    <g key={line[0][0]}>
                      {line.length > 1 ? (
                        <polyline
                          points={line
                            .map(([t, v]) => x(t) + "," + y(v))
                            .join(" ")}
                          fill="none"
                          stroke="currentColor"
                          strokeWidth="2"
                          vectorEffect="non-scaling-stroke"
                        />
                      ) : (
                        <circle
                          cx={x(line[0][0])}
                          cy={y(line[0][1])}
                          r="2"
                          fill="currentColor"
                        />
                      )}
                    </g>
                  ))}
                  {current && (
                    <line
                      x1={x(current.at)}
                      x2={x(current.at)}
                      y1="3"
                      y2="67"
                      stroke="var(--chart-muted)"
                    />
                  )}
                  {value != null && (
                    <circle
                      cx={x(current.at)}
                      cy={y(value)}
                      r="3"
                      fill="currentColor"
                    />
                  )}
                </svg>
                <small>
                  {samples.length === 1 && value != null
                    ? "Waiting for a second reading"
                    : lines.length
                      ? "Peak " + number.format(peak) + " " + unit
                      : "No samples in this range"}
                </small>
              </div>
            );
          })}
        </div>
      )}
      {current && (!compact || samples.length > 1) && (
        <div className="trend-time">
          <time>{clock(start)}</time>
          <input
            type="range"
            aria-label="Inspect performance sample"
            aria-describedby={id}
            min="0"
            max={Math.max(0, samples.length - 1)}
            value={index}
            disabled={samples.length < 2}
            onChange={(e) => setCursor(samples[Number(e.target.value)].at)}
          />
          <time>{clock(end)}</time>
        </div>
      )}
      <div className="trend-foot" id={id}>
        {current && (
          <span>
            {index === samples.length - 1 ? "Latest" : "Selected"} ·{" "}
            {clock(current.at)} · {samples.length}{" "}
            {samples.length === 1 ? "sample" : "samples"}
          </span>
        )}{" "}
        {cursor != null && (
          <button className="text" onClick={() => setCursor(null)}>
            Latest sample
          </button>
        )}
        <small>
          {compact
            ? "This tab only. Reload clears history."
            : "Collected in this tab while inventory is active. Gaps indicate missing readings. Reload clears history."}
        </small>
      </div>
    </section>
  );
}
export function PodHistory({
  at,
  cpu,
  memory,
}: {
  at: string;
  cpu: number | null;
  memory: number | null;
}) {
  const rows = useHistory("pod", Date.parse(at), [cpu, memory]);
  return rows.length ? (
    <History
      compact
      rows={rows}
      metrics={[
        ["CPU", "cores"],
        ["Memory", "MiB"],
      ]}
    />
  ) : null;
}
