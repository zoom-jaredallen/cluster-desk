import { applicationName } from "./brand";
import { PermissionButton } from "./permission-button";
import { useEffect, useRef, useState } from "react";
import type {
  VM,
  VMRuntime,
  MigrationRequest,
  MigrationCheck,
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
    cache: "no-store",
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
  const [previousTransferUID, setPreviousTransferUID] = useState<string>();
  const [watchUntil, setWatchUntil] = useState(0);
  const readInFlight = useRef<AbortController>(undefined);
  const transfer = review?.migration;
  const awaitingTransfer =
    previousTransferUID !== undefined &&
    (!transfer?.uid || transfer.uid === previousTransferUID) &&
    Date.now() < watchUntil;

  useEffect(() => {
    if (busy || cancelling || confirm || error) return;
    const controller = new AbortController();
    readInFlight.current = controller;
    void request(url + "/runtime", vm.uid, controller.signal)
      .then((r) => r.json())
      .then((data) => {
        if (!controller.signal.aborted) {
          setReview(data);
          setError("");
        }
      })
      .catch((e) => {
        if (!controller.signal.aborted) {
          setReview(undefined);
          setError(e.message);
        }
      })
      .finally(() => {
        if (readInFlight.current === controller) readInFlight.current = undefined;
      });
    return () => controller.abort();
  }, [url, vm.uid, revision, busy, cancelling, confirm, error]);

  // Keep reviewed revisions stable while the operator decides. Poll only while
  // a transfer is active or we are waiting for KubeVirt to publish its state.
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
      if (!document.hidden && !readInFlight.current) refresh((n) => n + 1);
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
      if (!destination || awaitingTransfer || review.migrationReason) return;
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
      if (confirm === "migration") {
        setPreviousTransferUID(transfer?.uid ?? "");
        setWatchUntil(Date.now() + 60000);
      }
      setAccepted(message);
      reload();
      notify(message);
    } catch (e) {
      setError(
        e instanceof Error ? e.message : "Could not submit the request.",
      );
      if (confirm === "migration") setReview(undefined);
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
      <button disabled={busy} onClick={reload}>
        Refresh live operations
      </button>
      {review && (
        <>
          {!writable && <p>This session is read-only.</p>}
          <h3>Live migration</h3>
          <dl className="runtime-facts">
            <div>
              <dt>Guest</dt>
              <dd>{vm.namespace}/{vm.name}</dd>
            </div>
            <div>
              <dt>Current host</dt>
              <dd>{review.node} ({review.architecture || "architecture unknown"})</dd>
            </div>
            {review.observedAt && (
              <div>
                <dt>Observed</dt>
                <dd><RuntimeTime stamp={review.observedAt} /></dd>
              </div>
            )}
            {review.migrationMethod && (
              <div>
                <dt>KubeVirt method</dt>
                <dd>{review.migrationMethod === "BlockMigration" ? "Memory and disk copy" : "Memory transfer"}</dd>
              </div>
            )}
          </dl>
          {awaitingTransfer && !transfer?.active && (
            <p role="status">Waiting for KubeVirt to report the requested transfer.</p>
          )}
          {transfer && (
            <section className="transfer" aria-label="Migration progress">
              <div aria-live="polite">
                <strong>
                  {transfer.stage || transfer.phase}
                </strong>
                {transfer.name && (
                  <p>{transfer.name}{transfer.stage && ` · ${transfer.phase}`}</p>
                )}
                {(transfer.source || transfer.target || transfer.mode) && (
                  <p>
                    {transfer.source || "Source unknown"} →{" "}
                    {transfer.target || "Destination unknown"}
                    {transfer.mode && ` · ${transfer.mode}`}
                  </p>
                )}
                {!transfer.target && transfer.requestedHost && <p>Requested hostname {transfer.requestedHost}</p>}
                {transfer.targetPod && <p>Destination launcher {transfer.targetPod}</p>}
                {transfer.started && <p>Started <RuntimeTime stamp={transfer.started} /></p>}
                {transfer.finished && <p>Finished <RuntimeTime stamp={transfer.finished} /></p>}
                {transfer.detail && <p>{transfer.detail}</p>}
                {transfer.nextStep && <p>{transfer.nextStep}</p>}
              </div>
              {transfer.active && (
                <>
                  <p>Transfer status refreshes while this panel is open.</p>
                  {transfer.cancelReason ? (
                    <p>{transfer.cancelReason}</p>
                  ) : (
                    admin &&
                    writable &&
                    (cancelling ? (
                      <div className="runtime-confirm">
                        <p>
                          Request cancellation of {transfer.name} for{" "}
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
                            resourceName={transfer.name}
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
                        resourceName={transfer.name}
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
          {!transfer && review.migrationStatus && (
            <p role="status">{review.migrationStatus}</p>
          )}
          {review.migrationReason && <p>{review.migrationReason}</p>}
          <MigrationChecks checks={review.migrationChecks} />
          {excluded.length > 0 && (
            <details>
              <summary>Excluded nodes ({excluded.length})</summary>
              <ul className="migration-exclusions">
                {excluded.map((t) => (
                  <li key={t.name}>
                    <strong>{t.name}</strong> ({t.architecture || "unknown"})
                    <p>{t.reason}</p>
                    <MigrationChecks checks={t.checks?.filter((c) => c.detail !== t.reason)} />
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
              {destination && (
                <section className="migration-destination" aria-label="Destination checks">
                  <strong>Destination checks for {destination.name}</strong>
                  {destination.warnings?.map((warning) => (
                    <p key={warning}>{warning}</p>
                  ))}
                  <MigrationChecks checks={destination.checks} />
                  <p>KubeVirt and the scheduler make the final placement decision.</p>
                </section>
              )}
              {writable && (
                <button
                  disabled={busy || !!confirm || !destination || awaitingTransfer}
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
                    ? `Attach ${volume.name} to ${vm.name} as a writable SCSI disk? Check guest SCSI support and host storage access. ${applicationName()} can verify storage placement only when your account can read it.`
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


function MigrationChecks({ checks }: { checks?: MigrationCheck[] }) {
  if (!checks?.length) return null;
  const states = {
    observed: "Observed",
    blocked: "Blocked",
    review: "Review",
    unknown: "Unknown",
  };
  return (
    <ul className="migration-checks" aria-label="Migration checks">
      {checks.map((check) => (
        <li key={`${check.name}:${check.detail}`}>
          <div>
            <strong>{check.name}</strong>
            <span data-state={check.state}>{states[check.state] || "Unknown"}</span>
          </div>
          <p>{check.detail}</p>
        </li>
      ))}
    </ul>
  );
}

function RuntimeTime({ stamp }: { stamp: string }) {
  return <time dateTime={stamp}>{new Date(stamp).toLocaleString()}</time>;
}
