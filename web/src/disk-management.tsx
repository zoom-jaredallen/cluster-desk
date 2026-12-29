import { ExchangeUnavailable, requestJSON, sendChange } from "./json-request";
import { PermissionButton } from "./permission-button";
import { useState } from "react";
import type { FormEvent } from "react";
import { Copy, Expand, Trash2, RefreshCw } from "lucide-react";
import { NamespaceField } from "./access";
import { Drawer, Pair } from "./components";
import { StorageClassField } from "./disk-actions";
import { UploadRecovery } from "./upload-recovery";
import { displayCapacity, validNamespace } from "./model";
import type {
  Disk,
  DiskManagement,
  DiskImport,
  UploadResource,
} from "./api/generated";
import { useData } from "./use-data";
import "./disk-management.css";

const root = (ns: string) => "/api/v1/namespaces/" + encodeURIComponent(ns);
type Done = (
  message: string,
  created?: UploadResource,
  removed?: boolean,
) => void;
class StorageConflict extends Error {}
const failure = (status: number, message: string) => {
  const detail = message || "Storage request failed (" + status + "). Check inventory before retrying.";
  return status === 409 ? new StorageConflict(detail) : new Error(detail);
};

function request(path: string, method: "PATCH" | "DELETE", body: object) {
  return sendChange(path, { method, body, failure });
}

function identity(
  created: UploadResource,
  namespace: string,
  name: string,
): UploadResource {
  if (created.namespace !== namespace || created.name !== name || !created.uid)
    throw new Error(
      "The new disk identity is unavailable. Check inventory before retrying.",
    );
  return created;
}
function message(error: unknown) {
  return error instanceof Error
    ? error.message
    : "Check storage status before retrying.";
}
const registryHint =
  "For mixed clusters, use the platform manifest digest for the guest architecture. A multi-architecture tag or index can select the importer node’s architecture.";

type Target = {
  name: string;
  capacity: string;
  storageClass: string;
  volumeMode: "" | "Filesystem" | "Block";
};
function targetBody(value: Target) {
  return {
    name: value.name,
    capacityGiB: Number(value.capacity),
    storageClass: value.storageClass.trim() || undefined,
    volumeMode: value.volumeMode || undefined,
  };
}
function TargetFields({
  value,
  change,
  min = 1,
  busy,
}: {
  value: Target;
  change: (v: Target) => void;
  min?: number;
  busy: boolean;
}) {
  return (
    <>
      <label className="field">
        Disk name
        <input
          required
          maxLength={63}
          value={value.name}
          onChange={(e) => change({ ...value, name: e.target.value })}
          autoComplete="off"
        />
      </label>
      <label className="field">
        Capacity (GiB)
        <input
          type="number"
          min={min}
          max={65536}
          required
          value={value.capacity}
          onChange={(e) => change({ ...value, capacity: e.target.value })}
        />
        <small>
          Allow room for the expanded image. CDI can request extra space for
          filesystem overhead.
        </small>
      </label>
      <StorageClassField
        value={value.storageClass}
        onChange={(storageClass) => change({ ...value, storageClass })}
        disabled={busy}
      />
      <label className="field">
        Volume mode
        <select
          value={value.volumeMode}
          onChange={(e) =>
            change({
              ...value,
              volumeMode: e.target.value as Target["volumeMode"],
            })
          }
        >
          <option value="">Storage profile default</option>
          <option>Filesystem</option>
          <option>Block</option>
        </select>
      </label>
    </>
  );
}
function sourceError(value: string, kind: DiskImport["source"]) {
  try {
    const u = new URL(value);
    if (
      !u.username &&
      !u.password &&
      u.pathname.length > 1 &&
      !/[?#\\\s]/.test(value)
    ) {
      if (kind === "http" && /^https?:$/.test(u.protocol)) return "";
      if (
        kind === "registry" &&
        u.protocol === "docker:" &&
        /(:[\w.-]+|@sha256:[0-9a-f]{64})$/.test(u.pathname)
      )
        return "";
    }
  } catch {
    /* Present a fixed message without echoing credentials. */
  }
  return "Enter a public image URL without credentials, query or fragment. Registry references need a tag or SHA-256 digest.";
}
export function ImportDrawer({
  namespace,
  allowed,
  onClose,
  done,
}: {
  namespace: string;
  allowed?: string[];
  onClose: () => void;
  done: Done;
}) {
  const [ns, setNS] = useState(namespace || allowed?.[0] || "default"),
    [source, setSource] = useState<DiskImport["source"]>("http"),
    [url, setURL] = useState(""),
    [format, setFormat] = useState<DiskImport["format"]>("QCOW2"),
    [target, setTarget] = useState<Target>({
      name: "",
      capacity: "20",
      storageClass: "",
      volumeMode: "",
    }),
    [review, setReview] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    if (
      !validNamespace(ns) ||
      (allowed && !allowed.includes(ns)) ||
      !validNamespace(target.name)
    )
      return setError(
        "Choose a managed namespace and a valid lowercase disk name.",
      );
    const issue = sourceError(url, source);
    if (issue) return setError(issue);
    setError("");
    if (!review) {
      setReview(true);
      return;
    }
    setBusy(true);
    try {
      const body: DiskImport = { ...targetBody(target), source, url, format };
      const response = await requestJSON<UploadResource>(root(ns) + "/imports", { method: "POST", body, failure });
      done(
        "Import requested. Wait for CDI to report Succeeded.",
        identity(response, ns, target.name),
      );
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer
      title={review ? "Review import" : "Import image"}
      onClose={() => {
        if (!busy) onClose();
      }}
      footer={
        <>
          <button
            disabled={busy}
            onClick={() => {
              if (review) {
                setReview(false);
                setError("");
              } else onClose();
            }}
          >
            {review ? "Back" : "Cancel"}
          </button>
          <PermissionButton
            namespace={ns}
            permission="import"
            className="primary"
            disabled={busy}
            type="submit"
            form="remote-import"
          >
            {busy ? "Requesting…" : review ? "Start import" : "Review import"}
          </PermissionButton>
        </>
      }
    >
      <form id="remote-import" className="disk-manage" onSubmit={submit}>
        {review ? (
          <>
            <Pair name="Destination">
              {ns}/{target.name}
            </Pair>
            <Pair name="Source">{url}</Pair>
            {source === "registry" && <p className="notice">{registryHint}</p>}
            <Pair name="Image format">{format}</Pair>
            <Pair name="Capacity">{target.capacity} GiB</Pair>
            <Pair name="Storage class">
              {target.storageClass || "Cluster default"}
            </Pair>
            <Pair name="Volume mode">
              {target.volumeMode || "Storage profile default"}
            </Pair>
            {url.startsWith("http:") && (
              <p className="notice">
                Plain HTTP does not verify the source or protect the transfer.
                Prefer HTTPS.
              </p>
            )}
            <p>
              CDI fetches this image from the cluster and stores its URL on the
              DataVolume. Closing the drawer after submission leaves the import
              running.
            </p>
          </>
        ) : (
          <>
            <p>
              Import an image that CDI can reach from the cluster. For a file on
              this device, use Upload image.
            </p>
            <label className="field">
              Source
              <select
                value={source}
                onChange={(e) => {
                  setSource(e.target.value as DiskImport["source"]);
                  setURL("");
                }}
              >
                <option value="http">Web server</option>
                <option value="registry">Container registry</option>
              </select>
            </label>
            <label className="field">
              Source URL
              <input
                aria-label="Source URL"
                type="url"
                autoComplete="off"
                spellCheck={false}
                required
                maxLength={2048}
                value={url}
                onChange={(e) => setURL(e.target.value.trim())}
                placeholder={
                  source === "http"
                    ? "https://images.example.org/guest.qcow2"
                    : "docker://registry.example.org/guest:v1"
                }
              />
              <small>
                Use a trusted public source. Omit passwords, tokens and signed
                URLs. {source === "registry" && registryHint}
              </small>
            </label>
            <label className="field">
              Image format
              <select
                aria-label="Image format"
                value={format}
                onChange={(e) =>
                  setFormat(e.target.value as DiskImport["format"])
                }
              >
                <option value="QCOW2">QCOW2 disk</option>
                <option value="ISO">ISO installation media</option>
              </select>
            </label>
            <h3>Destination</h3>
            <NamespaceField
              value={ns}
              onChange={setNS}
              allowed={allowed}
              disabled={busy}
            />
            <TargetFields value={target} change={setTarget} busy={busy} />
          </>
        )}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
      </form>
    </Drawer>
  );
}

type Action = "copy" | "expand" | "delete";
export function ManageDisk({
  disk,
  writable,
  inventoryRevision,
  admin,
  done,
}: {
  disk: Disk;
  writable: boolean;
  inventoryRevision: number;
  admin: boolean;
  done: Done;
}) {
  const [revision, setRevision] = useState(0);
  const path = root(disk.namespace) + "/disks/" + encodeURIComponent(disk.name);
  const review = useData<DiskManagement>(
    writable && disk.uid
      ? path + "/management?uid=" + encodeURIComponent(disk.uid)
      : "",
    revision,
    // A changed claim invalidates sizing and consent. Transfer progress alone does not.
    JSON.stringify([disk.claimRequest, disk.capacity, disk.storageClass, disk.volumeMode, disk.fluxOwner]),
  );
  if (!disk.uid) return null;
  const refresh = (
    <button
      type="button"
      className="icon-button"
      title="Refresh storage review"
      aria-label="Refresh storage review"
      disabled={review.busy}
      onClick={() => setRevision((v) => v + 1)}
    >
      <RefreshCw size={16} />
    </button>
  );
  const recovery =
    disk.phase !== "Succeeded" && disk.format && !disk.imageSource ? (
      <UploadRecovery
        key={disk.phase}
        revision={inventoryRevision}
        disk={disk}
        shownGuidance={
          writable &&
          !review.busy &&
          !review.error &&
          review.data?.uid === disk.uid
            ? review.data.guidance
            : undefined
        }
        writable={writable && admin}
        removed={() => done("Upload deletion requested.", undefined, true)}
      />
    ) : null;
  if (!writable)
    return (
      recovery && (
        <section className="resource-section panel">{recovery}</section>
      )
    );
  return (
    <section className="disk-manage panel" aria-label="Disk actions">
      {review.busy ? (
        <p role="status">Checking the claim and its consumers…</p>
      ) : review.error || review.data?.uid !== disk.uid ? (
        <div className="disk-buttons">
          <p role="alert" className="error">
            {review.error || "Disk identity changed. Reopen this disk."}
          </p>
          {refresh}
        </div>
      ) : (
        <StorageReview
          key={revision}
          disk={disk}
          review={review.data}
          admin={admin}
          path={path}
          done={(msg, created, removed) => {
            setRevision((v) => v + 1);
            done(msg, created, removed);
          }}
          refresh={refresh}
        />
      )}
      {recovery}
    </section>
  );
}
function StorageReview({
  disk,
  review: r,
  refresh,
  admin,
  path,
  done,
}: {
  disk: Disk;
  review: DiskManagement;
  refresh: React.ReactNode;
  admin: boolean;
  path: string;
  done: Done;
}) {
  const [action, setAction] = useState<Action>(),
    [target, setTarget] = useState<Target>({
      name: "",
      capacity: String(r.requestedGiB),
      storageClass: r.className || "",
      volumeMode: r.volumeMode === "Block" ? "Block" : "Filesystem",
    }),
    [size, setSize] = useState(String(r.minimumExpansionGiB)),
    [confirm, setConfirm] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const { uid, resourceVersion, claimUid, claimVersion } = r;
  const ids = { uid, resourceVersion, claimUid, claimVersion };
  const valid = !stale && !!(uid && resourceVersion && claimUid && claimVersion);
  function select(next?: Action) {
    setError("");
    setConfirm("");
    setAction(next);
  }
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!valid || busy) return;
    setError("");
    setBusy(true);
    try {
      if (action === "copy" && !r.copyReason) {
        if (!validNamespace(target.name) || target.name === disk.name)
          throw new Error("Choose a new lowercase disk name.");
        const res = await requestJSON<UploadResource>(path + "/copies", {
          method: "POST", failure,
          body: { ...ids, ...targetBody(target) },
        });
        done(
          "Copy requested. Keep the source offline until CDI reports Succeeded.",
          identity(res, disk.namespace, target.name),
        );
      } else if (action === "expand" && admin && !r.expandReason) {
        await request(path + "/management", "PATCH", {
          ...ids,
          capacityGiB: Number(size),
        });
        done(
          "Expansion requested. Check allocated capacity and resize the guest filesystem if needed.",
        );
      } else if (
        action === "delete" &&
        admin &&
        !r.deleteReason &&
        confirm === disk.name
      ) {
        await request(path + "/management", "DELETE", {
          ...ids,
          confirmName: confirm,
        });
        done(
          "Disk deletion requested. Wait for the DataVolume and claim to disappear.",
          undefined,
          true,
        );
      }
    } catch (e) {
      if (action === "delete" && (e instanceof StorageConflict || e instanceof ExchangeUnavailable)) {
        setStale(true);
        setConfirm("");
      }
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  const reasons = [
    ...new Set(
      [r.copyReason, ...(admin ? [r.expandReason, r.deleteReason] : [])].filter(
        (reason) => !!reason && reason !== r.guidance,
      ),
    ),
  ];
  return (
    <>
      <div className="disk-action-heading">
        <h2>Storage</h2>
        {refresh}
      </div>
      <div className="disk-buttons">
        <PermissionButton
          namespace={disk.namespace}
          permission="copy"
          title={
            r.copyReason ||
            (!valid
              ? "Refresh the claim identity to copy this disk."
              : undefined)
          }
          disabled={!valid || !!r.copyReason}
          onClick={() => select("copy")}
        >
          <Copy size={15} />
          Copy disk
        </PermissionButton>
        {admin && (
          <>
            <PermissionButton
              namespace={disk.namespace}
              permission="expand"
              resourceName={disk.name}
              title={
                r.expandReason ||
                (!valid
                  ? "Refresh the claim identity to expand this disk."
                  : undefined)
              }
              disabled={!valid || !!r.expandReason}
              onClick={() => select("expand")}
            >
              <Expand size={15} />
              Expand claim
            </PermissionButton>
            <PermissionButton
              namespace={disk.namespace}
              permission="diskDelete"
              resourceName={disk.name}
              className="remove-disk"
              title={
                r.deleteReason ||
                (!valid
                  ? "Refresh the claim identity to delete this disk."
                  : undefined)
              }
              disabled={!valid || !!r.deleteReason}
              onClick={() => select("delete")}
            >
              <Trash2 size={15} />
              Delete disk
            </PermissionButton>
          </>
        )}
      </div>
      {stale && !action && <p role="alert">Refresh storage review before another change.</p>}
      {r.requested && !disk.claimRequest && (
        <Pair name="Claim request">{displayCapacity(r.requested)}</Pair>
      )}
      {r.allocated && (
        <Pair name="Allocated">{displayCapacity(r.allocated)}</Pair>
      )}
      {r.className && r.className !== disk.storageClass && (
        <Pair name="Claim class">{r.className}</Pair>
      )}
      {r.volumeMode && <Pair name="Claim mode">{r.volumeMode}</Pair>}
      {r.guidance && <p className="notice">{r.guidance}</p>}
      {reasons.map((reason) => (
        <p className="hint" key={reason}>
          {reason}
        </p>
      ))}
      {action && (
        <Drawer
          title={
            action === "copy"
              ? "Copy disk"
              : action === "expand"
                ? "Expand claim"
                : "Delete disk"
          }
          onClose={() => {
            if (!busy) select();
          }}
        >
          <form className="disk-manage" onSubmit={submit}>
            <p className="disk-subject">
              {disk.namespace}/{disk.name}
            </p>
            <fieldset disabled={busy} className="disk-fields">
              {action === "copy" ? (
                <>
                  <p>
                    CDI creates an independent copy in this namespace. Keep the
                    source offline until the copy succeeds.
                  </p>
                  <TargetFields
                    value={target}
                    change={setTarget}
                    min={r.requestedGiB}
                    busy={busy}
                  />
                </>
              ) : action === "expand" ? (
                <>
                  <label className="field">
                    New claim size (GiB)
                    <input
                      required
                      type="number"
                      min={r.minimumExpansionGiB}
                      max={65536}
                      value={size}
                      onChange={(e) => setSize(e.target.value)}
                    />
                  </label>
                  <p>
                    This larger PVC request cannot be reduced here. The storage
                    driver may need a remount. Grow the guest partition and
                    filesystem separately.
                  </p>
                </>
              ) : (
                <>
                  <p>
                    Removing this DataVolume also requests deletion of its
                    claim. The storage policy may permanently erase all data.
                    Verify your backup and check for external consumers.
                  </p>
                  <label className="field">
                    Confirm disk name
                    <input
                      autoComplete="off"
                      required
                      value={confirm}
                      disabled={stale}
                      onChange={(e) => setConfirm(e.target.value)}
                    />
                    <small>Type {disk.name} to confirm.</small>
                  </label>
                </>
              )}
              <div className="disk-buttons">
                <button type="button" onClick={() => select()}>
                  Cancel
                </button>
                <PermissionButton
                  namespace={disk.namespace}
                  permission={action === "delete" ? "diskDelete" : action}
                  resourceName={disk.name}
                  type="submit"
                  className={action === "delete" ? "remove-disk" : "primary"}
                  disabled={!valid || (action === "delete" && confirm !== disk.name)}
                >
                  {busy
                    ? "Requesting…"
                    : action === "copy"
                      ? "Create copy"
                      : action === "expand"
                        ? "Request expansion"
                        : "Delete permanently"}
                </PermissionButton>
              </div>
            </fieldset>
            {stale && <p>Cancel and refresh storage review before another change.</p>}
            {error && (
              <p className="error" role="alert">
                {error}
              </p>
            )}
          </form>
        </Drawer>
      )}
    </>
  );
}
