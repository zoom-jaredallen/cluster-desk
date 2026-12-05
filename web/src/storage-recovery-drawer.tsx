import { useEffect, useId, useRef, useState } from "react";
import type { FormEvent } from "react";
import { NamespaceField } from "./access";
import type {
  RecoverySnapshot,
  RecoverySnapshotClassList,
  StorageRecoveryRequest,
  StorageRecoveryResult,
} from "./api/generated";
import { Drawer, Pair } from "./components";
import { validNamespace } from "./model";
import { useData } from "./use-data";

type Operation = StorageRecoveryRequest["operation"];
type CoreList<T> = { state: string; message?: string; items: T[] };
type ClaimChoice = {
  name: string;
  phase: string;
  storageClass?: string;
  uid: string;
};
type ClassChoice = { name: string; provisioner: string };
type Review = {
  intent: StorageRecoveryRequest;
  result: StorageRecoveryResult;
  token: string;
  expires: number;
};

const labels: Record<Operation, string> = {
  snapshot: "Create snapshot",
  backup: "Create backup",
  restore: "Restore to new claim",
  delete: "Delete snapshot",
};
const reviewLabels: Record<Operation, string> = {
  snapshot: "Review snapshot",
  backup: "Review backup",
  restore: "Review restore",
  delete: "Review deletion",
};

export function snapshotAPI(namespace: string) {
  return `/api/v1/namespaces/${encodeURIComponent(namespace)}/storage/snapshots`;
}

export function recoveryKind(kind?: RecoverySnapshot["kind"]) {
  switch (kind) {
    case "snapshot":
      return "CSI snapshot";
    case "backup":
      return "Longhorn backup";
    case "unsupported":
      return "Unsupported";
    default:
      return "Unverified";
  }
}

export function retentionText(
  policy: NonNullable<RecoverySnapshot["retentionPolicy"]>,
  backup: boolean,
) {
  const resource = backup ? "backup" : "snapshot data";
  return policy === "Retain"
    ? `Deleting the VolumeSnapshot retains the VolumeSnapshotContent and underlying ${resource}.`
    : `Deleting the VolumeSnapshot asks the CSI controller to remove its content and underlying ${resource}.`;
}

export function StorageRecoveryDrawer({
  namespace,
  initialClaim = "",
  operation,
  snapshot,
  revision,
  close,
  accepted,
}: {
  namespace: string;
  initialClaim?: string;
  operation: Operation;
  snapshot?: RecoverySnapshot;
  revision: number;
  close: () => void;
  accepted: (change: StorageRecoveryResult) => void;
}) {
  const [ns, setNamespace] = useState(namespace);
  const [op, setOperation] = useState(operation);
  const [sourceClaim, setSource] = useState(initialClaim);
  const [name, setName] = useState("");
  const [snapshotClass, setSnapshotClass] = useState("");
  const [storageClass, setStorageClass] = useState("");
  const [size, setSize] = useState(snapshot?.restoreSize ?? "");
  const [accessMode, setAccessMode] =
    useState<StorageRecoveryRequest["accessMode"]>("ReadWriteOnce");
  const [review, setReview] = useState<Review>();
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const controller = useRef<AbortController | null>(null);
  const confirmInput = useRef<HTMLInputElement>(null);
  const claimOptions = useId();
  const storageOptions = useId();
  const capture = op === "snapshot" || op === "backup";
  const validScope = !!ns && validNamespace(ns);
  const claims = useData<CoreList<ClaimChoice>>(
    capture && validScope
      ? "/api/v1/storage/claims?" + new URLSearchParams({ namespace: ns })
      : "",
    revision,
  );
  const classes = useData<RecoverySnapshotClassList>(
    capture ? "/api/v1/storage/snapshot-classes" : "",
    revision,
  );
  const storageClasses = useData<CoreList<ClassChoice>>(
    op === "restore" || capture ? "/api/v1/storage/classes" : "",
    revision,
  );
  const source = claims.data?.items.find((item) => item.name === sourceClaim);
  const sourceProvisioner = storageClasses.data?.items.find(
    (item) => item.name === source?.storageClass,
  )?.provisioner;
  const localPath = sourceProvisioner === "rancher.io/local-path";
  const choices = (classes.data?.items ?? [])
    .filter((item) => item.kind === op)
    .sort(
      (a, b) =>
        Number(b.driver === sourceProvisioner) -
          Number(a.driver === sourceProvisioner) ||
        a.name.localeCompare(b.name),
    );
  const selected = choices.find((item) => item.name === snapshotClass);
  const restoreChoices = (storageClasses.data?.items ?? []).filter(
    (item) => item.provisioner === snapshot?.driver,
  );
  const canReview =
    validScope &&
    (capture
      ? !!name &&
        !!sourceClaim &&
        !!selected &&
        !localPath &&
        (!source || source.phase === "Bound")
      : !!snapshot &&
        (op === "delete"
          ? snapshot.deletable
          : !!name && !!storageClass && !!size && snapshot.restorable));

  useEffect(() => () => controller.current?.abort(), []);
  useEffect(() => {
    if (review) confirmInput.current?.focus();
  }, [review]);

  function resetReview() {
    setReview(undefined);
    setTyped("");
    setError("");
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    let intent: StorageRecoveryRequest;
    if (review) {
      if (typed !== review.result.name) return;
      intent = {
        ...review.intent,
        confirm: { name: typed, token: review.token, expires: review.expires },
      };
    } else if (!canReview) {
      return;
    } else if (capture) {
      intent = {
        operation: op,
        name,
        sourceClaim,
        sourceClaimUid: source?.uid,
        snapshotClass,
      };
    } else if (op === "restore") {
      intent = {
        operation: op,
        name: snapshot!.name,
        snapshotUid: snapshot!.uid,
        destinationClaim: name,
        storageClass,
        size,
        accessMode,
      };
    } else {
      intent = {
        operation: op,
        name: snapshot!.name,
        snapshotUid: snapshot!.uid,
      };
    }
    const request = new AbortController();
    controller.current = request;
    setBusy(true);
    setError("");
    try {
      const response = await fetch(snapshotAPI(ns), {
        method: "POST",
        credentials: "same-origin",
        headers: {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(intent),
        signal: request.signal,
      });
      if (!response.ok) {
        if (response.status === 401)
          window.dispatchEvent(new Event("clusterdesk-session-expired"));
        const problem = await response.json().catch(() => ({}));
        throw new Error(
          problem.message || "The storage change could not be completed.",
        );
      }
      const change: StorageRecoveryResult = await response.json();
      if (request.signal.aborted) return;
      if (change.state === "accepted") {
        accepted(change);
      } else if (change.token && change.expires) {
        setReview({
          intent,
          result: change,
          token: change.token,
          expires: change.expires,
        });
      } else {
        throw new Error("The admission review was incomplete. Review again.");
      }
    } catch (problem) {
      if (!request.signal.aborted) {
        if (review) resetReview();
        setError(
          problem instanceof Error
            ? problem.message
            : "The storage change failed.",
        );
      }
    } finally {
      if (!request.signal.aborted) setBusy(false);
    }
  }

  const title = review ? reviewLabels[op] : labels[op];
  return (
    <Drawer
      title={title}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button
            type="button"
            disabled={busy}
            onClick={review ? resetReview : close}
          >
            {review ? "Back" : "Cancel"}
          </button>
          <button
            type="submit"
            form="storage-recovery-form"
            className={
              review && op === "delete" ? "storage-recovery-delete" : "primary"
            }
            disabled={
              busy || (review ? typed !== review.result.name : !canReview)
            }
          >
            {busy
              ? review
                ? "Applying…"
                : "Reviewing…"
              : review
                ? labels[op]
                : reviewLabels[op]}
          </button>
        </>
      }
    >
      <form id="storage-recovery-form" onSubmit={submit}>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {review ? (
          <>
            <RecoveryReview change={review.result} />
            <p>
              Kubernetes admitted the dry run. This review expires at{" "}
              {new Date(review.expires * 1000).toLocaleTimeString()}.
            </p>
            <label className="field">
              Confirm name
              <input
                ref={confirmInput}
                value={typed}
                onChange={(event) => setTyped(event.target.value)}
                autoComplete="off"
                spellCheck={false}
                required
                disabled={busy}
              />
            </label>
          </>
        ) : capture ? (
          <>
            <NamespaceField
              value={ns}
              onChange={(value) => {
                setNamespace(value);
                setSource("");
                setSnapshotClass("");
              }}
              disabled={!!namespace || busy}
            />
            <label className="field">
              Source claim
              <input
                list={claimOptions}
                value={sourceClaim}
                onChange={(event) => setSource(event.target.value)}
                maxLength={253}
                autoComplete="off"
                spellCheck={false}
                required
                disabled={!validScope || busy}
              />
              <datalist id={claimOptions}>
                {claims.data?.items
                  .filter((item) => item.phase === "Bound")
                  .map((item) => (
                    <option key={item.name} value={item.name} />
                  ))}
              </datalist>
              {claims.busy && <small>Loading claims…</small>}
              {(claims.error || claims.data?.message) && (
                <small>
                  {claims.error || claims.data?.message} You can enter a claim
                  name.
                </small>
              )}
              {localPath && (
                <small>Local-path volumes have no CSI snapshot support.</small>
              )}
              {!!source && source.phase !== "Bound" && (
                <small>The source claim must be bound.</small>
              )}
            </label>
            <label className="field">
              Recovery type
              <select
                value={op}
                onChange={(event) => {
                  setOperation(
                    event.target.value === "backup" ? "backup" : "snapshot",
                  );
                  setSnapshotClass("");
                }}
                disabled={busy}
              >
                <option value="snapshot">CSI snapshot</option>
                <option value="backup">Longhorn backup</option>
              </select>
            </label>
            <label className="field">
              {op === "backup" ? "Backup name" : "Snapshot name"}
              <input
                value={name}
                onChange={(event) => setName(event.target.value)}
                maxLength={253}
                autoComplete="off"
                spellCheck={false}
                required
                disabled={busy}
              />
            </label>
            <label className="field">
              Snapshot class
              <select
                value={snapshotClass}
                onChange={(event) => setSnapshotClass(event.target.value)}
                required
                disabled={!choices.length || busy}
              >
                <option value="">Select a class</option>
                {choices.map((item) => (
                  <option key={item.name} value={item.name}>
                    {item.name}
                    {item.isDefault ? " (default)" : ""}
                  </option>
                ))}
              </select>
              {selected && (
                <small>
                  {selected.driver} · {selected.retentionPolicy}
                </small>
              )}
            </label>
            {classes.busy && <p role="status">Loading snapshot classes…</p>}
            {!classes.busy && (classes.error || classes.data?.message) && (
              <p role="status">{classes.error || classes.data?.message}</p>
            )}
            {classes.data?.state === "available" && !choices.length && (
              <p role="status">
                No classes are configured for{" "}
                {op === "backup" ? "Longhorn backups" : "CSI snapshots"}.
              </p>
            )}
            <p>
              Quiesce application writes before capture if you need
              application-consistent data. The controller reports when the
              recovery point is ready.
            </p>
          </>
        ) : op === "restore" ? (
          <>
            <Pair name="Snapshot">{snapshot?.name}</Pair>
            <Pair name="Namespace">{ns}</Pair>
            <Pair name="Volume mode">{snapshot?.volumeMode}</Pair>
            <label className="field">
              New claim name
              <input
                value={name}
                onChange={(event) => setName(event.target.value)}
                maxLength={253}
                autoComplete="off"
                spellCheck={false}
                required
                disabled={busy}
              />
            </label>
            <label className="field">
              Storage class
              <input
                list={storageOptions}
                value={storageClass}
                onChange={(event) => setStorageClass(event.target.value)}
                maxLength={253}
                autoComplete="off"
                spellCheck={false}
                required
                disabled={busy}
              />
              <datalist id={storageOptions}>
                {restoreChoices.map((item) => (
                  <option key={item.name} value={item.name} />
                ))}
              </datalist>
              <small>Choose a class using {snapshot?.driver}.</small>
              {(storageClasses.error || storageClasses.data?.message) && (
                <small>
                  {storageClasses.error || storageClasses.data?.message} You can
                  enter a class name.
                </small>
              )}
            </label>
            <label className="field">
              Requested storage
              <input
                value={size}
                onChange={(event) => setSize(event.target.value)}
                maxLength={32}
                autoComplete="off"
                spellCheck={false}
                required
                disabled={busy}
              />
              <small>Minimum restore size {snapshot?.restoreSize}.</small>
            </label>
            <label className="field">
              Access mode
              <select
                value={accessMode}
                onChange={(event) =>
                  setAccessMode(
                    event.target.value as StorageRecoveryRequest["accessMode"],
                  )
                }
                disabled={busy}
              >
                <option>ReadWriteOnce</option>
                <option>ReadWriteMany</option>
                <option>ReadOnlyMany</option>
                <option>ReadWriteOncePod</option>
              </select>
            </label>
          </>
        ) : (
          <>
            <Pair name="Snapshot">{snapshot?.name}</Pair>
            <Pair name="Namespace">{ns}</Pair>
            <Pair name="Retention policy">{snapshot?.retentionPolicy}</Pair>
            {snapshot?.retentionPolicy && (
              <p>
                {retentionText(
                  snapshot.retentionPolicy,
                  snapshot.kind === "backup",
                )}
              </p>
            )}
          </>
        )}
      </form>
    </Drawer>
  );
}

function RecoveryReview({ change }: { change: StorageRecoveryResult }) {
  return (
    <>
      <Pair name="Namespace">{change.namespace}</Pair>
      {change.operation === "restore" ? (
        <>
          <Pair name="Snapshot">{change.snapshot}</Pair>
          <Pair name="New claim">{change.name}</Pair>
          <Pair name="Storage class">{change.storageClass}</Pair>
          <Pair name="Requested storage">{change.size}</Pair>
          <Pair name="Volume mode">{change.volumeMode}</Pair>
          <Pair name="Access mode">{change.accessMode}</Pair>
          <p>
            Kubernetes provisions a new volume and restores its data from the
            snapshot. Wait for the new claim to bind before using it.
          </p>
        </>
      ) : (
        <>
          <Pair name={change.operation === "backup" ? "Backup" : "Snapshot"}>
            {change.name}
          </Pair>
          {change.sourceClaim && (
            <Pair name="Source claim">{change.sourceClaim}</Pair>
          )}
          {change.snapshotClass && (
            <Pair name="Snapshot class">{change.snapshotClass}</Pair>
          )}
          {change.retentionPolicy && (
            <Pair name="Retention policy">{change.retentionPolicy}</Pair>
          )}
        </>
      )}
      <Pair name="Recovery type">{recoveryKind(change.kind)}</Pair>
      <Pair name="CSI driver">{change.driver}</Pair>
      {change.retentionPolicy && (
        <p>{retentionText(change.retentionPolicy, change.kind === "backup")}</p>
      )}
      {change.operation === "delete" && change.retentionPolicy === "Delete" && (
        <p>
          Verify that existing restores can read their data before deleting this
          recovery point. A bound claim can still be restoring at the storage
          provider.
        </p>
      )}
      {change.operation === "backup" && (
        <p>
          Longhorn uploads the backup to the volume’s configured backup target.
          Wait for readiness before restoring.
        </p>
      )}
      {change.operation === "snapshot" && (
        <p>
          The CSI driver captures the source volume. Wait for readiness before
          restoring.
        </p>
      )}
    </>
  );
}
