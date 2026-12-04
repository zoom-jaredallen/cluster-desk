import { useEffect, useSyncExternalStore } from "react";
import type { SGInterface } from "./api/generated";

// Operator observations are intentionally local to this page session. A new
// observation key is issued when a launcher, peer or policy revision changes.
type Result = { outcome: "Verified" | "Failed"; at: number };
const lifetime = 60 * 60 * 1000;
let records = new Map<string, Result>();
const listeners = new Set<() => void>();
function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}
function record(key: string, result?: Result) {
  records = new Map(records);
  if (result) records.set(key, result);
  else records.delete(key);
  for (const listener of listeners) listener();
}
export function useEvidence() {
  const current = useSyncExternalStore(subscribe, () => records);
  useEffect(() => {
    if (!current.size) return;
    const expires = Math.min(
      ...Array.from(current.values(), (v) => v.at + lifetime),
    );
    const timer = setTimeout(
      () => {
        for (const [key, v] of records)
          if (v.at + lifetime <= Date.now()) record(key);
      },
      Math.max(1, expires - Date.now()),
    );
    return () => clearTimeout(timer);
  }, [current]);
  const result = (n: SGInterface) =>
    n.enforcement === "Policy applied" && n.observation
      ? current.get(n.observation)
      : undefined;
  return {
    result,
    label: (n: SGInterface) => result(n)?.outcome || n.enforcement || n.status,
  };
}
export function Evidence({ nic }: { nic: SGInterface }) {
  const { result } = useEvidence(),
    value = result(nic),
    key = nic.observation;
  if (!key || nic.enforcement !== "Policy applied") return null;
  return (
    <section className="sg-stack traffic-check">
      <h3>Guest traffic check</h3>
      <p>
        Record the result only after testing the expected allowed and denied
        traffic on this interface. This is a manual observation in this tab. It
        expires after one hour, on reload or when refreshed inventory changes
        the observation.
      </p>
      {value && (
        <p role="status">
          You recorded {value.outcome.toLowerCase()} traffic checks at{" "}
          {new Date(value.at).toLocaleTimeString()}.
        </p>
      )}
      <div className="sg-actions">
        <button
          onClick={() => record(key, { outcome: "Verified", at: Date.now() })}
        >
          Record passed check
        </button>
        <button
          onClick={() => record(key, { outcome: "Failed", at: Date.now() })}
        >
          Record failed check
        </button>
        {value && <button onClick={() => record(key)}>Clear result</button>}
      </div>
    </section>
  );
}
