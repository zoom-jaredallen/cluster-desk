import { PermissionButton } from "./permission-button";
import { useState } from "react";
import type { SnapshotReview, SnapshotDecision, VM } from "./api/generated";

export function SnapshotActions({
  url,
  vm,
  name,
  uid,
  admin,
  refresh,
}: {
  url: string;
  vm: VM;
  name: string;
  uid: string;
  admin: boolean;
  refresh: () => void;
}) {
  const [review, setReview] = useState<SnapshotReview>();
  const [action, setAction] = useState<"POST" | "DELETE">();
  const [confirmName, confirm] = useState("");
  const [acknowledge, ack] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const remove = action === "DELETE",
    expected = remove ? name : vm.name;
  function reset(next?: "POST" | "DELETE") {
    setAction(next);
    confirm("");
    ack(false);
    setError("");
    setNotice("");
  }
  async function run(method: "GET" | "POST" | "DELETE") {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      let decision: SnapshotDecision | undefined;
      if (method !== "GET") {
        if (
          !review ||
          review.snapshotUID !== uid ||
          !acknowledge ||
          confirmName !== expected ||
          !admin
        )
          throw Error("Review this snapshot again.");
        const { vmVersion, snapshotUID, snapshotVersion } = review;
        decision = {
          vmVersion,
          snapshotUID,
          snapshotVersion,
          confirmName,
          acknowledge,
        };
      }
      const res = await fetch(url + "/" + encodeURIComponent(name), {
        method,
        cache: "no-store",
        headers: {
          "X-ClusterDesk-VM-UID": vm.uid,
          ...(decision
            ? {
                "X-ClusterDesk-Request": "1",
                "Content-Type": "application/json",
              }
            : {}),
        },
        body: decision && JSON.stringify(decision),
      });
      if (res.status === 401)
        window.dispatchEvent(new Event("clusterdesk-session-expired"));
      if (!res.ok)
        throw Error(
          (await res.json().catch(() => ({}))).message ||
            "Snapshot request failed.",
        );
      if (method === "GET") {
        const data: SnapshotReview = await res.json();
        if (data.snapshotUID !== uid)
          throw Error("The snapshot changed. Refresh the VM.");
        setReview(data);
        reset();
      } else {
        reset();
        setReview(undefined);
        setNotice("Request accepted. Refresh the review to check progress.");
        refresh();
      }
    } catch (e) {
      setReview(undefined);
      setAction(undefined);
      setError(e instanceof Error ? e.message : "Refresh before retrying.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="snapshot-review" aria-label={"Review " + name}>
      <button
        disabled={busy}
        aria-label={"Review snapshot " + name}
        onClick={() => void run("GET")}
      >
        {busy ? "Checking…" : review ? "Refresh review" : "Review snapshot"}
      </button>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {notice && <p role="status">{notice}</p>}
      {review && (
        <>
          <p>
            On deletion, KubeVirt will{" "}
            <strong>{review.policy.toLowerCase()}</strong> snapshot content.
          </p>
          {review.restores.map((item) => (
            <p key={item}>{item}</p>
          ))}
          {admin && !action && (
            <>
              {review.rollbackReason && (
                <p>Rollback unavailable. {review.rollbackReason}</p>
              )}
              {review.deleteReason && (
                <p>Removal unavailable. {review.deleteReason}</p>
              )}
              <div className="recovery-controls">
                <PermissionButton
                  namespace={vm.namespace}
                  permission="restore"
                  disabled={busy || !!review.rollbackReason}
                  onClick={() => reset("POST")}
                >
                  Roll back VM
                </PermissionButton>
                <PermissionButton
                  namespace={vm.namespace}
                  permission="snapshotDelete"
                  resourceName={name}
                  disabled={busy || !!review.deleteReason}
                  onClick={() => reset("DELETE")}
                >
                  Delete snapshot
                </PermissionButton>
              </div>
            </>
          )}
          {admin && action && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void run(action);
              }}
            >
              <h4>
                {remove
                  ? "Delete " + name
                  : "Roll back " + vm.namespace + "/" + vm.name + " to " + name}
              </h4>
              <p>
                {remove
                  ? review.policy === "Retain"
                    ? "KubeVirt retains snapshot content. The snapshot entry will disappear."
                    : "Removing this recovery point can also delete its backing snapshots."
                  : "KubeVirt replaces the stopped guest configuration and restores disks under new names. Old DataVolumes may be deleted. Changes since the snapshot can be lost. Restore to a new VM to keep both versions."}
              </p>
              {!remove && !!review.currentDisks.length && (
                <p>Current disks · {review.currentDisks.join(", ")}</p>
              )}
              <label className="snapshot-consent">
                <input
                  type="checkbox"
                  required
                  checked={acknowledge}
                  disabled={busy}
                  onChange={(e) => ack(e.target.checked)}
                />
                {remove
                  ? "I have verified all copies and no longer need this recovery point."
                  : "I have verified a separate backup and accept replacement of this guest."}
              </label>
              <label className="field">
                Type {expected}
                <input
                  autoComplete="off"
                  required
                  value={confirmName}
                  disabled={busy}
                  onChange={(e) => confirm(e.target.value)}
                />
              </label>
              <div className="recovery-controls">
                <PermissionButton
                  namespace={vm.namespace}
                  permission={remove ? "snapshotDelete" : "restore"}
                  resourceName={name}
                  className="snapshot-confirm"
                  disabled={busy || !acknowledge || confirmName !== expected}
                >
                  {remove ? "Confirm deletion" : "Confirm rollback"}
                </PermissionButton>
                <button type="button" disabled={busy} onClick={() => reset()}>
                  Cancel
                </button>
              </div>
            </form>
          )}
        </>
      )}
    </section>
  );
}
