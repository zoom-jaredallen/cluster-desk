import { useEffect, useState } from "react";
import type { ModuleList, Snapshot } from "./model";

const kinds = ["Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob", "Pod"];

export function mergeInventory(old: Snapshot, next: Snapshot, section: string) {
  if (old.warnings.length || next.warnings.length) return undefined;
  return section === "disks"
    ? { ...old, disks: next.disks, boundStorage: next.boundStorage }
    : { ...old, nodes: next.nodes, vms: next.vms };
}

export function mergeWorkloads(old: ModuleList, next: ModuleList, kind: string) {
  if (old.warnings.length || next.warnings.length ||
      next.items.some(row => row.kind !== kind)) return undefined;
  const items = old.items.filter(row => row.kind !== kind).concat(next.items);
  const key = (row: ModuleList["items"][number]) => `${row.namespace}/${row.kind}/${row.name}`;
  items.sort((a, b) => key(a) < key(b) ? -1 : key(a) > key(b) ? 1 : 0);
  return { ...old, items };
}

// A full read is the recovery path for gaps, mixed batches and unknown keys.
// Workload polling only backs off once all six watches have bootstrapped.
export function useInventoryEvents(url: string, workloads = false, pollOnly = false) {
  const [change, setChange] = useState({ revision: 0, filter: "" });
  useEffect(() => {
    if (!url) return;
    let stream: EventSource | undefined, timer: number | undefined;
    const pending = new Set<string>();
    const seen = new Set<string>();
    let lastFull = Date.now();
    let lastRead = 0;
    function queue(filter = "") {
      if (document.hidden) return;
      pending.add(filter);
      if (timer !== undefined) return;
      timer = window.setTimeout(() => {
        timer = undefined;
        const filter = pending.size === 1 ? [...pending][0] : "";
        pending.clear();
        lastRead = Date.now();
        if (!filter) lastFull = lastRead;
        if (!document.hidden) setChange(old => ({ revision: old.revision + 1, filter }));
      }, workloads ? Math.max(700, 5000 - (Date.now() - lastRead)) : 700);
    }
    function connect() {
      stream?.close();
      seen.clear();
      if (document.hidden || !navigator.onLine || pollOnly) return;
      stream = new EventSource(url);
      let reconnecting = false;
      stream.onopen = () => {
        if (reconnecting) queue();
        reconnecting = false;
      };
      stream.onerror = () => {
        seen.clear();
        reconnecting = true;
      };
      stream.addEventListener("invalidate", (event) => {
        try {
          const keys: unknown = JSON.parse(event.data).resources;
          if (!Array.isArray(keys) || !keys.length) return queue();
          for (const key of keys) {
            if (workloads && kinds.includes(key)) {
              seen.add(key);
              queue(key);
            } else if (!workloads && ["nodes", "vms", "disks"].includes(key)) {
              queue(key === "disks" ? "disks" : "compute");
            } else queue();
          }
        } catch { queue(); }
      });
    }
    function visibility() {
      window.clearTimeout(timer);
      timer = undefined;
      pending.clear();
      lastRead = 0;
      connect();
      if (navigator.onLine) queue();
    }
    connect();
    const interval = window.setInterval(() => {
      if (navigator.onLine && (!workloads || seen.size !== kinds.length || Date.now() - lastFull >= 59000)) queue();
    }, workloads ? 15000 : 60000);
    document.addEventListener("visibilitychange", visibility);
    window.addEventListener("online", visibility);
    window.addEventListener("offline", visibility);
    return () => {
      stream?.close();
      window.clearInterval(interval);
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", visibility);
      window.removeEventListener("online", visibility);
      window.removeEventListener("offline", visibility);
    };
  }, [url, workloads, pollOnly]);
  return change;
}
