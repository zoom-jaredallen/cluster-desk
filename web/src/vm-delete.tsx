import { createContext, useRef, useState, useEffect } from "react";
import { Trash2, HardDrive, Square } from "lucide-react";
import { Drawer, Status } from "./components";
import { useDecision } from "./permission-button";
import { administration, available, deleteVM } from "./vm-operations";
import { useTasks } from "./vm-tasks";
import type { VM } from "./model";
import type { VMAdministration } from "./api/generated";

// The Settings shortcut opens the same review as the workspace toolbar.
export const OpenDeletion = createContext<(() => void) | null>(null);

type Props = {
  vm: VM;
  blocked: string;
  close: () => void;
  stop: () => void;
  accepted: () => void;
};
export function DeleteReview({ vm, blocked, close, stop, accepted }: Props) {
  const tasks = useTasks();
  const permission = useDecision({
    namespace: blocked ? "" : vm.namespace,
    resourceName: vm.name,
    permission: "vmDelete",
  });
  const allowed = !blocked && permission.allowed;
  const [revision, reload] = useState(0),
    [report, setReport] = useState<VMAdministration>(),
    [error, fail] = useState(""),
    [busy, setBusy] = useState(false);
  const [name, confirm] = useState(""),
    [cascade, remove] = useState(false),
    [ack, acknowledge] = useState(false);
  const sending = useRef(false);
  const identity = vm.namespace + "/" + vm.name;
  function discard() {
    setReport(undefined);
    confirm("");
    remove(false);
    acknowledge(false);
  }
  useEffect(() => {
    discard();
    fail("");
    if (!allowed) return;
    const abort = new AbortController();
    administration(vm, abort.signal).then(
      (r) => {
        if (!abort.signal.aborted) setReport(r);
      },
      (e) => {
        if (!abort.signal.aborted) fail(e.message);
      },
    );
    return () => abort.abort();
  }, [vm.uid, vm.status, vm.instanceUID, allowed, revision]);
  const reason =
    report?.deleteReason ||
    (vm.status !== "Stopped" || vm.instanceUID || report?.instanceUID
      ? "Stop the VM and wait for its instance to disappear."
      : "");
  const ready =
    allowed &&
    !!report &&
    !reason &&
    !error &&
    !!report.deleteReview &&
    !!report.resourceVersion &&
    Array.isArray(report.ownedDisks) &&
    Array.isArray(report.retainedDisks);
  const canRemove = !!report?.ownedDisks?.length && !report.cascadeReason;
  const valid = ready && name === vm.name && (!cascade || (canRemove && ack));
  async function submit() {
    if (!valid || !report || sending.current) return;
    sending.current = true;
    setBusy(true);
    try {
      await tasks.send(vm, "delete", () =>
        deleteVM(vm, {
          resourceVersion: report.resourceVersion,
          confirmName: name,
          deleteOwnedDisks: cascade,
          ownedDisks: report.ownedDisks,
          retainedDisks: report.retainedDisks,
          deleteReview: report.deleteReview,
        }),
      );
      accepted();
    } catch (e) {
      discard();
      fail(
        e instanceof Error
          ? e.message
          : "Outcome unknown. Check Activity and inventory before reviewing again.",
      );
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }
  const dismiss = () => {
    if (!sending.current) close();
  };
  return (
    <Drawer
      title="Delete virtual machine"
      onClose={dismiss}
      footer={
        <>
          <button disabled={busy} onClick={dismiss}>
            Cancel
          </button>
          {allowed &&
            reason &&
            report?.instanceUID &&
            available(vm, "stop") && (
              <button onClick={stop}>
                <Square size={16} />
                Review stop
              </button>
            )}
          {allowed && !ready && (error || report) && (
            <button
              disabled={busy}
              onClick={() => {
                discard();
                fail("");
                reload((n) => n + 1);
              }}
            >
              Review again
            </button>
          )}
          {ready && (
            <button
              className="destroy vm-delete-confirm"
              disabled={busy || !valid}
              onClick={() => void submit()}
            >
              <Trash2 size={17} />
              {busy
                ? "Requesting deletion…"
                : cascade
                  ? "Delete VM and disks"
                  : "Delete VM"}
            </button>
          )}
        </>
      }
    >
      <div className="vm-delete">
        <div>
          <h3>{vm.name}</h3>
          <span>
            {vm.namespace} ·{" "}
            {vm.guestArch?.toUpperCase() || "Unknown architecture"} ·{" "}
          </span>
          <Status value={vm.status} />
        </div>
        {blocked ? (
          <p role="status">{blocked}</p>
        ) : !permission.allowed ? (
          permission.note
        ) : error ? (
          <p role="alert" className="error">
            {error}
          </p>
        ) : !report ? (
          <p role="status">
            Checking ownership, guest state and attached disks…
          </p>
        ) : !ready ? (
          <p role="status">
            {reason ||
              "The server could not verify the VM and disk identities. Refresh the inventory and review again."}
          </p>
        ) : (
          <>
            <p>
              Deleting removes the VM configuration. Persistent disks are kept
              by default. Temporary guest data is lost. Verify your backups
              before continuing.
            </p>
            <section>
              <h4>Attached storage</h4>
              {(vm.templateBoot?.persistentEFI ||
                vm.instanceBoot?.persistentEFI) && (
                <p className="notice">
                  This VM uses persistent UEFI variables. Deleting it can remove
                  the separate KubeVirt state volume even when you keep its
                  disks. Back up any required firmware state before continuing.
                </p>
              )}
              {!report.ownedDisks.length && !report.retainedDisks.length && (
                <p>No persistent disks reported.</p>
              )}
              <ul aria-live="polite">
                {[
                  ...report.ownedDisks.map((d) => ({ d, owned: true })),
                  ...report.retainedDisks.map((d) => ({ d, owned: false })),
                ].map(({ d, owned }) => (
                  <li key={d}>
                    <HardDrive size={17} />
                    <div>
                      <strong>{d}</strong>
                      <small>
                        {owned ? "VM-owned" : "Retained separately"}
                      </small>
                    </div>
                    <b className={owned && cascade ? "vm-remove" : ""}>
                      {owned && cascade ? "Delete" : "Keep"}
                    </b>
                  </li>
                ))}
              </ul>
            </section>
            {report.cascadeReason && <p>{report.cascadeReason}</p>}
            {canRemove && (
              <label className="op-check">
                <input
                  type="checkbox"
                  checked={cascade}
                  disabled={busy}
                  onChange={(e) => {
                    remove(e.target.checked);
                    acknowledge(false);
                  }}
                />
                Also delete VM-owned disks
              </label>
            )}
            {cascade && (
              <label className="op-check warning">
                <input
                  type="checkbox"
                  checked={ack}
                  disabled={busy}
                  onChange={(e) => acknowledge(e.target.checked)}
                />
                I understand that deleting these disks can permanently erase
                their data.
              </label>
            )}
            <p className="hint">
              Check published Services and configuration revisions separately.
              They may remain after deletion.
            </p>
            <label className="field">
              Type <strong>{vm.name}</strong> to confirm
              <input
                aria-label="Confirm VM name"
                autoComplete="off"
                spellCheck={false}
                disabled={busy}
                value={name}
                onChange={(e) => confirm(e.target.value)}
              />
            </label>
            <small>Target · {identity}</small>
          </>
        )}
      </div>
    </Drawer>
  );
}
