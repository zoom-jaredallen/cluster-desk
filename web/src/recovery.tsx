import { requestJSON, sendChange } from "./json-request";
import { PermissionButton } from "./permission-button";
import {
  RecoveryDiskEvidence,
  SnapshotDiskEvidence,
  useRecoveryDisks,
} from "./recovery-disks";
import { SnapshotActions } from "./snapshot-review";
import { useEffect, useState } from "react";
import type { RecoveryRequest, VM, VMRecovery } from "./api/generated";
import { Status } from "./components";
import "./recovery.css";

type Props = { vm: VM; writable: boolean; admin: boolean };
type Selection = Omit<RecoveryRequest, "name">;
const titles = { snapshot: "Snapshot", clone: "Clone", restore: "Restore" };
const submitLabels = {
  snapshot: "Create snapshot",
  clone: "Create clone",
  restore: "Restore snapshot",
};

async function request(
  url: string,
  uid: string,
  change?: RecoveryRequest,
  signal?: AbortSignal,
) {
  const options = {
    vmUID: uid, signal,
    failure: (status: number, message: string) => Error(message || `Recovery request failed (${status})`),
  };
  if (change) {
    await sendChange(url, { ...options, method: "POST", body: change });
    return;
  }
  return requestJSON<VMRecovery>(url, { ...options, method: "GET" });
}

export function Recovery({ vm, writable, admin }: Props) {
  const [open, setOpen] = useState(false);
  if (!vm.uid) return null;
  return (
    <details
      className="vm-recovery"
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>Snapshots and clones</summary>
      {open && (
        <RecoveryPanel key={vm.uid} vm={vm} writable={writable} admin={admin} />
      )}
    </details>
  );
}

function RecoveryPanel({ vm, writable, admin }: Props) {
  const url = `/api/v1/namespaces/${encodeURIComponent(vm.namespace)}/vms/${encodeURIComponent(vm.name)}/recovery`;
  const [report, setReport] = useState<VMRecovery>();
  const [revision, refresh] = useState(0);
  const [loadError, setLoadError] = useState("");
  const [choice, choose] = useState<Selection>();
  const [name, setName] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [acknowledged, setAcknowledged] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    async function read() {
      try {
        if (!document.hidden) {
          const data = await request(
            url,
            vm.uid,
            undefined,
            controller.signal,
          );
          if (data && !controller.signal.aborted) {
            setReport(data);
            setLoadError("");
          }
        }
      } catch (e) {
        if (!controller.signal.aborted) {
          setReport(undefined);
          setLoadError(
            e instanceof Error ? e.message : "Could not load recovery status",
          );
        }
      } finally {
        if (!controller.signal.aborted) timer = window.setTimeout(read, 10000);
      }
    }
    void read();
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [url, vm.uid, revision]);

  function select(next?: Selection) {
    choose(next);
    setName("");
    setAcknowledged("");
    setError("");
    setNotice("");
  }
  async function submit() {
    if (!choice || saving || (!snapshot && !copyReady)) return;
    setSaving(true);
    setError("");
    try {
      await request(url, vm.uid, { ...choice, name });
      select();
      setNotice(`Request accepted for ${name}. Check its status below.`);
      refresh((v) => v + 1);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not submit the request");
    } finally {
      setSaving(false);
    }
  }
  const snapshot = choice?.action === "snapshot";
  const ready =
    report?.operations.filter((o) => o.action === "snapshot" && o.restorable) ??
    [];
  const source = ready.find(
    (o) => o.uid === choice?.snapshotUID && o.name === choice.snapshot,
  );
  const diskEvidence = useRecoveryDisks(url, vm.uid, source, revision);
  const reviewKey = `${source?.uid}/${revision}`;
  const needsAcknowledgement =
    !!source && diskEvidence.report?.coverage !== "complete";
  // Clones and restores share the destination VM name, even across snapshots.
  const pending = !snapshot && name && report?.operations.find(
    (op) => op.action !== "snapshot" && (op.target || op.name) === name &&
      op.phase !== "Failed" && op.phase !== "Succeeded",
  );
  const copyReady =
    !pending &&
    !!source &&
    !diskEvidence.loading &&
    !diskEvidence.stale &&
    !diskEvidence.report?.copyBlockReason &&
    (!needsAcknowledgement || acknowledged === reviewKey);
  const sameTarget = !snapshot && name === vm.name;
  return (
    <>
      <div className="recovery-controls">
        {writable && report && !choice && (
          <>
            <PermissionButton
              namespace={vm.namespace}
              permission="snapshot"
              disabled={!!report.snapshotIssue}
              onClick={() => select({ action: "snapshot" })}
            >
              Take snapshot
            </PermissionButton>
            <PermissionButton
              namespace={vm.namespace}
              permission="clone"
              disabled={!!report.cloneIssue || !!report.snapshotIssue}
              onClick={() => select({ action: "clone" })}
            >
              Clone VM
            </PermissionButton>
          </>
        )}
        <button className="text" onClick={() => refresh((v) => v + 1)}>
          Refresh status
        </button>
      </div>
      {loadError && (
        <p role="alert" className="error">
          {loadError}
        </p>
      )}
      {!report && !loadError && <p role="status">Loading recovery status…</p>}
      {report?.snapshotIssue && <p>Snapshots · {report.snapshotIssue}</p>}
      {report?.cloneIssue && <p>Clones and restores · {report.cloneIssue}</p>}
      {writable && choice && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
        >
          {choice.action === "clone" && (
            <label className="field">
              Source snapshot
              <select
                required
                disabled={saving}
                value={source?.uid ?? ""}
                onChange={(e) => {
                  const selected = ready.find((o) => o.uid === e.target.value);
                  setAcknowledged("");
                  choose({
                    action: "clone",
                    snapshot: selected?.name,
                    snapshotUID: selected?.uid,
                  });
                }}
              >
                <option value="">Select a ready snapshot</option>
                {ready.map((o) => (
                  <option key={o.uid} value={o.uid}>
                    {o.name}
                  </option>
                ))}
              </select>
            </label>
          )}
          <p>
            {snapshot
              ? "Capture the VM configuration and supported volumes. Check which disks were included before restoring."
              : source
                ? `Create a separate VM in ${vm.namespace} from ${source.name}. Keep this snapshot until you verify the new disks. Review guest identity and networking before running both copies.`
                : choice.action === "clone"
                  ? "For a current copy, cancel and take a fresh snapshot first. Select it once it is ready."
                  : "The selected snapshot is no longer ready. Refresh recovery status and select it again."}
          </p>
          <label className="field">
            {snapshot ? "Snapshot name" : "New VM name"}
            <input
              autoFocus
              required
              maxLength={63}
              pattern={"[a-z0-9]([a-z0-9\\-]*[a-z0-9])?"}
              title="Use lowercase letters, digits and internal hyphens"
              value={name}
              disabled={saving}
              onChange={(e) => {
                setName(e.target.value);
                setError("");
              }}
            />
          </label>
          {source && <RecoveryDiskEvidence evidence={diskEvidence} />}
          {source &&
            needsAcknowledgement &&
            !diskEvidence.loading &&
            !diskEvidence.stale &&
            !diskEvidence.report?.copyBlockReason && (
              <label className="snapshot-consent">
                <input
                  type="checkbox"
                  required
                  disabled={saving}
                  checked={acknowledged === reviewKey}
                  onChange={(event) =>
                    setAcknowledged(event.target.checked ? reviewKey : "")
                  }
                />
                I reviewed the disk coverage and accept that some disk data may
                be missing.
              </label>
            )}
          {sameTarget && <p>Choose a different VM name.</p>}
          {pending && (
            <p role="status">
              A copy to {name} is already in progress. Check its status below or choose a different name.
            </p>
          )}
          {error && !pending && (
            <p className="error" role="alert">
              {error}
            </p>
          )}
          <div className="recovery-controls">
            <PermissionButton
              namespace={vm.namespace}
              permission={choice.action === "snapshot" ? "snapshot" : "clone"}
              type="submit"
              className="primary"
              disabled={
                saving ||
                !name ||
                sameTarget ||
                !report ||
                (!snapshot && !copyReady)
              }
            >
              {saving ? "Submitting…" : submitLabels[choice.action]}
            </PermissionButton>
            <button type="button" disabled={saving} onClick={() => select()}>
              Cancel
            </button>
          </div>
        </form>
      )}
      {notice && <p role="status">{notice}</p>}
      {report &&
        !report.operations.length &&
        !report.snapshotIssue &&
        !report.cloneIssue && <p>No snapshots or copy requests for this VM.</p>}
      {report?.operations.map((op) => (
        <article key={op.uid}>
          <div className="recovery-controls">
            <strong>
              {titles[op.action]} · {op.target || op.name}
            </strong>
            <Status value={op.phase} />
          </div>
          {op.created && <small>{new Date(op.created).toLocaleString()}</small>}
          {op.snapshot && (
            <small>
              From snapshot {op.snapshot}. Verify the copied disks before
              removing this snapshot.
            </small>
          )}
          {op.message && <small>{op.message}</small>}
          {!!op.includedVolumes?.length && (
            <small>Included volumes · {op.includedVolumes.join(", ")}</small>
          )}
          {!!op.excludedVolumes?.length && (
            <p>Excluded volumes · {op.excludedVolumes.join(", ")}</p>
          )}
          {writable && !choice && op.restorable && !report.cloneIssue && (
            <PermissionButton
              permission="clone"
              namespace={vm.namespace}
              aria-label={`Restore to new VM from ${op.name}`}
              onClick={() =>
                select({
                  action: "restore",
                  snapshot: op.name,
                  snapshotUID: op.uid,
                })
              }
            >
              Restore to new VM
            </PermissionButton>
          )}
          {op.action === "snapshot" && !choice && (
            <SnapshotDiskEvidence url={url} vmUID={vm.uid} snapshot={op} />
          )}
          {op.action === "snapshot" && op.phase !== "Deleting" && (
            <SnapshotActions
              key={String(op.restorable)}
              restorable={op.restorable}
              url={url}
              vm={vm}
              name={op.name}
              uid={op.uid}
              admin={admin && writable}
              refresh={() => refresh((v) => v + 1)}
            />
          )}
        </article>
      ))}
    </>
  );
}
