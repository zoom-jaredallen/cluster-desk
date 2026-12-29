import { useEffect, useRef, useState, type FormEvent } from "react";
import { Archive, CircleCheck, Clock3, RefreshCw, ShieldCheck } from "lucide-react";
import type {
  WorkloadProtectionOperation,
  WorkloadProtectionReference,
  WorkloadProtectionReport,
  WorkloadProtectionRequest,
  WorkloadProtectionReview,
} from "./api/generated";
import { Drawer } from "./components";
import { requestJSON } from "./json-request";
import { useData } from "./use-data";
import { useVisibleRefresh } from "./use-visible-refresh";
import { IconButton } from "./vm-tool-button";
import "./workload-protection.css";

type Props = { namespace: string; name: string; uid: string; writable: boolean };
type Action = WorkloadProtectionRequest["action"];
const labels: Record<WorkloadProtectionOperation["action"], string> = {
  backup: "Back up now",
  schedule: "Schedule backups",
  suspend: "Suspend schedule",
  verify: "Verify fresh restore",
  restore: "Start private application",
  "scheduled-backup": "Scheduled backup",
};
const states = {
  unknown: "Coverage unknown",
  unprotected: "Unprotected",
  partial: "Partial coverage",
  protected: "Backed up",
};
const policyStates = {
  unknown: "Unknown",
  none: "Unscheduled",
  active: "Scheduled",
  suspended: "Suspended",
  missed: "Missed run",
};
const timestamp = (value?: string) => (value ? new Date(value).toLocaleString() : "None recorded");
const failure = (status: number, detail: string) => new Error(detail || `Protection request failed (${status}).`);
const requestID = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (n) => n.toString(16).padStart(2, "0")).join("");

export function ArchivedDeployments({ namespace, close }: { namespace: string; close: () => void }) {
  const [selected, select] = useState<WorkloadProtectionReference>();
  const directory = useData<WorkloadProtectionReport>(
    `/api/v1/namespaces/${encodeURIComponent(namespace)}/protection`,
    0,
    undefined,
    15000,
  );
  const archived = directory.data?.workloads.filter((row) => row.state === "archived" && row.uid) ?? [];
  return (
    <Drawer title="Archived Deployments" onClose={close}>
      {selected?.uid ? (
        <>
          <button className="deployment-link" onClick={() => select(undefined)}>
            Back to archives
          </button>
          <WorkloadProtection namespace={namespace} name={selected.name} uid={selected.uid} writable />
        </>
      ) : (
        <>
          <p>
            Recover a removed Deployment from a backup you made in <strong>{namespace}</strong>. Live Deployments
            have their own Recovery tab.
          </p>
          {directory.busy && <p role="status">Checking recovery points…</p>}
          {directory.error && <p role="alert">{directory.error}</p>}
          {directory.data?.warnings.map((w) => (
            <p key={w}>{w}</p>
          ))}
          {directory.data && !directory.data.writable && <p>Recovery is unavailable in this session.</p>}
          {directory.data?.writable && !archived.length && !directory.data.warnings.length && (
            <p>No archived Deployments found.</p>
          )}
          <ul className="protection-list">
            {archived.map((ref) => (
              <li key={ref.uid}>
                <button onClick={() => select(ref)}>{ref.name}</button>
                <small>Original UID {ref.uid}</small>
              </li>
            ))}
          </ul>
        </>
      )}
    </Drawer>
  );
}

export function WorkloadProtection(props: Props) {
  return <Protection key={`${props.namespace}/${props.uid}`} {...props} />;
}

function Protection({ namespace, name, uid, writable }: Props) {
  const [revision, reload] = useState(0);
  const [intent, choose] = useState<{ action: Action; point?: WorkloadProtectionOperation }>();
  const [selected, track] = useState<string>();
  const [poll, refresh] = useState(0);
  const root = `/api/v1/namespaces/${encodeURIComponent(namespace)}/protection`;
  const report = useData<WorkloadProtectionReport>(
    uid ? `${root}?${new URLSearchParams({ name, uid })}` : "",
    revision,
    undefined,
    15000,
  );
  const data = report.data?.workload?.uid === uid && report.data?.workload.name === name ? report.data : undefined;
  const tracking =
    selected ?? data?.operations.find((op) => op.state === "running" || op.state === "submitting")?.id;
  const operation = useData<WorkloadProtectionOperation>(
    tracking ? `${root}/operations/${encodeURIComponent(tracking)}` : "",
    poll,
    undefined,
    15000,
  );
  const working =
    tracking && (!operation.data || operation.data.state === "running" || operation.data.state === "submitting");
  useVisibleRefresh(working && !operation.error ? 5000 : 0, () => refresh((n) => n + 1));
  // Operation polling can observe completion before the coverage and policy summary does.
  const refreshed = useRef<string>(undefined);
  useEffect(() => {
    const op = operation.data;
    if (!op || op.id !== tracking || (op.state !== "complete" && op.state !== "failed")) return;
    if (refreshed.current === op.id || data?.operations.some((row) => row.id === op.id && row.state === op.state)) return;
    refreshed.current = op.id;
    reload((n) => n + 1);
  }, [tracking, operation.data, data]);
  const available = writable && data?.writable && !report.busy;
  const actionsBlocked = !available || data?.state === "unknown" || !!data?.backupBlockers.length;
  const operations = data?.operations.map((op) => (operation.data?.id === op.id ? operation.data : op)) || [];
  if (data?.latestBackup && !operations.some((op) => op.id === data.latestBackup?.id))
    operations.push(data.latestBackup);
  if (operation.data && !operations.some((op) => op.id === operation.data?.id)) operations.unshift(operation.data);
  function update() {
    reload((n) => n + 1);
    if (tracking) refresh((n) => n + 1);
  }
  function follow(id: string) {
    track(id);
    reload((n) => n + 1);
    refresh((n) => n + 1);
  }
  return (
    <section className="workload-protection" aria-label="Workload recovery">
      <section className="panel deployment-panel">
        <div className="protection-heading">
          <div>
            <h2>Workload protection</h2>
            <p>
              {namespace} / {name}
            </p>
          </div>
          {data && (
            <strong className="protection-status">
              <ShieldCheck size={16} />
              {states[data.state]}
            </strong>
          )}
          <IconButton name="Refresh protection" icon={<RefreshCw />} onClick={update} disabled={report.busy} />
        </div>
        {report.busy && <p role="status">Checking recovery coverage…</p>}
        {report.error && <p role="alert">{report.error}</p>}
        {!report.busy && !report.error && !data && (
          <p role="alert">The Deployment identity changed. Reopen its workspace.</p>
        )}
        {data && (
          <>
            <div className="protection-facts">
              <dl>
                <dt>
                  <Archive size={16} />
                  Latest off-cluster backup
                </dt>
                <dd>
                  {timestamp(data.latestBackup?.completedAt)}
                  <small>{data.consistency}</small>
                </dd>
              </dl>
              <dl>
                <dt>
                  <CircleCheck size={16} />
                  Latest tested recovery
                </dt>
                <dd>
                  {timestamp(data.latestTested?.completedAt)}
                  <small>
                    {data.latestTested
                      ? "Private HTTP readiness passed"
                      : "Fresh bytes and application readiness required"}
                  </small>
                </dd>
              </dl>
              <dl>
                <dt>
                  <Clock3 size={16} />
                  Backup schedule
                </dt>
                <dd>
                  {policyStates[data.policy.state]}
                  <small>{data.policy.detail}</small>
                </dd>
              </dl>
            </div>
            {data.warnings.map((warning) => (
              <p className="deployment-warning" key={warning}>
                {warning}
              </p>
            ))}
            {!data.writable || !writable ? (
              <p>Protection changes are unavailable for this session or installation.</p>
            ) : (
              <div className="protection-actions">
                <button
                  className="primary"
                  disabled={actionsBlocked || !["none", "suspended"].includes(data.policy.state)}
                  onClick={() => choose({ action: "backup" })}
                >
                  {labels.backup}
                </button>
                <button
                  disabled={actionsBlocked || data.policy.state !== "none"}
                  onClick={() => choose({ action: "schedule" })}
                >
                  {labels.schedule}
                </button>
                {["active", "missed"].includes(data.policy.state) && (
                  <button disabled={!available} onClick={() => choose({ action: "suspend" })}>
                    {labels.suspend}
                  </button>
                )}
              </div>
            )}
            {!!data.backupBlockers.length && (
              <ul>
                {data.backupBlockers.map((reason) => (
                  <li key={reason}>{reason}</li>
                ))}
              </ul>
            )}
            <p>
              Pause application writes or arrange a native export for database consistency. A local snapshot
              provides a separate recovery point.
            </p>
          </>
        )}
      </section>
      {data && (
        <div className="protection-grid">
          <section className="panel deployment-panel">
            <h2>Coverage</h2>
            <Coverage rows={data.covered} />
            {!!data.excluded.length && (
              <>
                <h3>Excluded or supplied separately</h3>
                <Coverage rows={data.excluded} />
              </>
            )}
            {!!data.restoreBlockers.length && (
              <ul>
                {[...new Set(data.restoreBlockers)].map((reason) => (
                  <li key={reason}>{reason}</li>
                ))}
              </ul>
            )}
          </section>
          <section className="panel deployment-panel">
            <h2>Recovery points</h2>
            <p>
              Verify the bytes on fresh storage before starting a private application check. A rehearsal creates no
              Service or public route.
            </p>
            {operation.error && <p role="alert">{operation.error}</p>}
            {operation.data && <p role="status">{operation.data.detail}</p>}
            {!operations.length && <p>No operations recorded.</p>}
            <ul className="protection-list">
              {operations.map((op) => {
                const next = op.action === "verify" ? "restore" : "verify";
                return (
                  <li key={op.id}>
                    <strong>{labels[op.action]}</strong>
                    <span>{op.detail}</span>
                    <small>
                      {timestamp(op.completedAt ?? op.createdAt)}
                      {op.destinationNamespace ? ` · ${op.destinationNamespace}/${op.destinationName}` : ""}
                    </small>
                    {op.snapshot && (
                      <details>
                        <summary>Snapshot and checksum</summary>
                        <small>
                          Snapshot <code>{op.snapshot}</code>
                        </small>
                        <small>
                          Restic tree <code>{op.checksum}</code>
                        </small>
                      </details>
                    )}
                    {op.state === "complete" &&
                      available &&
                      (["backup", "scheduled-backup"].includes(op.action) ||
                        (op.action === "verify" && op.startupEligible)) && (
                        <button onClick={() => choose({ action: next, point: op })}>{labels[next]}</button>
                      )}
                    {(op.state === "running" || op.state === "submitting") && (
                      <button
                        onClick={() => {
                          track(op.id);
                          refresh((n) => n + 1);
                        }}
                      >
                        Check progress
                      </button>
                    )}
                  </li>
                );
              })}
            </ul>
          </section>
        </div>
      )}
      {intent && (
        <ProtectionDrawer
          {...intent}
          {...{ root, name, uid, follow }}
          needsStorage={!!intent.point?.sourceClaim}
          close={() => choose(undefined)}
        />
      )}
    </section>
  );
}

function Coverage({ rows }: { rows: WorkloadProtectionReference[] }) {
  return (
    <ul className="protection-list">
      {rows.map((row) => (
        <li key={row.kind + "/" + row.name}>
          <strong>{row.name}</strong>
          <small>{row.kind}</small>
          {row.detail && <span>{row.detail}</span>}
        </li>
      ))}
    </ul>
  );
}

const frequencies: Record<string, string> = {
  "0 */6 * * *": "Every six hours",
  "0 2 * * *": "Daily at 02:00 UTC",
  "0 2 * * 0": "Sunday at 02:00 UTC",
};

function ProtectionDrawer({
  action,
  point,
  root,
  name,
  uid,
  needsStorage,
  close,
  follow,
}: {
  action: Action;
  point?: WorkloadProtectionOperation;
  root: string;
  name: string;
  uid: string;
  needsStorage: boolean;
  close: () => void;
  follow: (id: string) => void;
}) {
  const [id] = useState(requestID);
  const [review, setReview] = useState<WorkloadProtectionReview & { request: WorkloadProtectionRequest }>();
  const [confirm, type] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [expired, setExpired] = useState(false);
  const deadline = Date.parse(review?.expiresAt ?? "");
  useEffect(() => {
    if (!review) return;
    function checkExpiry() {
      if (!(Date.now() < deadline)) setExpired(true);
    }
    checkExpiry();
    const timer = window.setTimeout(checkExpiry, deadline - Date.now());
    document.addEventListener("visibilitychange", checkExpiry);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", checkExpiry);
    };
  }, [review, deadline]);
  const verb = action === "restore" ? "private startup" : action;
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    if (submitted) return checkOutcome();
    if (review && (expired || !(Date.now() < deadline))) {
      setExpired(true);
      return;
    }
    const data = new FormData(event.currentTarget);
    const value = (key: string) => String(data.get(key) ?? "").trim() || undefined;
    setError("");
    setBusy(true);
    try {
      if (review) {
        if (confirm !== review.confirm) return;
        setSubmitted(true);
        await requestJSON<WorkloadProtectionOperation>(`${root}/apply`, {
          method: "POST",
          body: { requestId: id, reviewId: review.reviewId, confirm },
          failure,
        });
        follow(id);
        close();
      } else {
        const body: WorkloadProtectionRequest = {
          action,
          name,
          uid,
          requestId: id,
          repository: value("repository"),
          schedule: value("schedule"),
          point: point?.id,
          destinationNamespace: point?.action === "verify" ? point.destinationNamespace : value("namespace"),
          destinationName: point?.action === "verify" ? point.destinationName : value("destination"),
          storageClass: value("storage"),
        };
        const result = await requestJSON<WorkloadProtectionReview>(`${root}/review`, { method: "POST", body, failure });
        if (result.operation.id !== id || result.operation.action !== action)
          throw new Error("The review did not match this request. Close and review again.");
        setReview({ ...result, request: body });
      }
    } catch (error) {
      setError(error instanceof Error ? error.message : "Request failed.");
    } finally {
      setBusy(false);
    }
  }
  async function checkOutcome() {
    setBusy(true);
    setError("");
    try {
      const result = await requestJSON<WorkloadProtectionOperation>(`${root}/operations/${id}`, {
        method: "GET",
        failure,
      });
      if (result.id !== id || result.action !== action)
        throw new Error("The receipt did not match this request. Check the submitted request again.");
      if (result.state === "submitting" || result.state === "review") {
        if (expired || !(Date.now() < deadline)) {
          setExpired(true);
          setError(result.detail);
          return;
        }
        setSubmitted(false);
        type("");
        setError(result.detail || "The reviewed request can be submitted again before it expires.");
      } else {
        follow(id);
        close();
      }
    } catch (error) {
      setError(error instanceof Error ? error.message : "Request failed.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer title={labels[action]} onClose={close} dismissible={!busy}>
      {error && <p role="alert">{error}</p>}
      <form className="protection-form" onSubmit={submit}>
        {review ? (
          <>
            <h3>Review changes</h3>
            {review.request.repository && <p>Repository Secret · {review.request.repository}</p>}
            {review.request.schedule && <p>Backup frequency · {frequencies[review.request.schedule]}</p>}
            <ul>
              {review.changes.map((change) => (
                <li key={change}>{change}</li>
              ))}
            </ul>
            <p>{review.recovery}</p>
            {expired ? (
              <p role="alert">Review expired. Inspect the original request before closing and starting a fresh review.</p>
            ) : (
              <p>Review expires at {timestamp(review.expiresAt)}.</p>
            )}
            <label>
              Type {review.confirm} to confirm
              <input value={confirm} readOnly={submitted || busy || expired} onChange={(event) => type(event.target.value)} required autoComplete="off" />
            </label>
          </>
        ) : (
          <>
            {(["backup", "schedule", "verify"] as Action[]).includes(action) && (
              <label>
                Repository Secret
                <input
                  disabled={busy}
                  name="repository"
                  placeholder="desk-repo-default"
                  pattern="desk-repo-[a-z0-9-]+"
                  maxLength={63}
                  required
                />
              </label>
            )}
            {action === "schedule" && (
              <label>
                Backup frequency
                <select name="schedule" disabled={busy}>
                  {Object.entries(frequencies).map(([value, label]) => (
                    <option key={value} value={value}>{label}</option>
                  ))}
                </select>
              </label>
            )}
            {action === "verify" && (
              <>
                <label>
                  Rehearsal namespace
                  <input disabled={busy} name="namespace" placeholder="garden-drill" maxLength={63} required />
                </label>
                <label>
                  Rehearsal name
                  <input disabled={busy} name="destination" placeholder="notes-reader-v2" maxLength={43} required />
                </label>
                {needsStorage && (
                  <label>
                    Fresh claim storage class
                    <input disabled={busy} name="storage" placeholder="local-path" required />
                  </label>
                )}
              </>
            )}
            {action === "restore" && (
              <p>
                Check the private application in {point?.destinationNamespace}/{point?.destinationName}.
              </p>
            )}
            {action === "suspend" && <p>Stop future Jobs. Existing Jobs and recovery points stay in place.</p>}
          </>
        )}
        <div className="protection-actions">
          <button type="button" onClick={close} disabled={busy}>
            Cancel
          </button>
          {submitted ? (
            <button type="submit" className="primary" disabled={busy}>
              Check submitted request
            </button>
          ) : (
            <button className="primary" disabled={busy || expired || (!!review && confirm !== review.confirm)}>
              {review ? "Apply " : "Review "}
              {verb}
            </button>
          )}
        </div>
      </form>
    </Drawer>
  );
}
