import type { VM } from "./model";
import type { Power } from "./vm-operations";
export type State =
  | "Queued"
  | "Sending"
  | "Requested"
  | "Observed"
  | "Skipped"
  | "Rejected"
  | "Unknown";
export type Task = Pick<VM, "namespace" | "name" | "uid" | "instanceUID"> & {
  id: string;
  at: number;
  action: Power | "delete";
  state: State;
  reason?: string;
  finished?: number;
  requested?: number;
};
export const active = (t: Task) =>
  ["Queued", "Sending", "Requested"].includes(t.state);
export function observe(t: Task, rows: VM[], now: number, instancesComplete = true): Task {
  if (t.state !== "Requested" || t.action === "delete") return t;
  const v = rows.find((x) => x.namespace === t.namespace && x.name === t.name);
  if (v && v.uid !== t.uid)
    return {
      ...t,
      state: "Unknown",
      reason: "VM identity changed",
      finished: now,
    };
  const ready = v?.status === "Running" && v.ready === true && !!v.instanceUID;
  const seen =
    v &&
    {
      start: ready,
      stop: instancesComplete && v.status === "Stopped" && !v.instanceUID,
      restart: ready && !!t.instanceUID && v.instanceUID !== t.instanceUID,
      pause: v.status === "Paused" && v.instanceUID === t.instanceUID,
      resume: ready && v.instanceUID === t.instanceUID,
    }[t.action];
  if (seen) return { ...t, state: "Observed", finished: now };
  if (now - (t.requested ?? t.at) > 300000)
    return {
      ...t,
      state: "Unknown",
      reason:
        "Target state was not observed within five minutes. Check Events before retrying.",
      finished: now,
    };
  return t;
}
