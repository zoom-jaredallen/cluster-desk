import { PermissionButton } from "./permission-button";
import { useEffect, useState } from "react";
import type {
  VM,
  VMRuntime,
  MigrationRequest,
  CancelMigration,
  HotplugRequest,
} from "./api/generated";
import "./runtime.css";

type Props = {
  admin: boolean;
  vm: VM;
  writable: boolean;
  notify: (message: string) => void;
};

async function request(
  url: string,
  uid: string,
  signal?: AbortSignal,
  body?: MigrationRequest | HotplugRequest | CancelMigration,
  method = body ? "POST" : "GET",
) {
  const response = await fetch(url, {
    method,
    signal,
    headers: {
      "X-ClusterDesk-VM-UID": uid,
      ...(body && {
        "Content-Type": "application/json",
        "X-ClusterDesk-Request": "1",
      }),
    },
    body: body && JSON.stringify(body),
  });
  if (!response.ok) {
    const error = await response.json().catch(() => ({}));
    throw Error(error.message || `Live operation failed (${response.status})`);
  }
  return response;
}

export function RuntimePanel(props: Props) {
  const [open, setOpen] = useState(false);
  return (
    <details
      className="runtime"
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>Live operations</summary>
      {open && <RuntimeReview key={props.vm.uid} {...props} />}
    </details>
  );
}

function RuntimeReview({ vm, writable, admin, notify }: Props) {
  const url = `/api/v1/namespaces/${encodeURIComponent(vm.namespace)}/vms/${encodeURIComponent(vm.name)}`;
  const [revision, refresh] = useState(0);
  const [review, setReview] = useState<VMRuntime>();
  const [error, setError] = useState("");
  const [accepted, setAccepted] = useState("");
  const [busy, setBusy] = useState(false);
  const [node, setNode] = useState("");
  const [disk, setDisk] = useState("");
  const [confirm, setConfirm] = useState<"migration" | "attach" | "detach">();
  const [cancelling, setCancelling] = useState(false);
  const [unmounted, setUnmounted] = useState(false);

  useEffect(() => {
    if (cancelling || confirm) return;
    const controller = new AbortController();
    void request(url + "/runtime", vm.uid, controller.signal)
      .then((r) => r.json())
      .then((data) => {
        if (!controller.signal.aborted) setReview(data);
      })
      .catch((e) => {
        if (!controller.signal.aborted) setError(e.message);
      });
    return () => controller.abort();
  }, [url, vm.uid, revision, cancelling, confirm]);

  // Keep reviewed revisions stable while the operator decides. Poll only while
  // a transfer is active or we are waiting for KubeVirt to publish its state.
  const [watchUntil, setWatchUntil] = useState(0);
  useEffect(() => {
    if (
      busy ||
      cancelling ||
      confirm ||
      error ||
      (!review?.migration?.active && Date.now() > watchUntil)
    )
      return;
    const timer = window.setInterval(() => {
      if (!document.hidden) refresh((n) => n + 1);
    }, 5000);
    return () => window.clearInterval(timer);
  }, [busy, cancelling, confirm, error, review, watchUntil]);

  async function cancelTransfer() {
    const m = review?.migration;
    if (!review || !admin || !writable || busy || !m?.active || m.cancelReason)
      return;
    setBusy(true);
    setError("");
    setAccepted("");
    try {
      await request(
        url + "/migration",
        vm.uid,
        undefined,
        {
          name: m.name,
          uid: m.uid,
          resourceVersion: m.resourceVersion,
          instanceUID: review.instanceUID,
        },
        "DELETE",
      );
      setAccepted(
        "Cancellation requested. Watch the transfer and verify the final host.",
      );
      setWatchUntil(Date.now() + 60000);
      reload();
    } catch (e) {
      setError(
        e instanceof Error
          ? e.message
          : "Could not request cancellation. Refresh the transfer.",
      );
      setReview(undefined);
    } finally {
      setBusy(false);
      setCancelling(false);
    }
  }

  function reload() {
    setCancelling(false);
    setReview(undefined);
    setError("");
    setNode("");
    setDisk("");
    setConfirm(undefined);
    setUnmounted(false);
    refresh((n) => n + 1);
  }

  const targets = review?.targets.filter((t) => !t.reason) ?? [];
  const excluded = review?.targets.filter((t) => t.reason) ?? [];
  const destination = targets.find((t) => t.uid === node);
  const volume = review?.disks.find((d) => d.uid === disk);
  async function submit() {
    if (!writable || busy || !review || !confirm) return;
    const { resourceVersion, instanceUID, instanceVersion } = review;
    const version = { resourceVersion, instanceUID, instanceVersion };
    let body: MigrationRequest | HotplugRequest;
    let message: string;
    if (confirm === "migration") {
      if (!destination) return;
      body = { ...version, node: destination.name, nodeUID: destination.uid };
      message = `Migration to ${destination.name} requested for ${vm.name}.`;
    } else {
      if (
        !volume ||
        volume.action !== confirm ||
        (confirm === "detach" && !unmounted)
      )
        return;
      body = {
        ...version,
        action: confirm,
        disk: volume.name,
        diskUID: volume.uid,
        claimUID: volume.claimUID,
        ...(confirm === "detach" && { unmounted }),
      };
      message = `KubeVirt accepted the request to ${confirm} ${volume.name} for ${vm.name}.`;
    }
    setBusy(true);
    setError("");
    setAccepted("");
    try {
      await request(
        url + (confirm === "migration" ? "/migrate" : "/hotplug"),
        vm.uid,
        undefined,
        body,
      );
      if (confirm === "migration") setWatchUntil(Date.now() + 60000);
      setAccepted(message + " Refresh to check progress.");
      reload();
      notify(message);
    } catch (e) {
      setError(
        e instanceof Error ? e.message : "Could not submit the request.",
      );
      setConfirm(undefined);
      setUnmounted(false);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      {accepted && <p role="status">{accepted}</p>}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {!review && !error && <p role="status">Checking the running instance…</p>}
      {(review || error) && (
        <button disabled={busy} onClick={reload}>
          Refresh live operations
        </button>
      )}
      {review && (
        <>
          {!writable && <p>This session is read-only.</p>}
          <h3>Live migration</h3>
          <p>
            Current host · {review.node} (
            {review.architecture || "architecture unknown"})
          </p>
          {review.migration && (
            <section className="transfer" aria-label="Migration progress">
              <strong>
                {review.migration.name} · {review.migration.phase}
              </strong>
              {review.migration.mode && (
                <p>
                  {review.migration.mode} ·{" "}
                  {review.migration.source || "Source pending"} →{" "}
                  {review.migration.target || "Destination pending"}
                </p>
              )}
              {review.migration.started && (
                <p>
                  Started {new Date(review.migration.started).toLocaleString()}
                </p>
              )}
              {review.migration.active && (
                <>
                  <p>
                    Active transfers refresh every five seconds outside
                    confirmation.
                  </p>
                  {review.migration.cancelReason ? (
                    <p>{review.migration.cancelReason}</p>
                  ) : (
                    admin &&
                    writable &&
                    (cancelling ? (
                      <div className="runtime-confirm">
                        <p>
                          Request cancellation of {review.migration.name} for{" "}
                          {vm.namespace}/{vm.name}? The guest may already have
                          moved. Check its final host before retrying.
                        </p>
                        <div>
                          <button
                            disabled={busy}
                            onClick={() => setCancelling(false)}
                          >
                            Keep migrating
                          </button>
                          <PermissionButton
                            namespace={vm.namespace}
                            permission="cancelMigration"
                            resourceName={review.migration.name}
                            className="primary"
                            disabled={busy}
                            onClick={() => void cancelTransfer()}
                          >
                            Request cancellation
                          </PermissionButton>
                        </div>
                      </div>
                    ) : (
                      <PermissionButton
                        namespace={vm.namespace}
                        permission="cancelMigration"
                        resourceName={review.migration.name}
                        disabled={busy}
                        onClick={() => setCancelling(true)}
                      >
                        Cancel migration
                      </PermissionButton>
                    ))
                  )}
                </>
              )}
            </section>
          )}
          {review.migrationStatus && (
            <p role="status">{review.migrationStatus}</p>
          )}
          {review.migrationReason && <p>{review.migrationReason}</p>}
          {excluded.length > 0 && (
            <details>
              <summary>Excluded nodes ({excluded.length})</summary>
              <ul>
                {excluded.map((t) => (
                  <li key={t.name}>
                    <strong>{t.name}</strong> ({t.architecture || "unknown"}) ·{" "}
                    {t.reason}
                  </li>
                ))}
              </ul>
            </details>
          )}
          {targets.length > 0 && !review.migrationReason && (
            <>
              <label className="field">
                Destination node
                <select
                  disabled={busy || !!confirm}
                  value={node}
                  onChange={(e) => setNode(e.target.value)}
                >
                  <option value="">Choose a host</option>
                  {targets.map((t) => (
                    <option key={t.uid} value={t.uid}>
                      {t.name} ({t.architecture})
                      {t.warnings?.length ? " · Review" : ""}
                    </option>
                  ))}
                </select>
              </label>
              <div role="status">
                {destination?.warnings?.length ? (
                  <div className="notice">
                    <strong>Before moving to {destination.name}</strong>
                    {destination.warnings.map((warning) => (
                      <p key={warning}>{warning}</p>
                    ))}
                  </div>
                ) : null}
              </div>
              <p>
                KubeVirt and the scheduler still check CPU compatibility,
                storage, networking and capacity.
              </p>
              {writable && (
                <button
                  disabled={busy || !!confirm || !destination}
                  onClick={() => setConfirm("migration")}
                >
                  Migrate live
                </button>
              )}
              {confirm === "migration" &&
                destination &&
                confirmation(
                  `Move ${vm.name} from ${review.node} to ${destination.name}? The guest may pause briefly.`,
                )}
            </>
          )}
          <h3>Live disks</h3>
          {review.volumeStatus.map((status, i) => (
            <p key={i}>{status}</p>
          ))}
          {review.diskReason && <p>{review.diskReason}</p>}
          {review.disks.length > 0 && (
            <>
              <label className="field">
                DataVolume
                <select
                  disabled={busy || !!confirm}
                  value={disk}
                  onChange={(e) => {
                    setDisk(e.target.value);
                    setUnmounted(false);
                  }}
                >
                  <option value="">Choose a disk</option>
                  {review.disks.map((d) => (
                    <option key={d.uid} value={d.uid}>
                      {d.name} · {d.action}
                      {d.target ? " (" + d.target + ")" : ""}
                    </option>
                  ))}
                </select>
              </label>
              <p>
                Changes persist across restarts. Your cluster must support
                volume hotplug.
              </p>
              {writable && volume && (
                <button
                  disabled={busy || !!confirm}
                  onClick={() => setConfirm(volume.action)}
                >
                  {volume.action === "attach" ? "Attach live" : "Detach live"}
                </button>
              )}
              {volume &&
                confirm === volume.action &&
                confirmation(
                  confirm === "attach"
                    ? `Attach ${volume.name} to ${vm.name} as a writable SCSI disk? Check guest SCSI support and host storage access. Cluster Desk can verify storage placement only when your account can read it.`
                    : `Detach ${volume.name} (${volume.target}) from ${vm.name}? The DataVolume stays in the namespace. Removing a busy disk can corrupt data.`,
                )}
            </>
          )}
        </>
      )}
    </>
  );

  function confirmation(prompt: string) {
    if (!writable) return null;
    return (
      <div className="runtime-confirm">
        <p>{prompt}</p>
        {confirm === "detach" && (
          <label>
            <input
              type="checkbox"
              checked={unmounted}
              disabled={busy}
              onChange={(e) => setUnmounted(e.target.checked)}
            />
            Guest I/O has stopped and the disk is unmounted
          </label>
        )}
        <div>
          <button
            disabled={busy}
            onClick={() => {
              setConfirm(undefined);
              setUnmounted(false);
            }}
          >
            Cancel
          </button>
          <button
            className="primary"
            disabled={busy || (confirm === "detach" && !unmounted)}
            onClick={() => void submit()}
          >
            {busy ? "Submitting…" : "Confirm " + confirm}
          </button>
        </div>
      </div>
    );
  }
}
