import { Monitoring } from "./monitoring";
import { History } from "./history-view";
import type { Sample } from "./history";
import { Attention } from "./diagnostics";
import {
  Activity,
  Cpu,
  MemoryStick,
  HardDrive,
  Layers,
  Server,
} from "lucide-react";
import type { Host, Snapshot, Page } from "./model";
import { fmt, totalOrUnknown } from "./model";
import { Badge, Jump, Meter } from "./components";
export function Dashboard({
  history,
  snapshot,
  featureEnabled,
  go,
  vmDetail,
  nodeDetail,
  namespace,
}: {
  history: Sample[];
  snapshot: Snapshot;
  featureEnabled: (id: string) => boolean;
  go: (p: Page) => void;
  vmDetail: (vm: Snapshot["vms"][number]) => void;
  nodeDetail: (h: Host) => void;
  namespace: string;
}) {
  const s = snapshot,
    n = s.nodes;
  const basis = n.every((h) => h.capacityBasis === "allocatable")
    ? "allocatable"
    : n.every((h) => h.capacityBasis === "capacity")
      ? "node capacity"
      : "reported capacity";
  const cpu = totalOrUnknown(n.map((h) => h.cpuUsedCores)),
    cores = totalOrUnknown(n.map((h) => h.cpuCores));
  const memory = totalOrUnknown(n.map((h) => h.memoryUsedGiB)),
    capacity = totalOrUnknown(n.map((h) => h.memoryGiB));
  const requested = s.boundStorage?.length
    ? totalOrUnknown(s.boundStorage.map((row) => row.requestedGiB))
    : s.boundStorage
      ? 0
      : null;
  const run = s.vms.filter((v) => v.status === "Running").length;
  return (
    <>
      <div className="metrics">
        {[
          {
            label: "CPU in use",
            value: cpu,
            total: cores,
            unit: "cores",
            Icon: Cpu,
            desc: "Cluster nodes",
          },
          {
            label: "Memory in use",
            value: memory,
            total: capacity,
            unit: "GiB",
            Icon: MemoryStick,
            desc: "Cluster nodes",
          },
          {
            label: "Storage requested",
            value: requested,
            total: null,
            unit: "GiB",
            Icon: HardDrive,
            desc: "Bound PVCs in scope",
          },
        ].map(({ label, value, total, unit, Icon, desc }) => (
          <section className="metric" key={label}>
            <div className="metric-label">
              <Icon size={18} />
              {label}
            </div>
            <div className={"metric-value " + (value == null ? "missing" : "")}>
              {fmt(value)}
              {value != null && <small>{unit}</small>}
            </div>
            {total != null && value != null ? (
              <>
                <Meter used={value} total={total} />
                <div className="metric-foot">
                  {fmt(total)} {unit} {basis}
                </div>
              </>
            ) : (
              <div className="metric-foot">{desc}</div>
            )}
          </section>
        ))}
      </div>
      {featureEnabled("vms") && (
        <Attention vms={s.vms} open={vmDetail} all={() => go("vms")} />
      )}
      <Monitoring
        snapshot={s}
        namespace={namespace}
        open={nodeDetail}
        disks={() => go("disks")}
      />
      <History
        rows={history}
        metrics={[
          ["Node CPU", "cores"],
          ["Node memory", "GiB"],
          ["Requested storage", "GiB"],
        ]}
      />
      <div className="dashboard-grid">
        <section className="panel">
          <div className="panel-head">
            <h2>
              <Server /> Host utilization
            </h2>
            <button className="text" onClick={() => go("nodes")}>
              View all
            </button>
          </div>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Host node</th>
                  <th>Architecture</th>
                  <th>CPU</th>
                  <th>Memory</th>
                </tr>
              </thead>
              <tbody>
                {n.slice(0, 10).map((h) => (
                  <tr key={h.name}>
                    <td>
                      <button
                        className="resource-name"
                        onClick={() => nodeDetail(h)}
                      >
                        {h.name}
                      </button>
                    </td>
                    <td>
                      <Badge value={h.arch} />
                    </td>
                    <td>
                      {h.cpuUsedCores == null
                        ? "—"
                        : fmt(h.cpuUsedCores) + " cores"}
                    </td>
                    <td>
                      {h.memoryUsedGiB == null
                        ? "—"
                        : fmt(h.memoryUsedGiB) + " GiB"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {!n.length && <p className="empty">No visible host nodes.</p>}
        </section>
        <section className="panel summary-panel">
          <div className="panel-head">
            <h2>
              <Layers /> Resources
            </h2>
          </div>
          <div className="summary-scope">{namespace || "All namespaces"}</div>
          {featureEnabled("vms") && (
            <Jump
              label="Virtual machines"
              desc={s.vms.length + " visible · " + run + " running"}
              onClick={() => go("vms")}
            />
          )}
          {featureEnabled("disks") && (
            <Jump
              label="Disks"
              desc={
                s.disks.length +
                " visible · " +
                s.disks.filter((d) => d.phase === "Succeeded").length +
                " succeeded"
              }
              onClick={() => go("disks")}
            />
          )}
          <div className="summary-foot">
            <Activity size={15} />
            Current inventory snapshot
          </div>
        </section>
      </div>
      {s.boundStorage && (
        <section className="panel">
          <div className="panel-head">
            <h2>
              <HardDrive />
              Storage by class
            </h2>
            <small>Bound PVC requests</small>
          </div>
          {s.boundStorage.length ? (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Storage class</th>
                    <th>Bound claims</th>
                    <th>Requested</th>
                  </tr>
                </thead>
                <tbody>
                  {s.boundStorage.map((row) => (
                    <tr key={row.class}>
                      <td>{row.class || "No storage class"}</td>
                      <td>{row.claims}</td>
                      <td>
                        {row.requestedGiB == null
                          ? "Unavailable"
                          : fmt(row.requestedGiB) + " GiB"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : (
            <p className="empty">No bound PVCs visible in this scope.</p>
          )}
        </section>
      )}
    </>
  );
}
