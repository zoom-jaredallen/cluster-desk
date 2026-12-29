import { useState } from "react";
import type { Snapshot, Host } from "./model";
import { namespaced } from "./model";

// Derive current observations from the existing dashboard request. Never turn
// absent telemetry into healthy samples or poll each guest from the dashboard.
export function Monitoring({
  snapshot,
  namespace,
  open,
  disks,
}: {
  snapshot: Snapshot;
  namespace: string;
  open: (node: Host) => void;
  disks: () => void;
}) {
  const [threshold, setThreshold] = useState(85);
  const [expanded, setExpanded] = useState(false);
  const nodes = snapshot.nodes
    .map((node) => {
      const signals: string[] = [];
      const high: string[] = [];
      for (const [label, used, capacity] of [
        ["CPU", node.cpuUsedCores, node.cpuCores],
        ["Memory", node.memoryUsedGiB, node.memoryGiB],
      ] as const) {
        if (used == null || capacity == null || capacity <= 0)
          signals.push(label + " unavailable");
        else if ((100 * used) / capacity >= threshold)
          high.push(label + " " + ((100 * used) / capacity).toFixed(1) + "%");
      }
      return { node, high, signals: [...high, ...signals] };
    })
    .filter((row) => row.signals.length);
  const failed = snapshot.disks.filter((d) =>
    /failed|error|lost/i.test(d.phase),
  );
  const urgent = nodes.filter((row) => row.high.length);
  return (
    <>
      {(urgent.length > 0 || failed.length > 0) && (
        <section
          className="dashboard-alerts"
          aria-label="Current resource alerts"
        >
          {failed.length > 0 && (
            <button onClick={disks}>
              <strong>Review failed disks ({failed.length})</strong>
              <span>
                {failed[0].namespace}/{failed[0].name}
              </span>
            </button>
          )}
          {urgent.slice(0, 3).map(({ node, high }) => (
            <button key={node.name} onClick={() => open(node)}>
              <strong>{node.name}</strong>
              <span>
                {high.join(" · ")} · threshold {threshold}%
              </span>
            </button>
          ))}
          {urgent.length > 3 && (
            <small>See Resource checks for {urgent.length - 3} more.</small>
          )}
        </section>
      )}
      <details
        className="panel resource-watch"
        onToggle={(event) => setExpanded(event.currentTarget.open)}
      >
        <summary>
          Resource checks{" "}
          <span>
            {nodes.length} {nodes.length === 1 ? "node" : "nodes"} to review ·{" "}
            {failed.length} {failed.length === 1 ? "disk error" : "disk errors"}
          </span>
        </summary>
        <div>
          <label>
            Highlight CPU or memory at{" "}
            <select
              value={threshold}
              onChange={(e) => setThreshold(Number(e.target.value))}
            >
              {[70, 80, 85, 90, 95].map((n) => (
                <option key={n} value={n}>
                  {n}%
                </option>
              ))}
            </select>
          </label>
          <p>
            Current samples across all nodes. Missing readings are listed
            separately from high usage. Disk checks follow the selected
            namespace.
          </p>
          {expanded &&
            nodes.map(({ node, signals }) => (
              <button
                key={node.name}
                className="watch-row"
                onClick={() => open(node)}
              >
                <strong>{node.name}</strong>
                <span>{signals.join(" · ")}</span>
              </button>
            ))}
          {expanded && failed.length > 0 && (
            <button className="watch-row" onClick={disks}>
              Review failed disks{" "}
              <span>
                {failed
                  .slice(0, 3)
                  .map((d) => d.namespace + "/" + d.name)
                  .join(", ")}
              </span>
            </button>
          )}
          {!nodes.length && !failed.length && (
            <p>
              {snapshot.warnings.length || !snapshot.nodes.length
                ? "Available results show no threshold crossings. Inventory is incomplete."
                : "No reported disk errors or node threshold crossings."}
            </p>
          )}
          <a
            href={"/api/v1/metrics" + namespaced(namespace)}
            download="cluster-desk.prom"
          >
            Download Prometheus samples
          </a>
        </div>
      </details>
    </>
  );
}
