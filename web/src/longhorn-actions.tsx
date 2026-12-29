import { reviewExpired, useReviewExpired } from "./use-review-expiry";
import { Observation, TaskObservation } from "./longhorn-observation";
import { useEffect, useRef, useState } from "react";
import type {
  LonghornRecord as Entry,
  LonghornIntent,
  LonghornCommand as Command,
  LonghornCollection,
  StorageChangeResult,
} from "./api/generated";
import { useData, type Result } from "./use-data";
import { displayCapacity, quantityGiB } from "./model";

const base = "/api/v1/storage/longhorn-ops/";
export function useCollection(
  kind: string,
  revision: number,
  { inspect, scope, shared }: {
    inspect?: string;
    scope?: string;
    shared?: Result<LonghornCollection>;
  } = {},
) {
  const path = kind
    ? base + kind + (inspect ? "?" + new URLSearchParams({ inspect }) : "")
    : "";
  const own = useData<LonghornCollection>(
    shared ? "" : path,
    revision,
    scope,
    0,
    kind === "backups" && !inspect,
  );
  const result = shared ?? own;
  const recent = useRef<LonghornCollection | undefined>(undefined);
  useEffect(() => {
    if (
      kind !== "events" ||
      result.status === 401 ||
      result.status === 403 ||
      result.data?.state === "denied"
    )
      recent.current = undefined;
    else if (result.data?.state === "available") recent.current = result.data;
  }, [kind, result.data, result.status]);
  const stale =
    kind === "events" &&
    (!!result.error || result.data?.state === "unavailable") &&
    (!result.status || result.status >= 500)
      ? recent.current
      : undefined;
  const data =
    result.url === path && Array.isArray(result.data?.items)
      ? (stale ?? result.data)
      : stale;
  const complete = data?.state === "available" && !result.error && !stale;
  return {
    kind,
    items: data?.items ?? [],
    commands: complete ? (data.commands ?? []) : [],
    complete,
    observed: data?.observed,
    busy: result.busy,
    problem:
      (stale
        ? "Connection lost. Showing the previous event sample. Retrying automatically."
        : result.error) ||
      data?.message ||
      (!complete && !result.busy && kind
        ? "Longhorn records unavailable."
        : ""),
    status: result.status,
  };
}
export type Collection = ReturnType<typeof useCollection>;
export function title(s: string) {
  return s
    .replace(/^condition\./, "")
    .replace(/([a-z])([A-Z])/g, "$1 $2")
    .replaceAll("-", " ")
    .replace(/^./, (x) => x.toUpperCase());
}
export function size(s?: string | number) {
  return s == null || s === "" ? "Unknown" : displayCapacity(String(s));
}
export function when(s?: string) {
  return s && Number.isFinite(Date.parse(s))
    ? new Date(s).toISOString().slice(0, 19).replace("T", " ") + " UTC"
    : "Unknown";
}
export function nested(
  row: Entry | undefined,
  key: string,
): Record<string, Record<string, string>> {
  try {
    return JSON.parse(row?.fields[key] || "{}");
  } catch {
    return {};
  }
}
export function Facts({ fields }: { fields: Record<string, string> }) {
  return (
    <dl className="lh-facts">
      {Object.entries(fields)
        .filter(([, v]) => v !== "" && v != null)
        .map(([k, v]) => (
          <div key={k}>
            <dt>{title(k)}</dt>
            <dd>
              {/^(size|storageMaximum|storageAvailable|storageReserved|storageScheduled|volumeSize|actualSize|restoreSize|virtualSize|realSize|dataStored)$/.test(
                k,
              ) && /^\d+$/.test(v) ? (
                <span title={v + " bytes"}>{size(v)}</span>
              ) : (
                v
              )}
            </dd>
          </div>
        ))}
    </dl>
  );
}
export function Notice({ data }: { data: Collection }) {
  return data.problem ? (
    <p role="alert" className="lh-message">
      {title(data.kind)} · {data.problem}
    </p>
  ) : data.busy && !data.observed ? (
    <p role="status">Loading {data.kind}…</p>
  ) : null;
}
const hints: Record<string, string> = {
  quantity: "10Gi",
  cron: "0 2 * * *",
  list: "Comma-separated tags",
  names: "Comma-separated names",
  duration: "5m",
  pairs: '{"key":"value"}',
  target: "s3://bucket@region/path",
  path: "/mnt/storage",
};
const defaults: Record<string, string> = {
  dataEngine: "v1",
  accessMode: "rwo",
  concurrency: "1",
  minNumberOfCopies: "1",
  backupMode: "incremental",
  storageReserved: "0",
  retain: "7",
  forceDetach: "false",
  disableFrontend: "false",
  isGroup: "false",
};
function replicaDefault(settings: Collection, engine: string) {
  if (!settings.complete) return "";
  const setting = settings.items.find(
    (r) => r.name === "default-replica-count",
  )?.fields;
  if (setting?.applied !== "true" || !setting.value) return "";
  try {
    const parsed = JSON.parse(setting.value);
    const value = typeof parsed === "object" ? parsed?.[engine] : parsed;
    return (typeof value === "string" || typeof value === "number") &&
      /^[1-9]\d*$/.test(String(value))
      ? String(value)
      : "";
  } catch {
    return "";
  }
}

function reviewValue(key: string, value: string, old?: string) {
  const format = (v: string) => (key === "size" ? displayCapacity(v) : v);
  if (old == null || old === value) return format(value);
  const before = format(old),
    after = format(value);
  if (key === "size" && before === after) {
    const bytes = (raw: string) => {
      const gib = quantityGiB(raw);
      return gib == null
        ? raw
        : Math.ceil(gib * 2 ** 30).toLocaleString() + " bytes";
    };
    return bytes(old) + " → " + bytes(value);
  }
  return before + " → " + (value ? after : "Clear");
}

function inputValue(row: Entry | undefined, cmd: Command, key: string) {
  if (key === "numberOfReplicas") return "";
  if (!row) return defaults[key] ?? "";
  if (key === "name" || key === "size" || key === "image") return "";
  if (key === "replicaCount") return row.fields.numberOfReplicas;
  if (
    ["clone", "cloneSnapshot", "restore", "standby"].includes(cmd.action) &&
    !["numberOfReplicas", "dataEngine", "encrypted", "accessMode"].includes(key)
  )
    return defaults[key] ?? "";
  return row.fields[key] ?? defaults[key] ?? "";
}
function Field({
  field,
  row,
  value,
  set,
}: {
  field: string;
  row?: Entry;
  value: string;
  set: (s: string) => void;
}) {
  const [key, raw] = field.split(":");
  let type = raw.replace(/\?$/, "");
  let options =
    type === "bool"
      ? ["true", "false"]
      : type.includes("|")
        ? type.split("|")
        : [];
  if (key === "value" && row) {
    if (row.fields.options) options = row.fields.options.split(", ");
    else if (row.fields.type === "bool") options = ["true", "false"];
    else if (row.fields.type === "int") type = "int";
    if (row.fields.dataEngineSpecific === "true") {
      options = [];
      type = "text";
    }
  }

  if (
    key === "disk" &&
    row &&
    row.fields.disks &&
    field.endsWith("existingDisk")
  )
    options = Object.keys(nested(row, "disks"));
  const required =
    !raw.endsWith("?") && (key !== "value" || row?.fields.required === "true");
  const numeric = type === "positive" || type === "int";
  return (
    <label>
      <span>
        {key === "name" ? "Name" : title(key)}
        {!required && <small> (optional)</small>}
      </span>
      {options.length ? (
        <select
          value={value}
          required={required}
          onChange={(e) => set(e.target.value)}
        >
          <option value="">Choose…</option>
          {options.map((x) => (
            <option key={x} value={x}>
              {x}
            </option>
          ))}
        </select>
      ) : (
        <input
          value={value}
          type={numeric ? "number" : "text"}
          required={required}
          min={
            key === "value" ? row?.fields.minimum : type === "positive" ? 1 : 0
          }
          max={key === "value" ? row?.fields.maximum : undefined}
          placeholder={hints[type]}
          onChange={(e) => set(e.target.value)}
        />
      )}
    </label>
  );
}
type Outcome = {
  intent: LonghornIntent;
  result?: StorageChangeResult;
  error?: string;
  conflict?: boolean;
};
async function submit(
  kind: string,
  intent: LonghornIntent,
  file?: File,
): Promise<Outcome> {
  try {
    const binary = intent.confirm && intent.action === "upload";
    const res = await fetch(base + kind, {
      method: "POST",
      headers: {
        "Content-Type": binary
          ? "application/octet-stream"
          : "application/json",
        ...(binary ? { "X-ClusterDesk-Longhorn": JSON.stringify(intent) } : {}),
        "X-ClusterDesk-Request": "1",
      },
      body: binary ? file : JSON.stringify(intent),
      redirect: "error",
    });
    if (
      intent.confirm &&
      intent.action === "download" &&
      res.ok &&
      res.headers.get("content-type") === "application/octet-stream"
    ) {
      const blob = await res.blob();
      if (!blob.size || blob.size > 256 * 1024 * 1024)
        throw Error("Invalid file size");
      const url = URL.createObjectURL(blob),
        anchor = document.createElement("a");
      anchor.href = url;
      anchor.download =
        intent.name + (kind === "supportbundles" ? ".zip" : ".img");
      anchor.click();
      setTimeout(() => URL.revokeObjectURL(url), 30000);
      return {
        intent,
        result: {
          name: intent.name,
          namespace: "",
          impact: [],
          state: "accepted",
        },
      };
    }
    const result = await res.json();
    if (!res.ok || result.state !== (intent.confirm ? "accepted" : "review") ||
        (!intent.confirm && (!result.token || !Number.isFinite(result.expires))))
      return {
        intent,
        conflict: res.status === 409,
        error:
          result.error?.message ||
          result.message ||
          "Request rejected. Refresh and check the resource.",
      };
    return { intent, result };
  } catch {
    return {
      intent,
      error:
        "Connection interrupted. Check live state before requesting another review.",
    };
  }
}
function Review({
  kind,
  cmd,
  targets,
  close,
  refresh,
}: {
  kind: string;
  cmd: Command;
  targets: Entry[];
  close: () => void;
  refresh: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const row = targets.length === 1 ? targets[0] : undefined;
  const [name, rename] = useState(
    cmd.create ? (cmd.action === "create" ? "" : kind) : (row?.name ?? ""),
  );
  const [fields, change] = useState<Record<string, string>>(() =>
    Object.fromEntries(
      cmd.fields.map((f) => {
        const key = f.split(":")[0];
        return [key, inputValue(row, cmd, key) ?? ""];
      }),
    ),
  );
  const placement = Object.hasOwn(fields, "numberOfReplicas");
  const settings = useCollection(placement ? "settings" : "", 0);
  const [replicasEdited, editReplicas] = useState(false);
  const count = replicaDefault(settings, fields.dataEngine);
  const valuesForReview =
    placement && !replicasEdited
      ? { ...fields, numberOfReplicas: count }
      : fields;
  const [busy, working] = useState(false),
    [typed, type] = useState(""),
    [results, report] = useState<Outcome[]>([]),
    [done, finish] = useState(false);
  const [file, setFile] = useState<File>();
  const [manifest, setManifest] = useState(row?.fields.fluxManifest ?? "");
  const owner = row?.fields.fluxRelease || row?.fields.fluxOwner;
  const [destinations, renameTarget] = useState<Record<string, string>>({});
  const bulkCopies =
    targets.length > 1 &&
    ["restore", "standby", "clone", "cloneSnapshot"].includes(cmd.action);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const [retryOnly, retry] = useState<string[]>();
  const selected = retryOnly ? targets.filter(target => retryOnly.includes(target.uid)) : targets;
  const accepted = results.some(item => item.result?.state === "accepted");
  const reviewed = results.length > 0;
  const taskIds = results.flatMap((x) =>
    x.result?.taskId ? [x.result.taskId] : [],
  );
  useEffect(() => {
    if (
      done ||
      !row ||
      cmd.action !== "setting" ||
      row.fields.value === fields.value
    )
      return;
    function warn(e: BeforeUnloadEvent) {
      e.preventDefault();
      e.returnValue = true;
    }
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [cmd.action, row, fields.value, done]);
  const valid = results.filter((x) => x.result?.state === "review");
  const phrase = valid.length > 1 ? String(valid.length) : valid[0]?.intent.name;
  const deadline = valid.length ? Math.min(...valid.map(x => x.result?.expires ?? 0)) : undefined;
  const expired = useReviewExpired(deadline);
  const canConfirm = valid.length > 0 && !expired && (!cmd.destructive || typed === phrase);
  useEffect(() => {
    const modal = ref.current!;
    modal.showModal();
    return () => modal.close();
  }, []);
  function dismiss() {
    if (
      done ||
      cmd.action !== "setting" ||
      fields.value === row?.fields.value ||
      window.confirm("Discard unsaved setting changes?")
    )
      close();
  }
  async function run() {
    working(true);
    const values = Object.fromEntries(
      Object.entries(valuesForReview).filter(
        ([k, v]) =>
          v !== "" ||
          k === "value" ||
          ((k === "tags" || k === "groups") && !!row?.fields[k]),
      ),
    );
    const updates: Outcome[] = [];
    if (!reviewed) {
      for (const target of targets.length ? selected : [undefined]) {
        if (!mounted.current) return;
        updates.push(
          await submit(kind, {
            name: target?.name ?? name,
            uid: target?.uid ?? "",
            revision: target?.revision ?? "",
            action: cmd.action,
            ...(owner ? { manifest } : {}),
            values:
              bulkCopies && target
                ? { ...values, name: destinations[target.uid] }
                : values,
          }),
        );
      }
    } else {
      for (const item of results) {
        if (!mounted.current) return;
        const { intent, result } = item;
        if (!result?.token || !result.expires) {
          updates.push(item);
          continue;
        }
        // Earlier rows may have taken the remainder of this review window.
        if (reviewExpired(result.expires)) {
          updates.push({ intent, error: "Review expired before submission. Review this row again." });
          continue;
        }
        updates.push(
          await submit(
            kind,
            {
              ...intent,
              confirm: {
                name: intent.name,
                token: result.token,
                expires: result.expires,
              },
            },
            file,
          ),
        );
      }
      // A conflict is a definite rejection. Keep the draft editable when
      // nothing was accepted and no submission has an uncertain outcome.
      finish(updates.some(x => x.intent.confirm && !x.conflict));
      if (updates.some(x => x.result?.state === "accepted")) {
        window.dispatchEvent(
          new CustomEvent("clusterdesk:longhorn-tasks", {
            detail: updates.flatMap((x) =>
              x.result?.taskId ? [x.result.taskId] : [],
            ),
          }),
        );
      }
      refresh();
    }
    report(updates);
    working(false);
  }
  return (
    <dialog
      ref={ref}
      className="lh-dialog"
      aria-labelledby="lh-action"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) dismiss();
      }}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (
            bulkCopies &&
            !reviewed &&
            new Set(selected.map(target => destinations[target.uid])).size !== selected.length
          ) {
            window.alert("Choose a different volume name for each source.");
            return;
          }
          if (
            !busy &&
            !done &&
            (!reviewed || (canConfirm && !reviewExpired(deadline)))
          )
            void run();
        }}
      >
        <header>
          <h2 id="lh-action">{cmd.title}</h2>
          <p>{selected.length > 1 ? selected.length + " selected" : selected[0]?.name ?? name}</p>
        </header>
        <div className="lh-scroll lh-stack">
          <p className={cmd.destructive ? "lh-warn" : "lh-note"}>
            {cmd.impact}
          </p>
          {!reviewed ? (
            <fieldset className="lh-form" disabled={busy}>
              {owner && (
                <label>
                  Flux manifest for {owner}
                  <input
                    required
                    readOnly={!!row?.fields.fluxManifest}
                    value={manifest}
                    placeholder="Relative to the Kustomization root"
                    onChange={(e) => setManifest(e.target.value)}
                  />
                </label>
              )}
              {cmd.action === "create" && (
                <label>
                  Resource name
                  <input
                    required
                    value={name}
                    onChange={(e) => rename(e.target.value)}
                  />
                </label>
              )}
              {cmd.fields.map((field) => {
                const k = field.split(":")[0];
                if (bulkCopies && k === "name")
                  return selected
                    .map((target) => (
                      <label key={target.uid}>
                        New volume for {target.name}
                        <input
                          required
                          value={destinations[target.uid] ?? ""}
                          onChange={(e) =>
                            renameTarget({
                              ...destinations,
                              [target.uid]: e.target.value,
                            })
                          }
                        />
                      </label>
                    ));
                if (cmd.action === "upload" && k === "bytes")
                  return (
                    <label key={k}>
                      Image file{" "}
                      <input
                        type="file"
                        required={!file}
                        onChange={(e) => {
                          const selected = e.target.files?.[0];
                          setFile(selected);
                          change({
                            ...fields,
                            bytes: String(selected?.size ?? 0),
                          });
                        }}
                      />
                      {file?.name}
                    </label>
                  );
                if (
                  k === "value" &&
                  row?.fields.dataEngineSpecific === "true"
                ) {
                  const values = nested(
                    { ...row, fields },
                    "value",
                  ) as unknown as Record<string, string>;
                  if (Object.keys(values).length)
                    return Object.entries(values).map(([engine, value]) => (
                      <label key={engine}>
                        {engine}
                        <input
                          required
                          value={value}
                          onChange={(e) =>
                            change({
                              ...fields,
                              value: JSON.stringify({
                                ...values,
                                [engine]: e.target.value,
                              }),
                            })
                          }
                        />
                      </label>
                    ));
                }
                if (k === "parameters" && kind === "backingimages")
                  return (
                    <ImageParameters
                      key={fields.sourceType}
                      source={fields.sourceType}
                      raw={fields.parameters}
                      update={(parameters) => change({ ...fields, parameters })}
                    />
                  );
                return (
                  <Field
                    key={k}
                    field={
                      k === "disk" && cmd.action !== "addDisk"
                        ? "disk:existingDisk"
                        : field
                    }
                    row={row}
                    value={valuesForReview[k]}
                    set={(v) => {
                      if (k === "numberOfReplicas") editReplicas(true);
                      if (k === "sourceType") {
                        change({ ...fields, sourceType: v, parameters: "" });
                      } else if (k === "disk" && row && cmd.action === "disk") {
                        const disk = nested(row, "disks")[v];
                        change({
                          ...fields,
                          ...Object.fromEntries(
                            Object.keys(fields).map((key) => [
                              key,
                              disk?.[key] ?? "",
                            ]),
                          ),
                          disk: v,
                        });
                      } else change({ ...fields, [k]: v });
                    }}
                  />
                );
              })}
              {placement && !replicasEdited && !count && (
                <p role="status">
                  {settings.busy
                    ? "Checking the replica default…"
                    : "No applied replica default available. Enter a replica count."}
                </p>
              )}
              {selected.length > 1 && (
                <p>{selected.map((r) => r.name).join(", ")}</p>
              )}
            </fieldset>
          ) : (
            <>
              {valid.length > 0 && expired && !busy && (
                <p role="alert">This review expired. Choose Edit and review the change again.</p>
              )}
              {valid.length > 0 && !expired && (
                <>
                  <strong>
                    {valid.length} ready for confirmation in{" "}
                    {valid[0].result?.namespace}
                  </strong>
                  <Facts
                    fields={Object.fromEntries(
                      Object.entries(valid[0].intent.values).map(([k, v]) => [
                        k,
                        reviewValue(k, v, row?.fields[k]),
                      ]),
                    )}
                  />
                </>
              )}
              {results.map((x) => (
                <p key={x.intent.name} role={x.error ? "alert" : "status"}>
                  <b>{x.intent.name}</b>{" "}
                  {x.intent.values.name && "→ " + x.intent.values.name} ·{" "}
                  {x.error || x.result?.state}
                  {x.result?.impact?.slice(1).map((line) =>
                    cmd.action === "revealBackupURL" ? (
                      <input
                        key={line}
                        aria-label="Backup URL"
                        readOnly
                        value={line}
                        onFocus={(e) => e.currentTarget.select()}
                      />
                    ) : (
                      <span
                        key={line}
                        style={{ display: "block", overflowWrap: "anywhere" }}
                      >
                        {line}
                      </span>
                    ),
                  )}
                  {x.result?.name &&
                    x.result.name !== x.intent.name &&
                    " · " + x.result.name}
                </p>
              ))}
              {done && accepted &&
                cmd.action !== "revealBackupURL" &&
                (taskIds.length ? (
                  <TaskObservation ids={taskIds} />
                ) : (
                  <Observation
                    kind={kind}
                    requests={results
                      .filter((r) => r.result?.state === "accepted")
                      .map((r) => r.intent)}
                  />
                ))}
              {done ? (
                !accepted || cmd.action === "revealBackupURL" ? null : (
                  <p>
                    Follow progress in Recent tasks. Check recovered data before
                    switching workloads.
                  </p>
                )
              ) : (
                cmd.destructive &&
                valid.length > 0 && !expired && (
                  <label>
                    <span>
                      Type <b>{phrase}</b> to confirm
                    </span>
                    <input
                      required
                      autoComplete="off"
                      value={typed}
                      onChange={(e) => type(e.target.value)}
                    />
                  </label>
                )
              )}
            </>
          )}
        </div>
        <footer>
          <button disabled={busy} type="button" onClick={dismiss}>
            {done ? "Close" : "Cancel"}
          </button>
          {done &&
            targets.length > 1 &&
            results.some((x) => x.error && !x.intent.confirm) && (
              <button
                type="button"
                onClick={() => {
                  retry(
                    results
                      .filter((x) => x.error && !x.intent.confirm)
                      .map((x) => x.intent.uid),
                  );
                  finish(false);
                  report([]);
                  type("");
                }}
              >
                Review excluded rows
              </button>
            )}
          {reviewed && !done && (
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                report([]);
                type("");
              }}
            >
              Edit
            </button>
          )}
          {results.some((x) => x.conflict) && (
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                close();
                refresh();
              }}
            >
              Refresh inventory
            </button>
          )}
          {!done && (!reviewed || valid.length > 0) && (
            <button
              className="primary"
              disabled={busy || (reviewed && !canConfirm)}
            >
              {busy
                ? "Working…"
                : reviewed
                  ? "Confirm " +
                    valid.length +
                    " request" +
                    (valid.length === 1 ? "" : "s")
                  : "Review change"}
            </button>
          )}
        </footer>
      </form>
    </dialog>
  );
}
export function Actions({
  data,
  rows = [],
  refresh,
}: {
  data: Collection;
  rows?: Entry[];
  refresh: () => void;
}) {
  const [active, open] = useState<{ cmd: Command; targets: Entry[] }>();
  const commands = data.commands.filter(
    (c) =>
      c.create === (rows.length === 0) &&
      !rows.some(
        (r) =>
          (r.managed && !r.fields.fluxOwner) ||
          ((r.fields.fluxOwner || r.fields.fluxRelease) &&
            (rows.length !== 1 ||
              !(
                c.action.startsWith("update") ||
                [
                  "setting",
                  "edit",
                  "node",
                  "disk",
                  "addDisk",
                  "removeDisk",
                  "offlineReplicaRebuilding",
                ].includes(c.action)
              ))) ||
          (c.action === "upload" && r.fields.sourceType !== "upload") ||
          (c.action === "download" &&
            data.kind === "supportbundles" &&
            r.fields.state !== "ReadyForDownload") ||
          (["restore", "standby", "revealBackupURL"].includes(c.action) &&
            r.fields.state !== "Completed") ||
          (c.action === "setting" && r.fields.value == null) ||
          (data.kind === "settings" && r.fields.readOnly !== "false"),
      ) &&
      (rows.length < 2 ||
        ((!c.fields.some((f) => f.startsWith("name:")) ||
          [
            "restore",
            "standby",
            "clone",
            "cloneSnapshot",
            "recurringJobAdd",
            "recurringJobDelete",
          ].includes(c.action)) &&
          ![
            "revealBackupURL",
            "disk",
            "addDisk",
            "removeDisk",
            "edit",
            "setting",
            "backupTargetUpdate",
            "salvage",
            "upload",
            "download",
          ].includes(c.action))),
  );
  return (
    <>
      {commands.length === 1 ? (
        <button onClick={() => open({ cmd: commands[0], targets: rows })}>
          {commands[0].title}
        </button>
      ) : commands.length > 1 ? (
        <select
          aria-label="Longhorn actions"
          value=""
          onChange={(e) => {
            const cmd = commands.find((c) => c.action === e.target.value);
            if (cmd) open({ cmd, targets: rows });
          }}
        >
          <option value="">
            Actions{rows.length > 1 ? " (" + rows.length + ")" : ""}
          </option>
          {commands.map((c) => (
            <option value={c.action} key={c.action}>
              {c.title}
            </option>
          ))}
        </select>
      ) : null}
      {active && (
        <Review
          kind={data.kind}
          {...active}
          refresh={refresh}
          close={() => open(undefined)}
        />
      )}
    </>
  );
}

function ImageParameters({
  source,
  raw,
  update,
}: {
  source: string;
  raw: string;
  update: (s: string) => void;
}) {
  if (!source || source === "upload") return null;
  const fields: Record<string, string> = JSON.parse(raw || "{}");
  const keys =
    source === "download"
      ? ["url"]
      : source === "export-from-volume"
        ? ["volume-name", "export-type"]
        : ["backing-image", "encryption", "secret", "secret-namespace"];
  return (
    <>
      {keys.map((key) => {
        const options =
          key === "export-type"
            ? ["raw", "qcow2"]
            : key === "encryption"
              ? ["ignore", "encrypt", "decrypt"]
              : [];
        const set = (v: string) => {
          if (v) fields[key] = v;
          else delete fields[key];
          update(JSON.stringify(fields));
        };
        return (
          <label key={key}>
            {key === "url" ? "HTTPS source URL" : title(key)}
            {options.length ? (
              <select
                value={fields[key] ?? ""}
                required
                onChange={(e) => set(e.target.value)}
              >
                <option value="">Choose…</option>
                {options.map((v) => (
                  <option key={v}>{v}</option>
                ))}
              </select>
            ) : (
              <input
                value={fields[key] ?? ""}
                required={!key.startsWith("secret")}
                type={key === "url" ? "url" : "text"}
                onChange={(e) => set(e.target.value)}
              />
            )}
          </label>
        );
      })}
    </>
  );
}
