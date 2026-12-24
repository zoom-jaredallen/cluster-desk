import { useState } from "react";
import {
  CircleCheck,
  TriangleAlert,
  ArrowRight,
  CircleHelp,
} from "lucide-react";
import type {
  LonghornRecord as Entry,
  LonghornVolume as Volume,
  LonghornDisk,
} from "./api/generated";
import {
  Actions,
  Notice,
  Facts,
  nested,
  size,
  when,
  title,
  useCollection,
  type Collection,
} from "./longhorn-actions";
import { link, volumeLink, query } from "./longhorn-catalog";

export function group(v: Volume) {
  if (v.health === "faulted") return "faulted";
  if (v.attachment === "detached") return "detached";
  if (v.attachment !== "attached" || v.health === "unknown") return "other";
  return v.health;
}
export function nodeGroup(r: Entry) {
  if (r.fields["condition.Ready"] === "False") return "down";
  if (r.fields["condition.Ready"] !== "True") return "unknown";
  if (
    r.fields.allowScheduling !== "true" ||
    r.fields["condition.Schedulable"] === "False"
  )
    return "disabled";
  if (
    r.fields.disksIncomplete === "true" ||
    r.fields.diskStatusIncomplete === "true"
  )
    return "unknown";
  if (r.fields.disks) {
    const disks = Object.entries(nested(r, "disks")),
      status = nested(r, "diskStatus");
    if (
      !disks.length ||
      disks.every(
        ([id, d]) =>
          d.allowScheduling === "false" ||
          status[id]?.Schedulable === "False" ||
          status[id]?.Ready === "False",
      )
    )
      return "disabled";
    if (
      !disks.some(
        ([id, d]) =>
          d.allowScheduling === "true" &&
          status[id]?.Schedulable === "True" &&
          status[id]?.Ready === "True",
      )
    )
      return "unknown";
  }
  return "schedulable";
}
function copyState(r: Entry) {
  const f = r.fields;
  if (f.active === "false") return "Inactive";
  return f.failedAt || f.currentState === "error"
    ? "Failed"
    : f.currentState === "running" && f.healthyAt
      ? "Healthy"
      : title(f.currentState || "Unknown");
}
function Mark({ state }: { state: string }) {
  const Icon =
    state === "Healthy"
      ? CircleCheck
      : state === "Failed"
        ? TriangleAlert
        : CircleHelp;
  return <Icon size={17} aria-hidden="true" />;
}
function copies(v: Volume, replicas: Collection) {
  return replicas.items.filter(
    (r) => r.fields.ownerUID === v.uid && r.fields.volumeName === v.name,
  );
}
type DiskSpace = Pick<LonghornDisk, "node" | "capacityBytes" | "availableBytes">;

function nonnegative(value?: string) {
  if (!value || !/^\d+$/.test(value)) return;
  const n = Number(value);
  if (Number.isSafeInteger(n)) return n;
}

// The workspace collections already carry the provider's redacted volume
// health and desired disks. Never count retired disks from status alone.
function physicalCapacity(nodes: Collection) {
  let complete = nodes.complete;
  const disks: DiskSpace[] = [];
  let reservedBytes = 0, scheduledBytes = 0;
  for (const node of nodes.items) {
    if (
      node.fields.disksIncomplete || node.fields.diskStatusIncomplete ||
      !node.fields.disks || !node.fields.diskStatus
    ) {
      complete = false;
      continue;
    }
    const states = nested(node, "diskStatus");
    for (const [name, disk] of Object.entries(nested(node, "disks"))) {
      const status = states[name];
      const reserved = nonnegative(disk.storageReserved),
        scheduled = nonnegative(status?.storageScheduled),
        capacityBytes = nonnegative(status?.storageMaximum),
        availableBytes = nonnegative(status?.storageAvailable);
      if (disks.length >= 2000) return;
      if (reserved == null || scheduled == null) complete = false;
      reservedBytes += reserved ?? 0;
      scheduledBytes += scheduled ?? 0;
      disks.push({ node: node.name, capacityBytes, availableBytes });
    }
  }
  if (!Number.isSafeInteger(reservedBytes) || !Number.isSafeInteger(scheduledBytes)) return;
  return { complete, disks, reservedBytes, scheduledBytes };
}

export function healthInventory(volumes: Collection, nodes: Collection) {
  const items = volumes.items.map(({ name, uid, fields: f }): Volume => ({
    name, uid, namespace: f.namespace, claim: f.claim, node: f.currentNodeID,
    // The collection and directory share the server's enum projection.
    attachment: (f.state || "unknown") as Volume["attachment"],
    health: (f.robustness || "unknown") as Volume["health"],
    schedulable: f["condition.Scheduled"] === "False" ? "False" :
      f["condition.Scheduled"] === "True" ? "True" : "Unknown",
    desiredReplicas: nonnegative(f.numberOfReplicas),
    provisionedBytes: nonnegative(f.size),
    lastBackupAt: f.lastBackupAt,
  }));
  return {
    items, complete: volumes.complete, message: volumes.problem,
    capacity: physicalCapacity(nodes),
  };
}
function used(disks: DiskSpace[]) {
  if (
    !disks.length ||
    disks.some((d) => d.capacityBytes == null || d.availableBytes == null)
  )
    return;
  const total = disks.reduce((s, d) => s + d.capacityBytes!, 0),
    free = disks.reduce((s, d) => s + d.availableBytes!, 0);
  if (Number.isSafeInteger(total) && Number.isSafeInteger(free))
    return { total, free, used: total - free };
}
function Meter({ amount, total }: { amount: number; total: number }) {
  return (
    <div className="lh-meter">
      <span
        style={{
          width:
            Math.min(100, Math.max(0, (100 * amount) / (total || 1))) + "%",
        }}
      />
    </div>
  );
}
type HealthProps = {
  inventory: ReturnType<typeof healthInventory>;
  nodes: Collection;
  replicas: Collection;
};
function Allocation({ nodes, revision }: { nodes: Collection; revision: number }) {
  const [open, setOpen] = useState(false);
  const settings = useCollection(open ? "settings" : "", revision);
  return (
    <details onToggle={e => setOpen(e.currentTarget.open)}>
      <summary>Allocation by engine</summary>
      {open && <Notice data={settings} />}
      {open && settings.complete && <AllocationTotals nodes={nodes} settings={settings} />}
    </details>
  );
}
function AllocationTotals({
  nodes,
  settings,
}: {
  nodes: Collection;
  settings: Collection;
}) {
  if (!nodes.complete || !settings.complete) return null;
  const ratio = Number(
    settings.items.find(
      (r) => r.name === "storage-over-provisioning-percentage",
    )?.fields.value,
  );
  const floor = Number(
    settings.items.find(
      (r) => r.name === "storage-minimal-available-percentage",
    )?.fields.value,
  );
  if (!Number.isFinite(ratio) || !Number.isFinite(floor))
    return <p>Allocation settings unavailable.</p>;
  const totals = new Map<
    string,
    { capacity: number; disabled: number; headroom: number; above: number }
  >();
  for (const n of nodes.items) {
    if (n.fields.disksIncomplete || n.fields.diskStatusIncomplete) return null;
    const states = nested(n, "diskStatus");
    for (const [name, disk] of Object.entries(nested(n, "disks"))) {
      const status = states[name];
      if (!status) return null;
      const maximum = Number(status.storageMaximum),
        free = Number(status.storageAvailable),
        scheduled = Number(status.storageScheduled),
        reserved = Number(disk.storageReserved);
      if (![maximum, free, scheduled, reserved].every(Number.isFinite))
        return null;
      const engine =
        disk.diskType === "filesystem"
          ? "V1 · Filesystem"
          : disk.diskType === "block"
            ? "V2 · Block"
            : "Other media";
      const values = totals.get(engine) ?? {
        capacity: 0,
        disabled: 0,
        headroom: 0,
        above: 0,
      };
      values.capacity += maximum;
      if (
        nodeGroup(n) !== "schedulable" ||
        n.fields["condition.Schedulable"] !== "True" ||
        disk.allowScheduling !== "true" ||
        status.Ready !== "True" ||
        status.Schedulable !== "True"
      )
        values.disabled += maximum;
      else {
        values.headroom += Math.max(
          0,
          Math.floor(((maximum - reserved) * ratio) / 100) - scheduled,
        );
        values.above += Math.max(0, free - Math.floor((maximum * floor) / 100));
      }
      totals.set(engine, values);
    }
  }
  if (!totals.size) return null;
  return (
    <>
      <p className="lh-muted">
        Scheduling limit {ratio}% · Minimum free {floor}%. Placement and replica
        rules can reduce available space.
      </p>
      {Array.from(totals, ([type, v]) => (
        <div key={type}>
          <b>{type}</b>
          <Facts
            fields={{
              capacity: size(v.capacity),
              unavailableForScheduling: size(v.disabled),
              unscheduledCapacity: size(v.headroom),
              freeAboveThreshold: size(v.above),
            }}
          />
        </div>
      ))}
    </>
  );
}
export function Dashboard({
  inventory,
  nodes,
  replicas,
  events,
  revision,
}: { events: Collection; revision: number } & HealthProps) {
  const { items, capacity } = inventory;
  const v =
    items.find((r) => group(r) === "faulted") ??
    items.find((r) => group(r) === "degraded") ??
    items.find((r) => r.schedulable === "False");
  const impacted = v ? copies(v, replicas) : [];
  const target = impacted.find((r) => copyState(r) === "Failed")?.fields.nodeID;
  const unhealthy = nodes.items.find((n) => nodeGroup(n) === "down");
  const related = new Set([
    v?.uid,
    ...impacted.map((r) => r.uid),
    nodes.items.find((n) => n.name === target)?.uid,
  ]);
  const recent = events.items
    .filter((e) => !v || related.has(e.fields.subjectUID))
    .sort((a, b) => b.fields.lastSeen.localeCompare(a.fields.lastSeen))
    .slice(0, 3);
  const physical = capacity?.complete ? used(capacity.disks) : undefined;
  const good = impacted.filter((r) => copyState(r) === "Healthy").length;
  const complete = inventory.complete;
  const groups = ["healthy", "degraded", "faulted", "detached", "other"].map(
    (name, i) => ({
      name,
      color: ["green", "amber", "red", "blue", "muted"][i],
      count: items.filter((v) => group(v) === name).length,
    }),
  );
  return (
    <div className="lh-stack">
      {!complete && (
        <p role="alert">
          {inventory.message || "Partial inventory. Totals are unavailable."}
        </p>
      )}
      <section className="panel lh-lead">
        <div
          className={
            "lh-row lh-banner " + (v || unhealthy ? "lh-warn" : "lh-note")
          }
        >
          {v || unhealthy ? <TriangleAlert /> : <CircleCheck />}
          <div>
            <h3>
              {v
                ? v.name +
                  (v.schedulable === "False" &&
                  v.health !== "faulted" &&
                  v.health !== "degraded"
                    ? " cannot be scheduled"
                    : " is " + v.health)
                : unhealthy
                  ? unhealthy.name + " is down"
                  : !complete
                    ? "Inventory incomplete"
                    : items.length
                      ? "No degraded or faulted volumes reported"
                      : "No volumes reported"}
            </h3>
            {v && replicas.complete && (
              <span>
                {good} of {v.desiredReplicas ?? "unknown"} expected replicas are
                running and healthy.
              </span>
            )}
          </div>
          {v ? (
            <a
              className="primary"
              href={
                target
                  ? link("placement", { claim: v.uid, host: target })
                  : volumeLink(v.name)
              }
            >
              {target ? "View replica placement" : "Inspect volume"}{" "}
              <ArrowRight size={16} />
            </a>
          ) : (
            <a
              className="primary"
              href={
                unhealthy
                  ? link("nodes", { item: unhealthy.name })
                  : link("placement")
              }
            >
              {unhealthy ? "Inspect node" : "Replica placement"}{" "}
              <ArrowRight size={16} />
            </a>
          )}
        </div>
        <div className="lh-split">
          <div className="lh-pad lh-stack">
            {v ? (
              <>
                <div>
                  <h3>
                    <a href={volumeLink(v.name)}>{v.claim || v.name} ›</a>
                  </h3>
                  <span className="lh-muted">
                    {[
                      v.namespace,
                      size(v.provisionedBytes),
                      title(v.attachment) + (v.node ? " to " + v.node : ""),
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </span>
                </div>
                <div className="lh-tiles">
                  {impacted.map((r) => (
                    <a
                      key={r.uid}
                      data-state={copyState(r)}
                      href={link("placement", {
                        claim: v.uid,
                        host: r.fields.nodeID,
                        copy: r.uid,
                      })}
                    >
                      <Mark state={copyState(r)} />
                      <span>
                        <b>{r.fields.nodeID || "Unplaced"}</b>
                        <br />
                        {copyState(r)}
                      </span>
                    </a>
                  ))}
                </div>
                <Notice data={replicas} />
                <div className="lh-row">
                  <a href={volumeLink(v.name)}>Volume details</a>
                  <a href={link("timeline", { claim: v.uid })}>
                    Recovery points →
                  </a>
                </div>
              </>
            ) : (
              <>
                <h3>Node scheduling</h3>
                <Notice data={nodes} />
                {nodes.complete && (
                  <div className="lh-legend">
                    {["schedulable", "disabled", "down", "unknown"].map((g) => (
                      <a key={g} href={link("nodes", { group: g })}>
                        {title(g)}{" "}
                        <b>
                          {nodes.items.filter((n) => nodeGroup(n) === g).length}
                        </b>
                      </a>
                    ))}
                  </div>
                )}
                <a href={link("nodes")}>Nodes & disks →</a>
              </>
            )}
          </div>
          <div className="lh-pad">
            <div className="lh-row">
              <h3>{v ? "Related events" : "Recent events"}</h3>
              <a href={link("events")}>All events</a>
            </div>
            <Notice data={events} />
            {recent.map((e) => (
              <a
                className="lh-event"
                key={e.uid}
                href={link("events", { item: e.name })}
              >
                <time title={when(e.fields.lastSeen)}>
                  {when(e.fields.lastSeen).slice(11, 16)}
                </time>
                <span>
                  <b>{title(e.fields.reason)}</b>
                  <small>
                    {e.fields.kind} · {e.fields.subject}{" "}
                    {e.fields.source && " · " + e.fields.source}
                  </small>
                </span>
                ›
              </a>
            ))}
            {events.complete && !recent.length && (
              <p>No matching events in the current retention window.</p>
            )}
          </div>
        </div>
      </section>
      <div className="lh-split lh-summary">
        <section className="panel lh-pad">
          <header className="lh-row">
            <h3>Volume health</h3>
            <a href={link("volumes")}>
              All {complete ? items.length : ""} volumes ›
            </a>
          </header>
          {complete && (
            <>
              <div className="lh-meter">
                {groups.map((g) => (
                  <span
                    key={g.name}
                    style={{
                      background: "var(--chart-" + g.color + ")",
                      flex: g.count,
                    }}
                  />
                ))}
              </div>
              <div className="lh-legend">
                {groups.map((g) => (
                  <a key={g.name} href={link("volumes", { group: g.name })}>
                    <i style={{ background: "var(--chart-" + g.color + ")" }} />
                    {title(g.name)} <b>{g.count}</b>
                  </a>
                ))}
                <a href={link("volumes", { group: "unprotected" })}>
                  No backup in 24h{" "}
                  <b>
                    {
                      items.filter(
                        (v) =>
                          !(
                            Date.parse(v.lastBackupAt ?? "") >=
                            Date.now() - 86400000
                          ),
                      ).length
                    }
                  </b>
                </a>
              </div>
            </>
          )}
        </section>
        <section className="panel lh-pad">
          <header className="lh-row">
            <h3>Physical storage</h3>
            <a href={link("nodes")}>
              {nodes.complete ? nodes.items.length : ""} nodes ›
            </a>
          </header>
          {physical ? (
            <>
              <Meter amount={physical.used} total={physical.total} />
              <div className="lh-legend">
                <span>
                  Used <b>{size(physical.used)}</b>
                </span>
                <span>
                  Free <b>{size(physical.free)}</b>
                </span>
                <span>
                  Total <b>{size(physical.total)}</b>
                </span>
              </div>
              <p className="lh-muted">
                Reserved {size(capacity?.reservedBytes)} · Scheduled{" "}
                {size(capacity?.scheduledBytes)}
              </p>
              <Allocation nodes={nodes} revision={revision} />
            </>
          ) : (
            <p>{nodes.problem || "Complete disk capacity unavailable."}</p>
          )}
        </section>
      </div>
    </div>
  );
}
export function Placement({
  inventory,
  nodes,
  replicas,
  refresh,
}: HealthProps & { refresh: () => void }) {
  const [needle, search] = useState(""),
    [filter, choose] = useState("");
  const [selected, pick] = useState(query().get("copy") || "");
  const [page, go] = useState(() =>
    Math.max(
      0,
      Math.floor(
        inventory.items.findIndex((v) => v.uid === query().get("claim")) / 30,
      ),
    ),
  );
  const rows = inventory.items.filter(
    (v) =>
      (!filter || filter === group(v)) &&
      [v.name, v.namespace, v.claim]
        .join(" ")
        .toLowerCase()
        .includes(needle.toLowerCase()),
  );
  const pageRows = rows.slice(page * 30, page * 30 + 30);
  const index = new Map<string, Entry[]>();
  for (const r of replicas.items) {
    const id = r.fields.ownerUID;
    const list = index.get(id) || [];
    list.push(r);
    index.set(id, list);
  }
  const focused = replicas.items.find((r) => r.uid === selected);
  const volume = rows.find(
    (v) =>
      v.uid === (selected ? focused?.fields.ownerUID : query().get("claim")),
  );
  const own = volume ? copies(volume, replicas) : [];
  const copy = selected
    ? own.find((r) => r.uid === selected)
    : (own.find(
        (r) =>
          r.fields.nodeID === query().get("host") && copyState(r) === "Failed",
      ) ?? own.find((r) => r.fields.nodeID === query().get("host")));
  const node = nodes.items.find((r) => r.name === copy?.fields.nodeID);
  const disk = Object.values(nested(node, "diskStatus")).find(
    (d) => d.diskUUID === copy?.fields.diskID,
  );
  const names = [
    ...new Set([
      ...nodes.items.map((n) => n.name),
      ...replicas.items.map((r) => r.fields.nodeID || ""),
    ]),
  ];
  const evidence =
    copy && volume ? (
      <div className="lh-stack lh-pad" aria-live="polite">
        <div>
          <h3>
            <a href={volumeLink(volume.name)}>{volume.name}</a>
          </h3>
          {volume.namespace} · {volume.health}
        </div>
        <div className="lh-row">
          <b>{copy.fields.nodeID || "Unplaced"}</b>
          <b data-state={copyState(copy)}>{copyState(copy)}</b>
        </div>
        {copy.fields.failedAt && (
          <div className="lh-warn">
            Failure recorded {when(copy.fields.failedAt)}
          </div>
        )}
        <Facts
          fields={{
            replica: copy.name,
            runtime: copy.fields.currentState,
            disk: copy.fields.diskID,
            diskReady: disk?.Ready ?? "Unknown",
            freeSpace: size(disk?.storageAvailable),
            manager: copy.fields.instanceManagerName,
          }}
        />
        <strong>Other copies</strong>
        {own
          .filter((r) => r.uid !== copy.uid)
          .map((r) => (
            <button
              key={r.uid}
              className="lh-row lh-link"
              onClick={() => pick(r.uid)}
            >
              {r.fields.nodeID} <span>{copyState(r)}</span>
            </button>
          ))}
        {node && (
          <a className="primary" href={link("nodes", { item: node.name })}>
            Inspect {node.name}
          </a>
        )}
        <Actions
          key={copy.uid}
          data={replicas}
          rows={[copy]}
          refresh={refresh}
        />
      </div>
    ) : (
      <p className="lh-pad">
        Choose a replica to inspect its disk, runtime and other copies.
      </p>
    );
  return (
    <div className="lh-stack">
      <Notice data={nodes} />
      {!inventory.complete && (
        <p role="alert">
          {inventory.message || "Volume inventory incomplete."}
        </p>
      )}
      <Notice data={replicas} />
      <div className="lh-nodes">
        {nodes.items.map((r) => {
          const u = used(
            inventory.capacity?.disks.filter((d) => d.node === r.name) ?? [],
          );
          return (
            <a
              className="panel lh-pad"
              key={r.uid}
              href={link("nodes", { item: r.name })}
            >
              <div className="lh-row">
                <b>{r.name}</b>
                {u && size(u.used) + " used"}
              </div>
              {u && <Meter amount={u.used} total={u.total} />}
              {u ? size(u.free) + " free" : title(nodeGroup(r))}
            </a>
          );
        })}
      </div>
      <div className="lh-board">
        <section className="panel">
          <header className="lh-row lh-pad">
            <h3>Replica placement</h3>
            <input
              type="search"
              placeholder="Find volume"
              aria-label="Find volume"
              value={needle}
              onChange={(e) => {
                search(e.target.value);
                go(0);
              }}
            />
            <select
              aria-label="Volume health"
              value={filter}
              onChange={(e) => {
                choose(e.target.value);
                go(0);
              }}
            >
              <option value="">All volumes</option>
              {["healthy", "degraded", "faulted", "detached", "other"].map(
                (g) => (
                  <option key={g} value={g}>
                    {title(g)}
                  </option>
                ),
              )}
            </select>
          </header>
          <div className="lh-overflow">
            <table className="lh-matrix">
              <thead>
                <tr>
                  <th>Claim</th>
                  {names.map((n) => (
                    <th key={n}>{n || "Unplaced"}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {pageRows.map((v) => {
                  const rs = index.get(v.uid) ?? [];
                  return (
                    <tr key={v.uid} aria-selected={v.uid === volume?.uid}>
                      <th>
                        <a href={volumeLink(v.name)} title={v.name}>
                          {v.claim || v.name}
                        </a>
                        <small>{v.namespace}</small>
                      </th>
                      {names.map((n) => {
                        const list = rs.filter(
                          (r) =>
                            r.fields.volumeName === v.name &&
                            (r.fields.nodeID || "") === n,
                        );
                        return (
                          <td key={n}>
                            {list.length
                              ? list.map((r) => (
                                  <button
                                    key={r.uid}
                                    data-state={copyState(r)}
                                    aria-label={[
                                      v.name,
                                      n,
                                      copyState(r),
                                      r.name,
                                    ].join(" ")}
                                    aria-pressed={copy?.uid === r.uid}
                                    title={copyState(r) + " · " + r.name}
                                    onClick={() => pick(r.uid)}
                                  >
                                    <Mark state={copyState(r)} />
                                  </button>
                                ))
                              : replicas.complete
                                ? "—"
                                : "?"}
                          </td>
                        );
                      })}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <div className="lh-row lh-pad">
            <span>{rows.length} volumes</span>
            <button disabled={!page} onClick={() => go(page - 1)}>
              Previous
            </button>
            <button
              disabled={(page + 1) * 30 >= rows.length}
              onClick={() => go(page + 1)}
            >
              Next
            </button>
          </div>
        </section>
        <aside className="panel" data-active={!!copy}>
          {evidence}
        </aside>
      </div>
    </div>
  );
}
