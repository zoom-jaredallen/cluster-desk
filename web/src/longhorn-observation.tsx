import { useState, useEffect } from "react";
import type {
  LonghornIntent,
  LonghornRecord as Entry,
  LonghornCollection,
} from "./api/generated";
import { displayCapacity } from "./model";
import { useData } from "./use-data";

function destination(kind: string, request: LonghornIntent) {
  switch (request.action) {
    case "clone":
    case "cloneSnapshot":
    case "restore":
    case "standby":
      return "volumes";
    case "restoreSystem":
      return "systemrestores";
    case "snapshotCRCreate":
      return "snapshots";
    case "replicaRemove":
      return "replicas";
    default:
      return kind;
  }
}
function describe(rows: Entry[], request: LonghornIntent) {
  const { action, values, uid, name } = request;
  const copy = [
    "clone",
    "cloneSnapshot",
    "restore",
    "standby",
    "restoreSystem",
    "snapshotCRCreate",
  ].includes(action);
  const target = copy ? values.name : name;
  const row = rows.find((r) => r.name === target);
  if (!row)
    return action === "delete" || action === "replicaRemove"
      ? "No longer present"
      : "Waiting for resource";
  if (!copy && uid && uid !== row.uid) return "Resource was replaced";
  if (action === "snapshotCRCreate" && row.fields.ownerUID !== uid)
    return "Snapshot owner mismatch";
  if (row.revision === request.revision && !copy)
    return "No change observed yet";
  const f = row.fields;
  if (action === "setting")
    return f.value !== values.value
      ? "Waiting for requested value"
      : f.applied === "true"
        ? "Value applied"
        : "Saved, awaiting application";
  if (action === "expand")
    return (
      "Requested size " +
      displayCapacity(f.size) +
      (f.expansionRequired === "true" ? " · expanding" : "")
    );
  if (action === "node")
    return (
      "Scheduling " + (f.allowScheduling === "true" ? "enabled" : "disabled")
    );
  if (action === "snapshotCRCreate")
    return f.readyToUse === "true" ? "Snapshot ready" : "Snapshot pending";
  return [
    f.state || f.currentState || "New revision observed",
    f.robustness,
    f.progress && f.progress + "%",
  ]
    .filter(Boolean)
    .join(" · ");
}

export function Observation({
  kind,
  requests,
}: {
  kind: string;
  requests: LonghornIntent[];
}) {
  const [tick, bump] = useState(0);
  const observe =
    requests.length &&
    ![
      "upload",
      "download",
      "generate",
      "deploy",
      "snapshotBackup",
      "backupBackingImageCreate",
    ].includes(requests[0].action);
  const key = observe ? destination(kind, requests[0]) : "";
  const report = useData<LonghornCollection>(
    key ? "/api/v1/storage/longhorn-ops/" + key : "",
    tick,
  );
  useEffect(() => {
    if (!key || tick >= 5) return;
    const timer = setTimeout(() => bump((n) => n + 1), 4000);
    return () => clearTimeout(timer);
  }, [key, tick]);
  if (!key) return null;
  return (
    <section aria-label="Observed Longhorn state">
      <div className="lh-row">
        <b>Observed state</b>
        <button
          type="button"
          disabled={report.busy}
          onClick={() => bump((n) => n + 1)}
        >
          Check again
        </button>
      </div>
      {report.data?.state === "available" ? (
        requests.map((r) => (
          <p key={r.name}>
            {r.name} · {describe(report.data!.items, r)}
          </p>
        ))
      ) : (
        <p>
          {report.error || report.data?.message || "Checking provider state…"}
        </p>
      )}
    </section>
  );
}

export function TaskObservation({ ids }: { ids: string[] }) {
  const [tick, bump] = useState(0);
  const result = useData<LonghornCollection>(
    "/api/v1/storage/longhorn-ops/tasks",
    tick,
  );
  const tasks = result.data?.items.filter((t) => ids.includes(t.uid)) ?? [];
  const pending =
    tasks.length < ids.length ||
    tasks.some((t) => ["Submitting", "Pending"].includes(t.fields.state));
  useEffect(() => {
    if (!pending) return;
    const timer = setTimeout(() => bump((n) => n + 1), 5000);
    return () => clearTimeout(timer);
  }, [pending, tick]);
  return (
    <section className="lh-stack" aria-label="Longhorn task status">
      <div className="lh-row">
        <strong>Provider status</strong>
        <button
          type="button"
          disabled={result.busy}
          onClick={() => bump((n) => n + 1)}
        >
          Check again
        </button>
      </div>
      {result.error ? (
        <p role="alert">{result.error}</p>
      ) : !tasks.length ? (
        <p>Checking provider state…</p>
      ) : (
        tasks.map((t) => (
          <div key={t.uid} role="status">
            <b>
              {t.name} · {t.fields.state}
            </b>
            <p>{t.fields.reason}</p>
            {t.fields.commit && (
              <p>
                Flux · {t.fields.flux} ·{" "}
                <code>{t.fields.commit.slice(0, 12)}</code>
              </p>
            )}
          </div>
        ))
      )}
    </section>
  );
}
