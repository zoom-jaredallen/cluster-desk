import { useState } from "react";
import { Cpu, Monitor, Search } from "lucide-react";
import { Badge, Status } from "./components";
import { arch, fmt } from "./model";
import type { Snapshot, VM, Disk, Host, ModuleItem, Page } from "./model";
import { BulkPower } from "./bulk-power";
import { sameVM } from "./vm-operations";
export type Selection =
  | { type: "vms"; item: VM }
  | { type: "disks"; item: Disk }
  | { type: "nodes"; item: Host }
  | { type: "module"; item: ModuleItem };
type Props = {
  canManage: (ns: string) => boolean;
  refresh: () => void;
  page: Page;
  s: Snapshot;
  items: ModuleItem[];
  select: (s: Selection) => void;
};
function readFilter(name: string) {
  const query = location.hash.split("?")[1] || "";
  return new URLSearchParams(query).get(name) ?? "";
}
function writeFilter(name: string, value: string) {
  const [path, query] = location.hash.split("?");
  const params = new URLSearchParams(query);
  if (value) params.set(name, value);
  else params.delete(name);
  history.replaceState(
    history.state,
    "",
    path + (params.size ? "?" + params : ""),
  );
}
export function Catalog({ page, s, items, select, canManage, refresh }: Props) {
  const [index, setIndex] = useState(0);
  const [q, setQ] = useState(() => readFilter("q")),
    [host, setHost] = useState(() => readFilter("arch")),
    [status, setStatus] = useState(() => readFilter("status"));
  const [kind, setKind] = useState(() => readFilter("kind"));
  const entries: Selection[] =
    page === "vms"
      ? s.vms.map((item) => ({ type: "vms", item }))
      : page === "disks"
        ? s.disks.map((item) => ({ type: "disks", item }))
        : page === "nodes"
          ? s.nodes.map((item) => ({ type: "nodes", item }))
          : items.map((item) => ({ type: "module", item }));
  const getStatus = (e: Selection) =>
    e.type === "vms"
      ? e.item.status
      : e.type === "disks"
        ? e.item.phase
        : e.type === "module"
          ? e.item.status
          : "";
  const states = [...new Set(entries.map(getStatus).filter(Boolean))].sort();
  const filtered = entries.filter(
    (e) =>
      (page !== "workloads" ||
        !kind ||
        (e.type === "module" && e.item.kind === kind)) &&
      (!status || status === getStatus(e)) &&
      (!host ||
        (e.type === "vms" &&
          (e.item.hostArch || (!e.item.node ? "Unassigned" : "Unknown")) ===
            host)) &&
      [
        e.item.name,
        "namespace" in e.item ? e.item.namespace : "",
        e.type === "vms" ? e.item.node : "",
      ].some((t) => t?.toLowerCase().includes(q.trim().toLowerCase())),
  );
  const pageSize = 50,
    last = Math.max(0, Math.ceil(filtered.length / pageSize) - 1),
    current = Math.min(index, last);
  const shown = filtered.slice(current * pageSize, (current + 1) * pageSize);
  const [selection, setSelection] = useState<VM[]>([]);
  const selectable = shown.flatMap((e) =>
    e.type === "vms" && e.item.uid && canManage(e.item.namespace)
      ? [e.item]
      : [],
  );
  const picked = (vm: VM) => selection.some((x) => sameVM(x, vm));
  const all = selectable.length > 0 && selectable.every(picked);
  function toggle(vms: VM[], on: boolean) {
    setSelection(
      on
        ? [...selection, ...vms.filter((v) => !picked(v))].slice(0, 50)
        : selection.filter((x) => !vms.some((v) => sameVM(x, v))),
    );
  }
  const multiselect =
    page === "vms" &&
    (selection.length > 0 || s.vms.some((v) => canManage(v.namespace)));
  const columns =
    page === "vms"
      ? [
          "Virtual machine",
          "Status",
          "Host architecture",
          "Host node",
          "Guest architecture",
        ]
      : page === "nodes"
        ? ["Node", "Architecture", "CPU capacity", "Memory capacity"]
        : page === "disks"
          ? ["DataVolume", "Phase", "Capacity", "Storage class"]
          : ["Resource", "Kind", "Status", "Detail"];
  const running = s.vms.filter((v) => v.status === "Running"),
    arm = running.filter((v) => v.hostArch?.toLowerCase() === "arm64").length,
    amd = running.filter((v) => v.hostArch?.toLowerCase() === "amd64").length,
    other = running.length - arm - amd;
  return (
    <>
      {page === "vms" && (
        <section className="placement panel">
          <div>
            <h2>
              <Cpu /> Running VM placement
            </h2>
            <small>{running.length} running in this scope</small>
          </div>
          <div>
            <div className="legend">
              <span>
                <i />
                ARM64 <b>{arm}</b>
              </span>
              <span>
                <i />
                AMD64 <b>{amd}</b>
              </span>
              {other > 0 && (
                <span>
                  Other / unknown <b>{other}</b>
                </span>
              )}
            </div>
            <div className="placement-bar">
              {arm > 0 && <i style={{ flex: arm }} />}
              {amd > 0 && <i className="amd" style={{ flex: amd }} />}
              {other > 0 && <i className="other" style={{ flex: other }} />}
            </div>
          </div>
        </section>
      )}
      <section className="panel">
        <div className="toolbar">
          <label className="search">
            <Search size={16} />
            <input
              aria-label="Search resources"
              value={q}
              placeholder={
                page === "vms" ? "Search VMs or nodes…" : "Search resources…"
              }
              onChange={(e) => {
                setIndex(0);
                setQ(e.target.value);
                writeFilter("q", e.target.value);
              }}
            />
          </label>
          {page === "workloads" && (
            <select
              aria-label="Workload type filter"
              value={kind}
              onChange={(e) => {
                setIndex(0);
                setKind(e.target.value);
                writeFilter("kind", e.target.value);
              }}
            >
              <option value="">All workload types</option>
              {[
                "Deployment",
                "StatefulSet",
                "DaemonSet",
                "Job",
                "CronJob",
                "Pod",
              ].map((k) => (
                <option key={k}>{k}</option>
              ))}
            </select>
          )}
          {page === "vms" && (
            <select
              aria-label="Host architecture filter"
              value={host}
              onChange={(e) => {
                setIndex(0);
                setHost(e.target.value);
                writeFilter("arch", e.target.value);
              }}
            >
              <option value="">All host architectures</option>
              {[
                ...new Set(
                  s.vms.map(
                    (v) => v.hostArch || (!v.node ? "Unassigned" : "Unknown"),
                  ),
                ),
              ]
                .sort()
                .map((a) => (
                  <option key={a} value={a}>
                    {a === "Unassigned" || a === "Unknown" ? a : arch(a)}
                  </option>
                ))}
            </select>
          )}
          {states.length > 0 && (
            <select
              aria-label="Filter status"
              value={status}
              onChange={(e) => {
                setIndex(0);
                setStatus(e.target.value);
                writeFilter("status", e.target.value);
              }}
            >
              <option value="">All statuses</option>
              {states.map((st) => (
                <option key={st}>{st}</option>
              ))}
            </select>
          )}
        </div>
        {selection.length > 0 && (
          <BulkPower
            selection={selection}
            inventory={s.vms}
            canManage={canManage}
            clear={() => setSelection([])}
            refresh={refresh}
          />
        )}
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                {multiselect && (
                  <th className="pick-cell">
                    <input
                      type="checkbox"
                      aria-label="Select writable VMs on this page"
                      checked={all}
                      ref={(node) => {
                        if (node)
                          node.indeterminate = !all && selectable.some(picked);
                      }}
                      disabled={
                        !selectable.length || (!all && selection.length === 50)
                      }
                      onChange={(e) => toggle(selectable, e.target.checked)}
                    />
                  </th>
                )}
                {columns.map((c) => (
                  <th key={c}>{c}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {shown.map((e) => (
                <tr
                  key={
                    ("namespace" in e.item ? e.item.namespace : "") +
                    "/" +
                    ("kind" in e.item ? e.item.kind : "") +
                    "/" +
                    e.item.name
                  }
                >
                  {multiselect && e.type === "vms" && (
                    <td className="pick-cell">
                      <input
                        type="checkbox"
                        aria-label={
                          "Select " + e.item.namespace + "/" + e.item.name
                        }
                        checked={picked(e.item)}
                        disabled={
                          !e.item.uid ||
                          !canManage(e.item.namespace) ||
                          (!picked(e.item) && selection.length === 50)
                        }
                        onChange={(event) =>
                          toggle([e.item], event.target.checked)
                        }
                      />
                    </td>
                  )}
                  <td>
                    <div className="name-cell">
                      {e.type === "vms" && <Monitor size={17} />}
                      <div>
                        <button
                          className="resource-name"
                          onClick={() => select(e)}
                        >
                          {e.item.name}
                        </button>
                        {"namespace" in e.item && (
                          <small>{e.item.namespace}</small>
                        )}
                      </div>
                    </div>
                  </td>
                  {e.type === "vms" ? (
                    <>
                      <td>
                        <Status value={e.item.status} />
                      </td>
                      <td>
                        {e.item.hostArch ? (
                          <Badge value={e.item.hostArch} />
                        ) : !e.item.node ? (
                          "Unassigned"
                        ) : (
                          "Unknown"
                        )}
                      </td>
                      <td className="mono">{e.item.node || "—"}</td>
                      <td>{arch(e.item.guestArch)}</td>
                    </>
                  ) : e.type === "nodes" ? (
                    <>
                      <td>
                        <Badge value={e.item.arch} />
                      </td>
                      <td>{fmt(e.item.cpuCores)}</td>
                      <td>
                        {e.item.memoryGiB == null
                          ? "Unavailable"
                          : fmt(e.item.memoryGiB) + " GiB"}
                      </td>
                    </>
                  ) : e.type === "disks" ? (
                    <>
                      <td>
                        <Status value={e.item.phase} />
                        {e.item.phase !== "Succeeded" &&
                          e.item.transferProgress &&
                          " · " + e.item.transferProgress}
                      </td>
                      <td
                        title={
                          e.item.claimRequest
                            ? "PVC request"
                            : "Original DataVolume request"
                        }
                      >
                        {e.item.claimRequest || e.item.capacity || "—"}
                      </td>
                      <td>{e.item.storageClass || "—"}</td>
                    </>
                  ) : (
                    <>
                      <td>{e.item.kind}</td>
                      <td>
                        <Status value={e.item.status} />
                      </td>
                      <td>{e.item.detail || "—"}</td>
                    </>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {filtered.length === 0 && (
          <p className="empty">
            {entries.length
              ? "No resources match these filters."
              : "No resources visible in this scope."}
          </p>
        )}
        <footer className="table-foot">
          <span>
            {filtered.length} of {entries.length} visible resources
          </span>
          {last > 0 && (
            <div className="pager">
              <button disabled={!current} onClick={() => setIndex(current - 1)}>
                Previous
              </button>
              <span>
                Page {current + 1} of {last + 1}
              </span>
              <button
                disabled={current === last}
                onClick={() => setIndex(current + 1)}
              >
                Next
              </button>
            </div>
          )}
        </footer>
      </section>
    </>
  );
}

/** Resolve drawer identities against the latest authorized inventory after a refresh. */
export function lookupSelection(
  selected: Selection,
  s: Snapshot,
  items: ModuleItem[],
): Selection | undefined {
  switch (selected.type) {
    case "nodes": {
      const item = s.nodes.find((n) => n.name === selected.item.name);
      return item && { type: "nodes", item };
    }
    case "vms": {
      const item = s.vms.find(
        (v) =>
          v.uid === selected.item.uid &&
          v.name === selected.item.name &&
          v.namespace === selected.item.namespace,
      );
      return item && { type: "vms", item };
    }
    case "disks": {
      const item = s.disks.find(
        (d) =>
          d.uid === selected.item.uid &&
          d.name === selected.item.name &&
          d.namespace === selected.item.namespace,
      );
      return item && { type: "disks", item };
    }
    case "module": {
      const item = items.find(
        (i) =>
          i.name === selected.item.name &&
          i.namespace === selected.item.namespace &&
          i.kind === selected.item.kind &&
          (!selected.item.uid || i.uid === selected.item.uid),
      );
      return item && { type: "module", item };
    }
  }
}
