import { useEffect, useState } from "react";
import type {
  VM,
  VMRuntime,
  MigrationRequest,
  HotplugRequest,
} from "./api/generated";
import "./runtime.css";

type Props = { vm: VM; writable: boolean; notify: (message: string) => void };

async function request(
  url: string,
  uid: string,
  signal?: AbortSignal,
  body?: MigrationRequest | HotplugRequest,
) {
  const response = await fetch(url, {
    method: body ? "POST" : "GET",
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

function RuntimeReview({ vm, writable, notify }: Props) {
  const url = `/api/v1/namespaces/${encodeURIComponent(vm.namespace)}/vms/${encodeURIComponent(vm.name)}`;
  const [revision, refresh] = useState(0);
  const [review, setReview] = useState<VMRuntime>();
  const [error, setError] = useState("");
  const [accepted, setAccepted] = useState("");
  const [busy, setBusy] = useState(false);
  const [node, setNode] = useState("");
  const [disk, setDisk] = useState("");
  const [confirm, setConfirm] = useState<"migration" | "attach" | "detach">();
  const [unmounted, setUnmounted] = useState(false);

  useEffect(() => {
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
  }, [url, vm.uid, revision]);

  function reload() {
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
                    </option>
                  ))}
                </select>
              </label>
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
