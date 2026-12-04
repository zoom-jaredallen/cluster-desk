import { useEffect, useState, useSyncExternalStore } from "react";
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
export function useEvidence(rows: SGInterface[] = []) {
  const [, wake] = useState(0);
  const now = Date.now();
  let expiry = Infinity;
  for (const n of rows) {
    const at = (n.verification?.expires || 0) * 1000;
    if (at > now) expiry = Math.min(expiry, at);
  }
  useEffect(() => {
    if (!Number.isFinite(expiry)) return;
    const timer = setTimeout(
      () => wake((v) => v + 1),
      Math.max(1, expiry - Date.now()),
    );
    return () => clearTimeout(timer);
  }, [expiry]);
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
      ? n.verification && n.verification.expires * 1000 > Date.now()
        ? n.verification
        : current.get(n.observation)
      : undefined;
  return {
    result,
    label: (n: SGInterface) => result(n)?.outcome || n.enforcement || n.status,
  };
}
export function Evidence({ nic }: { nic: SGInterface }) {
  const { result } = useEvidence([nic]),
    value = result(nic),
    key = nic.observation;
  if (!key || nic.enforcement !== "Policy applied") return null;
  if (value && "source" in value)
    return (
      <section className="sg-stack traffic-check">
        <h3>Automated traffic check · {value.outcome}</h3>
        <strong>{value.source}</strong>
        <dl>
          <dt>Expected replies received</dt>
          <dd>
            {value.replies} / {value.allowed}
          </dd>
          <dt>Unexpected replies</dt>
          <dd>
            {value.unexpected} / {value.denied}
          </dd>
        </dl>
        <small>
          Observed {new Date(value.at * 1000).toLocaleString()} · Expires{" "}
          {new Date(value.expires * 1000).toLocaleTimeString()}
        </small>
        <p>
          This result covers the reported checks for the current interface
          revision.
        </p>
      </section>
    );
  return (
    <section className="sg-stack traffic-check">
      <h3>Guest traffic check</h3>
      <p>
        No current automated report matches this interface. Record a manual
        result only after testing the expected allowed and denied traffic on
        this interface. This is a manual observation in this tab. It expires
        after one hour, on reload or when refreshed inventory changes the
        observation.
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
