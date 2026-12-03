import { useEffect, useState } from "react";
import type { RecoveryRequest, VM, VMRecovery } from "./api/generated";
import { Status } from "./components";
import "./recovery.css";

type Props = { vm: VM; writable: boolean };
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
  const response = await fetch(url, {
    method: change ? "POST" : "GET",
    signal,
    cache: "no-store",
    headers: {
      "X-ClusterDesk-VM-UID": uid,
      ...(change && {
        "X-ClusterDesk-Request": "1",
        "Content-Type": "application/json",
      }),
    },
    body: change && JSON.stringify(change),
  });
  if (!response.ok) {
    if (response.status === 401)
      window.dispatchEvent(new Event("clusterdesk-session-expired"));
    const error = await response.json().catch(() => ({}));
    throw Error(
      error.message || `Recovery request failed (${response.status})`,
    );
  }
  return response;
}

export function Recovery({ vm, writable }: Props) {
  const [open, setOpen] = useState(false);
  if (!vm.uid) return null;
  return (
    <details
      className="vm-recovery"
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>Snapshots and clones</summary>
      {open && <RecoveryPanel vm={vm} writable={writable} />}
    </details>
  );
}

function RecoveryPanel({ vm, writable }: Props) {
  const url = `/api/v1/namespaces/${encodeURIComponent(vm.namespace)}/vms/${encodeURIComponent(vm.name)}/recovery`;
  const [report, setReport] = useState<VMRecovery>();
  const [revision, refresh] = useState(0);
  const [loadError, setLoadError] = useState("");
  const [choice, choose] = useState<Selection>();
  const [name, setName] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    let timer: number;
    async function read() {
      try {
        if (!document.hidden) {
          const response = await request(
            url,
            vm.uid,
            undefined,
            controller.signal,
          );
          const data: VMRecovery = await response.json();
          if (!controller.signal.aborted) {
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
    setError("");
    setNotice("");
  }
  async function submit() {
    if (!choice || saving) return;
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
  const sameTarget = !snapshot && name === vm.name;
  return (
    <>
      <div className="recovery-controls">
        {writable && report && !choice && (
          <>
            <button
              disabled={!!report.snapshotIssue}
              onClick={() => select({ action: "snapshot" })}
            >
              Take snapshot
            </button>
            <button
              disabled={!!report.cloneIssue}
              onClick={() => select({ action: "clone" })}
            >
              Clone VM
            </button>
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
          <p>
            {snapshot
              ? "Capture the VM configuration and supported volumes. Check which disks were included before restoring."
              : `Create a separate VM in ${vm.namespace} from ${choice.snapshot ? "snapshot " + choice.snapshot : vm.name}. Review guest identity and networking before running both copies.`}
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
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          {sameTarget && <p>Choose a different VM name.</p>}
          {error && (
            <p className="error" role="alert">
              {error}
            </p>
          )}
          <div className="recovery-controls">
            <button
              type="submit"
              className="primary"
              disabled={saving || !name || sameTarget || !report}
            >
              {saving ? "Submitting…" : submitLabels[choice.action]}
            </button>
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
          {op.snapshot && <small>From snapshot {op.snapshot}</small>}
          {op.message && <small>{op.message}</small>}
          {!!op.includedVolumes?.length && (
            <small>Included volumes · {op.includedVolumes.join(", ")}</small>
          )}
          {!!op.excludedVolumes?.length && (
            <p>Excluded volumes · {op.excludedVolumes.join(", ")}</p>
          )}
          {writable && !choice && op.restorable && !report.cloneIssue && (
            <button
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
            </button>
          )}
        </article>
      ))}
    </>
  );
}
