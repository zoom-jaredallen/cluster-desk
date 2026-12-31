import { useMemo } from "react";
import { useRows, RowTable } from "./resource-table";
import { arch } from "./model";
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
import type { StorageClassUsage } from "./api/generated";
import { fmt } from "./model";
import { Badge, Jump, Meter } from "./components";
function storageSize(gib: number) {
  return gib >= 1024 ? fmt(gib / 1024) + " TiB" : fmt(gib) + " GiB";
}
function HostTable({ rows, nodeDetail }: {
  rows: Host[];
  nodeDetail: (h: Host) => void;
}) {
  const options = useMemo(() => ({
    stableSelectors: true,
    name: "dashboard hosts",
    rows,
    initialSize: 10,
    placeholder: "Search hosts…",
    columns: [
      {
        key: "name",
        label: "Host node",
        value: (h: Host) => h.name,
        render: (h: Host) => (
          <button className="resource-name" onClick={() => nodeDetail(h)}>
            {h.name}
          </button>
        ),
      },
      {
        key: "arch",
        label: "Architecture",
        value: (h: Host) => arch(h.arch),
        render: (h: Host) => <Badge value={h.arch} />,
      },
      {
        key: "cpu",
        label: "CPU",
        value: (h: Host) => h.cpuUsedCores,
        render: (h: Host) =>
          h.cpuUsedCores == null ? "—" : fmt(h.cpuUsedCores) + " cores",
      },
      {
        key: "memory",
        label: "Memory",
        value: (h: Host) => h.memoryUsedGiB,
        render: (h: Host) =>
          h.memoryUsedGiB == null ? "—" : fmt(h.memoryUsedGiB) + " GiB",
      },
    ],
    facets: [
      {
        key: "arch",
        label: "Filter host architecture",
        all: "All architectures",
        value: (h: Host) => h.arch,
        display: arch,
      },
    ],
    extra: (h: Host) => [fmt(h.cpuUsedCores), fmt(h.memoryUsedGiB)],
  }), [rows, nodeDetail]);
  const hosts = useRows(options);
  return (
    <RowTable
      view={hosts}
      rowKey={(h) => h.name}
      empty="No visible host nodes."
    />
  );
}

// Inventory refreshes replace boundStorage as a unit. These projections
// depend on row data only, so paging and typing can reuse the current snapshot.
const storageClass = (row: StorageClassUsage) => row.class || "No storage class";
const storageView = {
  stableSelectors: true,
  name: "storage classes",
  initialSize: 10,
  columns: [
    { key: "class", label: "Storage class", value: storageClass },
    { key: "claims", label: "Bound claims", value: (r: StorageClassUsage) => r.claims },
    {
      key: "requested",
      label: "Requested",
      value: (r: StorageClassUsage) => r.requestedGiB,
      render: (r: StorageClassUsage) =>
        r.requestedGiB == null ? "Unavailable" : storageSize(r.requestedGiB),
    },
  ],
  facets: [
    {
      key: "class",
      label: "Filter storage class",
      all: "All storage classes",
      value: storageClass,
    },
  ],
  extra: (r: StorageClassUsage) => [
    r.requestedGiB == null ? "Unavailable" : fmt(r.requestedGiB) + " GiB",
  ],
};

export function Dashboard({
  monitoring,
  history,
  totals,
  snapshot,
  featureEnabled,
  go,
  vmDetail,
  nodeDetail,
  namespace,
}: {
  monitoring?: boolean;
  history: Sample[];
  totals: Record<"cpu" | "cores" | "memory" | "capacity" | "requested", number | null>;
  snapshot: Snapshot;
  featureEnabled: (id: string) => boolean;
  go: (p: Page) => void;
  vmDetail: (vm: Snapshot["vms"][number]) => void;
  nodeDetail: (h: Host) => void;
  namespace: string;
}) {
  const s = snapshot,
    n = s.nodes;
  const storage = useRows({ ...storageView, rows: s.boundStorage ?? [] });
  const basis = n.every((h) => h.capacityBasis === "allocatable")
    ? "allocatable"
    : n.every((h) => h.capacityBasis === "capacity")
      ? "node capacity"
      : "reported capacity";
  const { cpu, cores, memory, capacity, requested } = totals;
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
            value:
              requested != null && requested >= 1024
                ? requested / 1024
                : requested,
            total: null,
            unit: requested != null && requested >= 1024 ? "TiB" : "GiB",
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
                  {total > 0 && (
                    <strong>{fmt((100 * value) / total)}% used · </strong>
                  )}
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
      <div className="session-summary">
        {history.length < 2 && (
          <span role="region" aria-label="Cluster performance">
            {history.length === 1 ? "1 sample" : "Collecting data"} · Session
            trends appear after two readings
          </span>
        )}
        {monitoring && (
          <button className="text" onClick={() => go("capacity")}>
            Plan capacity
          </button>
        )}
        {monitoring && (
          <button className="text" onClick={() => go("alerts")}>
            Review alerts
          </button>
        )}
        {monitoring && (
          <button className="text" onClick={() => go("monitoring")}>
            Open resource history
          </button>
        )}
      </div>
      {history.length >= 2 && (
        <History
          rows={history}
          metrics={[
            ["Node CPU", "cores"],
            ["Node memory", "GiB"],
            ["Requested storage", "GiB"],
          ]}
        />
      )}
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
          <HostTable rows={n} nodeDetail={nodeDetail} />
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
          <RowTable
            view={storage}
            rowKey={(r) => r.class}
            empty="No bound PVCs visible in this scope."
          />
        </section>
      )}
    </>
  );
}
