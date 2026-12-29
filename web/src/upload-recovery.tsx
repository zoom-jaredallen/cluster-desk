import { useState } from "react";
import type { Disk } from "./model";
import type { UploadState } from "./api/generated";
import { useData } from "./use-data";

export function UploadRecovery({
  disk,
  revision,
  shownGuidance,
  writable,
  removed,
}: {
  disk: Disk;
  revision: number;
  shownGuidance?: string;
  writable: boolean;
  removed: () => void;
}) {
  const path =
    "/api/v1/namespaces/" +
    encodeURIComponent(disk.namespace) +
    "/uploads/" +
    encodeURIComponent(disk.name);
  const [checks, recheck] = useState(0);
  const [lostAt, setLostAt] = useState<number>();
  // A shell refresh started during DELETE cannot resolve a lost acknowledgement.
  // Changing scope cancels any earlier status read before checking this outcome.
  const state = useData<UploadState>(path, revision, String(checks));
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const check = (
    <button disabled={state.busy} onClick={() => {
      setError("");
      recheck((n) => n + 1);
    }}>
      Check upload status
    </button>
  );
  if (state.error) return <>
    <p role="alert">{state.error}</p>
    {lostAt !== undefined && check}
  </>;
  if (!state.data || !disk.uid) return null;
  if (state.data.uid !== disk.uid)
    return <p role="alert">Upload identity changed. Refresh inventory to inspect the current disk.</p>;
  const uncertain = checks === lostAt;
  const disabled = busy || state.busy || uncertain;
  async function discard() {
    if (disabled) return;
    if (
      !confirm(
        "Delete unfinished upload " +
          disk.namespace +
          "/" +
          disk.name +
          "? Kubernetes may delete its PVC and all stored data. Close this dialog to keep it.",
      )
    )
      return;
    setBusy(true);
    setError("");
    try {
      const res = await fetch(path, {
        signal: AbortSignal.timeout(30_000),
        method: "DELETE",
        headers: {
          "X-ClusterDesk-Request": "1",
          "X-ClusterDesk-Disk-UID": disk.uid,
        },
      });
      if (!res.ok) {
        const body = await res.json().catch(() => ({}));
        if (res.status >= 500) setLostAt(checks);
        else setError(body.message || "Delete request failed");
        setBusy(false);
        return;
      }
      removed();
    } catch {
      setLostAt(checks);
      setBusy(false);
    }
  }
  return (
    <>
      {state.data.guidance && state.data.guidance !== shownGuidance && (
        <p className="notice">{state.data.guidance}</p>
      )}
      {writable && state.data.canDiscard && (
        <button disabled={disabled} onClick={() => void discard()}>
          Delete unfinished upload…
        </button>
      )}
      {uncertain && <>
        <p role="alert">Deletion outcome unknown. Check upload status before retrying.</p>
        {check}
      </>}
      {lostAt !== undefined && !uncertain && !state.busy && (
        <p role="status">The original upload still exists. Review its current status before another request.</p>
      )}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
    </>
  );
}
