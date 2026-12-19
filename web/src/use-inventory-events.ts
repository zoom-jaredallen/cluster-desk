import { useEffect, useState } from "react";
import type { ModuleList, Snapshot } from "./model";

const kinds = ["Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob", "Pod"];

// Only optional failures in the untouched section survive a partial refresh.
// Older servers omit warningDetails. Do not parse localized messages.
export function canRefreshSection(old: Snapshot, section: string) {
  if (section !== "disks" && section !== "compute") return false;
  const details = old.warningDetails ?? [];
  const other = section === "disks" ? "compute" : "disks";
  return Array.isArray(details) && details.length === old.warnings.length &&
    details.every((w, i) => w?.section === other &&
      (w.cause === "missing" || w.cause === "unavailable") &&
      w.message === old.warnings[i]);
}

export function mergeInventory(old: Snapshot, next: Snapshot, section: string) {
  if (!canRefreshSection(old, section) || next.warnings.length || next.warningDetails?.length) return undefined;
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
export function useInventoryEvents(url: string, scope: string, workloads = false, pollOnly = false) {
  const [change, setChange] = useState({ revision: 0, filter: "" });
  useEffect(() => {
    if (!url) return;
    let stream: EventSource | undefined, timer: number | undefined;
    let interval: number | undefined;
    let active = false;
    const pending = new Set<string>();
    const seen = new Set<string>();
    let lastFull = Date.now();
    let lastRead = 0;
    function queue(filter = "") {
      if (!active) return;
      pending.add(filter);
      if (timer !== undefined) return;
      timer = window.setTimeout(() => {
        timer = undefined;
        const filter = pending.size === 1 ? [...pending][0] : "";
        pending.clear();
        lastRead = Date.now();
        if (!filter) lastFull = lastRead;
        if (active) setChange(old => ({ revision: old.revision + 1, filter }));
      }, workloads ? Math.max(700, 5000 - (Date.now() - lastRead)) : 700);
    }
    function connect() {
      if (pollOnly) return;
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
              queue(key === "disks" ? "disks" : "compute");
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
      pending.clear();
      seen.clear();
      lastRead = 0;
    }
    function start() {
      active = true;
      connect();
      interval = window.setInterval(() => {
        if (!workloads || seen.size !== kinds.length || Date.now() - lastFull >= 59000) queue();
      }, workloads ? 15000 : 60000);
    }
    function visibility() {
      const available = !document.hidden && navigator.onLine;
      if (active === available) return;
      if (!available) return stop();
      start();
      queue(); // Reconcile changes missed during the gap before accepting partial updates.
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
  }, [url, scope, workloads, pollOnly]);
  return { ...change, scope };
}
