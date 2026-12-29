import { useEffect, useMemo, useState } from "react";
import type { ModuleList, Snapshot } from "./model";

export const kinds = ["Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob", "Pod"];

// Only optional failures in the untouched section survive a partial refresh.
// Older servers omit warningDetails. Do not parse localized messages.
export function canRefreshSection(old: Snapshot, section: string) {
  if (!["disks", "compute", "nodes", "vms"].includes(section)) return false;
  const details = old.warningDetails ?? [];
  const other = section === "disks" ? "compute" : "disks";
  return Array.isArray(details) && details.length === old.warnings.length &&
    details.every((w, i) => w?.section === other &&
      (w.cause === "missing" || w.cause === "unavailable") &&
      w.message === old.warnings[i]);
}

export function mergeInventory(old: Snapshot, next: Snapshot, section: string) {
  if (!canRefreshSection(old, section) || next.warnings.length || next.warningDetails?.length) return undefined;
  if (section === "disks") return { ...old, disks: next.disks, boundStorage: next.boundStorage };
  if (section === "compute") return { ...old, nodes: next.nodes, vms: next.vms };
  const nodes = section === "nodes" ? next.nodes : old.nodes;
  const arch = new Map(nodes.map(n => [n.name, n.arch]));
  const vms = (section === "vms" ? next.vms : old.vms).map(vm => {
    const hostArch = arch.get(vm.node) ?? "";
    return vm.hostArch === hostArch ? vm : { ...vm, hostArch };
  });
  return { ...old, nodes, vms };
}

export function mergeWorkloads(old: ModuleList, next: ModuleList, kind: string) {
  if (old.warnings.length || next.warnings.length ||
      next.items.some(row => row.kind !== kind)) return undefined;
  const items = old.items.filter(row => row.kind !== kind).concat(next.items);
  const key = (row: ModuleList["items"][number]) => `${row.namespace}/${row.kind}/${row.name}`;
  items.sort((a, b) => key(a) < key(b) ? -1 : key(a) > key(b) ? 1 : 0);
  return { ...old, items };
}

// A full refresh is sticky across both debounce and in-flight queues.
// The compute endpoint covers both nodes and VMs, including placement.
export function combineRefresh(previous: string | undefined, next: string) {
  if (previous === undefined || previous === next) return next;
  const compute = ["nodes", "vms", "compute"];
  return compute.includes(previous) && compute.includes(next) ? "compute" : "";
}

// Restricted all-namespace views cannot open a cluster-wide watch. Only
// back off after complete, identical reads. Retain no copy of the response.
function pollingCadence() {
  let every = 1, ticks = 0;
  return {
    due() {
      if (++ticks < every) return false;
      ticks = 0;
      return true;
    },
    sample(previous?: Pick<ModuleList, "warnings">, next?: Pick<ModuleList, "warnings">) {
      every = previous && next && !next.warnings.length && JSON.stringify(previous) === JSON.stringify(next)
        ? Math.min(4, every * 2) : 1;
      ticks = 0;
    },
  };
}

export function useInventoryEvents(url: string, scope: string, workloads = false, pollOnly = false) {
  const cadence = useMemo(() => pollOnly ? pollingCadence() : undefined, [url, scope, pollOnly]);
  const [change, setChange] = useState({ revision: 0, filter: "" });
  useEffect(() => {
    if (!url) return;
    let stream: EventSource | undefined, timer: number | undefined;
    let interval: number | undefined;
    let active = false;
    let pending: string | undefined;
    const seen = new Set<string>();
    let lastFull = Date.now();
    let lastRead = 0;
    function queue(filter = "", resume = false) {
      if (!active) return;
      pending = combineRefresh(pending, filter);
      if (timer !== undefined) return;
      timer = window.setTimeout(() => {
        timer = undefined;
        const filter = pending ?? "";
        pending = undefined;
        lastRead = Date.now();
        if (!filter) lastFull = lastRead;
        if (active) setChange(old => ({ revision: old.revision + 1, filter }));
      }, resume ? 0 : workloads ? Math.max(700, 5000 - (Date.now() - lastRead)) : 700);
    }
    function connect() {
      if (cadence) return;
      const source = new EventSource(url);
      stream = source;
      let reconnecting = false;
      source.onopen = () => {
        if (source !== stream) return;
        if (reconnecting) queue();
        reconnecting = false;
      };
      source.onerror = () => {
        if (source !== stream) return;
        seen.clear();
        reconnecting = true;
      };
      source.addEventListener("invalidate", (event) => {
        if (source !== stream) return;
        try {
          const keys: unknown = JSON.parse(event.data).resources;
          if (!Array.isArray(keys) || !keys.length) return queue();
          for (const key of keys) {
            if (workloads && kinds.includes(key)) {
              seen.add(key);
              queue(key);
            } else if (!workloads && ["nodes", "vms", "disks"].includes(key)) {
              queue(key);
            } else queue();
          }
        } catch { queue(); }
      });
    }
    function stop() {
      active = false;
      stream?.close();
      stream = undefined;
      window.clearInterval(interval);
      window.clearTimeout(timer);
      timer = undefined;
      pending = undefined;
      seen.clear();
      lastRead = 0;
    }
    function start() {
      active = true;
      cadence?.sample();
      connect();
      interval = window.setInterval(() => {
        if (cadence) {
          if (cadence.due()) queue();
        } else if (!workloads || seen.size !== kinds.length || Date.now() - lastFull >= 59000) queue();
      }, workloads ? 15000 : 60000);
    }
    function visibility(event: Event) {
      // Chrome can enqueue both transitions before dispatching offline. The
      // stream still crossed a gap even if navigator.onLine is already true.
      const available = event.type !== "offline" && !document.hidden && navigator.onLine;
      if (active === available) return;
      if (!available) return stop();
      start();
      queue("", true); // Reconcile the gap immediately. Keep ordinary invalidations batched.
    }
    if (!document.hidden && navigator.onLine) start();
    document.addEventListener("visibilitychange", visibility);
    window.addEventListener("online", visibility);
    window.addEventListener("offline", visibility);
    return () => {
      stop();
      document.removeEventListener("visibilitychange", visibility);
      window.removeEventListener("online", visibility);
      window.removeEventListener("offline", visibility);
    };
  }, [url, scope, workloads, cadence]);
  return { ...change, scope, sample: cadence?.sample };
}
