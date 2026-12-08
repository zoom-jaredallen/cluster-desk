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
  const state = useData<UploadState>(path, revision);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  if (state.error) return <p role="alert">{state.error}</p>;
  if (!state.data || !disk.uid || state.data.uid !== disk.uid) return null;
  async function discard() {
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
    try {
      const res = await fetch(path, {
        method: "DELETE",
        headers: {
          "X-ClusterDesk-Request": "1",
          "X-ClusterDesk-Disk-UID": disk.uid,
        },
      });
      if (!res.ok) {
        const body = await res.json().catch(() => ({}));
        throw new Error(body.message || "Delete request failed");
      }
      removed();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Delete request failed");
      setBusy(false);
    }
  }
  return (
    <>
      {state.data.guidance && state.data.guidance !== shownGuidance && (
        <p className="notice">{state.data.guidance}</p>
      )}
      {writable && state.data.canDiscard && (
        <button disabled={busy} onClick={() => void discard()}>
          Delete unfinished upload…
        </button>
      )}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
    </>
  );
}
