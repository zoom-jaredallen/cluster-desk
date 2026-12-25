import type { LonghornRecord as Entry } from "./api/generated";

export function nonnegative(value: unknown) {
  if (typeof value !== "string" || !/^\d+$/.test(value)) return;
  const n = Number(value);
  if (Number.isSafeInteger(n)) return n;
}

type Fields = Record<string, unknown>;
type Disk = {
  uuid?: string;
  ready?: string;
  engine: string;
  schedulable: boolean;
  total: number;
  free: number;
  reserved: number;
  scheduled: number;
};

function diskMap(raw: string): Record<string, Fields> | undefined {
  if (!raw) return;
  try {
    const map = JSON.parse(raw);
    if (map && typeof map === "object" && !Array.isArray(map) &&
        Object.values(map).every(v => v && typeof v === "object" && !Array.isArray(v)))
      return map;
  } catch {
    // Malformed evidence must not be mistaken for an empty disk map.
  }
}

// Only desired disks participate. A retired disk can remain in status.
function join(node: Entry) {
  const f = node.fields;
  if (f.disksIncomplete === "true" || f.diskStatusIncomplete === "true") return;
  const desired = diskMap(f.disks), states = diskMap(f.diskStatus);
  if (!desired || !states) return;
  return Object.entries(desired).map(([id, disk]) => {
    const status = Object.hasOwn(states, id) ? states[id] : undefined;
    const disabled = disk.allowScheduling === "false" ||
      status?.Schedulable === "False" || status?.Ready === "False";
    const ready = disk.allowScheduling === "true" &&
      status?.Schedulable === "True" && status.Ready === "True";
    return { disk, status, disabled, ready };
  });
}

export function nodeGroup(node: Entry) {
  return schedulingGroup(node, join(node));
}

function schedulingGroup(node: Entry, rows: ReturnType<typeof join>) {
  const f = node.fields;
  if (f["condition.Ready"] === "False") return "down";
  if (f["condition.Ready"] !== "True") return "unknown";
  if (f.allowScheduling !== "true" || f["condition.Schedulable"] === "False")
    return "disabled";
  if (!rows) return "unknown";
  if (rows.every(row => row.disabled)) return "disabled";
  return rows.some(row => row.ready) ? "schedulable" : "unknown";
}

function space(disks: Disk[]) {
  let total = 0, free = 0, reserved = 0, scheduled = 0;
  for (const disk of disks) {
    total += disk.total;
    free += disk.free;
    reserved += disk.reserved;
    scheduled += disk.scheduled;
  }
  if ([total, free, reserved, scheduled].every(Number.isSafeInteger))
    return { total, free, used: total - free, reserved, scheduled };
}

type NodeEvidence = {
  group: ReturnType<typeof nodeGroup>;
  usage?: ReturnType<typeof space>;
  disks?: Disk[];
};

export function diskInventory(nodes: { complete: boolean; items: Entry[] }) {
  const byNode = new Map<string, NodeEvidence>();
  const disks: Disk[] = [];
  let complete = nodes.complete;
  let count = 0;
  for (const node of nodes.items) {
    const rows = join(node);
    const evidence: NodeEvidence = { group: schedulingGroup(node, rows) };
    byNode.set(node.name, evidence);
    if (!rows) {
      complete = false;
      continue;
    }
    count += rows.length;
    if (count > 2000) {
      complete = false;
      continue;
    }
    const local: Disk[] = [];
    for (const { disk, status, ready } of rows) {
      const total = nonnegative(status?.storageMaximum),
        free = nonnegative(status?.storageAvailable),
        scheduled = nonnegative(status?.storageScheduled),
        reserved = nonnegative(disk.storageReserved);
      // Over-provisioning can legitimately put scheduled bytes above capacity.
      if (total == null || free == null || scheduled == null || reserved == null ||
          free > total || reserved > total) break;
      local.push({
        total, free, scheduled, reserved,
        uuid: typeof status?.diskUUID === "string" ? status.diskUUID : undefined,
        ready: typeof status?.Ready === "string" ? status.Ready : undefined,
        engine: disk.diskType === "filesystem" ? "V1 · Filesystem" :
          disk.diskType === "block" ? "V2 · Block" : "Other media",
        schedulable: ready && node.fields.allowScheduling === "true" &&
          node.fields["condition.Ready"] === "True" &&
          node.fields["condition.Schedulable"] === "True",
      });
    }
    if (local.length !== rows.length) {
      complete = false;
      continue;
    }
    if (!local.length) continue;
    evidence.disks = local;
    evidence.usage = space(local);
    disks.push(...local);
  }
  const usage = complete && disks.length ? space(disks) : undefined;
  return { byNode, physical: usage && { ...usage, disks } };
}

export type Physical = NonNullable<ReturnType<typeof diskInventory>["physical"]>;

export function allocation(physical: Physical, ratio: number, floor: number) {
  if (![ratio, floor].every(Number.isSafeInteger) || ratio < 0 || floor < 0 || floor > 100)
    return;
  const totals = new Map<
    string,
    { capacity: number; disabled: number; headroom: number; above: number }
  >();
  // Preserve integer precision when a safe byte count times a percentage
  // exceeds Number.MAX_SAFE_INTEGER. Only calculated for the expanded view.
  const percent = (bytes: number, value: number) =>
    Number(BigInt(bytes) * BigInt(value) / 100n);
  for (const d of physical.disks) {
    const v = totals.get(d.engine) ?? { capacity: 0, disabled: 0, headroom: 0, above: 0 };
    v.capacity += d.total;
    if (!d.schedulable) v.disabled += d.total;
    else {
      const limit = percent(d.total - d.reserved, ratio);
      if (!Number.isSafeInteger(limit)) return;
      v.headroom += Math.max(0, limit - d.scheduled);
      v.above += Math.max(0, d.free - percent(d.total, floor));
      if (!Number.isSafeInteger(v.headroom)) return;
    }
    totals.set(d.engine, v);
  }
  return totals;
}
