import { useEffect, useState } from "react";
import type { VMRecoveryDisk, VMRecoveryDisks } from "./api/generated";
import { Status } from "./components";

export type RecoveryDiskView = {
  loading: boolean;
  report?: VMRecoveryDisks;
  error?: string;
  stale?: boolean;
};

const coverageLabel = {
  complete: "Complete",
  partial: "Partial",
  unknown: "Unknown",
};
const diskLabel: Record<VMRecoveryDisk["state"], string> = {
  ready: "CSI ready",
  omitted: "Omitted from recovery",
  configuration: "Configuration reference",
  unknown: "Unverified",
  pending: "Waiting for CSI",
  error: "CSI error",
  deleting: "Deleting",
};
const restoreLabel = {
  complete: "Controller complete",
  pending: "Controller pending",
  failed: "Controller failed",
  deleting: "Deleting restore",
};

export function useRecoveryDisks(
  url: string,
  vmUID: string,
  snapshot?: { name: string; uid: string },
  revision = 0,
): RecoveryDiskView {
  const { name, uid } = snapshot ?? {};
  const path =
    name && uid
      ? url +
        "/" +
        encodeURIComponent(name) +
        "/disks?" +
        new URLSearchParams({ snapshotUID: uid })
      : "";
  const key = JSON.stringify([path, vmUID, revision]);
  const [state, setState] = useState<RecoveryDiskView & { key: string }>({
    key,
    loading: !!path,
  });
  if (state.key !== key) setState({ key, loading: !!path });
  useEffect(() => {
    if (!path) return;
    const controller = new AbortController();
    async function load() {
      try {
        const response = await fetch(path, {
          cache: "no-store",
          headers: { "X-ClusterDesk-VM-UID": vmUID },
          signal: controller.signal,
        });
        if (controller.signal.aborted) return;
        if (response.status === 401)
          window.dispatchEvent(new Event("clusterdesk-session-expired"));
        if (!response.ok) {
          setState({
            key,
            loading: false,
            stale: response.status === 409,
            error:
              response.status === 409
                ? "The source identity could not be verified. Refresh recovery status."
                : "Disk coverage could not be verified. Check read permissions or refresh.",
          });
          return;
        }
        const report: VMRecoveryDisks = await response.json();
        if (controller.signal.aborted) return;
        if (report.snapshot !== name || report.snapshotUID !== uid) {
          setState({
            key,
            loading: false,
            stale: true,
            error: "The snapshot changed. Refresh recovery status.",
          });
          return;
        }
        setState({ key, loading: false, report });
      } catch {
        if (!controller.signal.aborted)
          setState({
            key,
            loading: false,
            error: "Disk coverage could not be verified. Refresh to retry.",
          });
      }
    }
    void load();
    return () => controller.abort();
  }, [key, name, path, uid, vmUID]);
  return state.key === key ? state : { loading: !!path };
}

export function RecoveryDiskEvidence({
  evidence,
}: {
  evidence: RecoveryDiskView;
}) {
  const { report, loading, error } = evidence;
  if (loading) return <p role="status">Checking disk coverage…</p>;
  if (error) return <p role="alert">{error}</p>;
  if (!report) return null;
  const hasRestoreEvidence = report.volumes.some((row) => row.restores?.length);
  return (
    <div className="recovery-disk-evidence">
      <div className="recovery-controls">
        <strong>Disk coverage</strong>
        <Status value={coverageLabel[report.coverage]} />
      </div>
      <small>
        Observed{" "}
        <time dateTime={report.observedAt}>
          {new Date(report.observedAt).toLocaleString()}
        </time>
      </small>
      {report.message && <p>{report.message}</p>}
      {report.content && <small>KubeVirt content · {report.content}</small>}
      {report.volumes.length > 0 && (
        <table aria-label="Snapshot volumes">
          <thead>
            <tr>
              <th scope="col">Volume</th>
              <th scope="col">Recovery evidence</th>
            </tr>
          </thead>
          <tbody>
            {report.volumes.map((row) => (
              <tr key={row.name}>
                <th scope="row">
                  {row.name}
                  {row.sourceClaim && <small>Claim · {row.sourceClaim}</small>}
                </th>
                <td>
                  <Status value={diskLabel[row.state]} />
                  {row.message && <small>{row.message}</small>}
                  {row.csiSnapshot && (
                    <small>CSI snapshot · {row.csiSnapshot}</small>
                  )}
                  {row.csiContent && (
                    <small>CSI content · {row.csiContent}</small>
                  )}
                  {(row.driver || row.restoreSize) && (
                    <small>
                      {[row.driver, row.restoreSize]
                        .filter(Boolean)
                        .join(" · ")}
                    </small>
                  )}
                  {row.restores?.map((restore) => (
                    <small key={restore.name + "/" + restore.claim}>
                      {restoreLabel[restore.state]} · {restore.target} /{" "}
                      {restore.claim}
                    </small>
                  ))}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {!report.volumes.length && report.coverage === "complete" && (
        <p>The captured guest has no disk volumes.</p>
      )}
      {hasRestoreEvidence && (
        <small>
          Verify restored claims mount and contain the expected data.
        </small>
      )}
      {report.restoreIssue && <p>{report.restoreIssue}</p>}
      {report.copyBlockReason && <p role="alert">{report.copyBlockReason}</p>}
    </div>
  );
}

export function SnapshotDiskEvidence({
  url,
  vmUID,
  snapshot,
}: {
  url: string;
  vmUID: string;
  snapshot: { name: string; uid: string };
}) {
  const [open, setOpen] = useState(false);
  const [revision, refresh] = useState(0);
  const evidence = useRecoveryDisks(
    url,
    vmUID,
    open ? snapshot : undefined,
    revision,
  );
  return (
    <details
      className="recovery-disk-details"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>Inspect snapshot disks</summary>
      {open && (
        <>
          <RecoveryDiskEvidence evidence={evidence} />
          <button
            type="button"
            className="text"
            disabled={evidence.loading}
            onClick={() => refresh((v) => v + 1)}
          >
            Refresh disk coverage
          </button>
        </>
      )}
    </details>
  );
}
