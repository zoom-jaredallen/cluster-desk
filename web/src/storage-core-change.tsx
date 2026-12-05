import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import type {
  StorageChange,
  StorageChangeResult,
  StorageClassDirectory,
} from "./api/generated";
import { Drawer, Pair } from "./components";
import { displayCapacity, quantityGiB } from "./model";
import { useData } from "./use-data";

export type StorageEdit =
  | { kind: "claim"; action: "create"; namespace: string }
  | {
      kind: "claim";
      action: "grow" | "delete";
      namespace: string;
      name: string;
      uid: string;
      requested: string;
    }
  | { kind: "class"; action: "create" }
  | { kind: "class"; action: "delete"; uid: string; name: string }
  | { kind: "volume"; action: "retain"; uid: string; name: string };

export const storageBase = "/api/v1/storage";
export const scopedStorage = (namespace: string) =>
  "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/storage";

const accessModes = [
  "ReadWriteOnce",
  "ReadWriteMany",
  "ReadOnlyMany",
  "ReadWriteOncePod",
] as const;
const volumeModes = ["Filesystem", "Block"] as const;
const reclaimPolicies = ["Delete", "Retain"] as const;
const profileByDriver = new Map<string, StorageChange["profile"]>([
  ["rancher.io/local-path", "local-path"],
  ["driver.longhorn.io", "longhorn"],
]);

function label(edit: StorageEdit) {
  switch (edit.action) {
    case "create":
      return edit.kind === "claim" ? "Create claim" : "Create StorageClass";
    case "grow":
      return "Grow claim";
    case "delete":
      return edit.kind === "claim" ? "Delete claim" : "Delete StorageClass";
    case "retain":
      return "Set reclaim policy to Retain";
  }
}

type Review = {
  intent: StorageChange;
  result: StorageChangeResult;
  token: string;
  expires: number;
};

export function StorageChangeDrawer({
  edit,
  revision,
  close,
  accepted,
}: {
  edit: StorageEdit;
  revision: number;
  close: () => void;
  accepted: (result: StorageChangeResult, edit: StorageEdit) => void;
}) {
  const [name, setName] = useState("name" in edit ? edit.name : "");
  const [storageClass, setStorageClass] = useState("");
  const [capacity, setCapacity] = useState("");
  const [accessMode, setAccessMode] =
    useState<NonNullable<StorageChange["accessMode"]>>("ReadWriteOnce");
  const [volumeMode, setVolumeMode] =
    useState<NonNullable<StorageChange["volumeMode"]>>("Filesystem");
  const [reclaimPolicy, setReclaimPolicy] =
    useState<NonNullable<StorageChange["reclaimPolicy"]>>("Retain");
  const [typedName, setTypedName] = useState("");
  const [review, setReview] = useState<Review>();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const operation = useRef<AbortController | null>(null);
  const confirmation = useRef<HTMLInputElement>(null);
  const formID = useId();
  useEffect(() => () => operation.current?.abort(), []);
  useEffect(() => {
    if (review) confirmation.current?.focus();
  }, [review]);

  const classes = useData<StorageClassDirectory>(
    edit.action === "create" ? storageBase + "/classes" : "",
    revision,
  );
  const options = (classes.data?.items ?? []).filter(
    (row) => edit.kind !== "class" || profileByDriver.has(row.provisioner),
  );
  const selected = options.find((row) => row.name === storageClass);
  const local = selected?.provisioner === "rancher.io/local-path";
  const parsedCapacity = quantityGiB(capacity);
  const canReview =
    name.length > 0 &&
    (edit.action !== "create" || !!selected) &&
    ((edit.action !== "grow" &&
      !(edit.kind === "claim" && edit.action === "create")) ||
      (parsedCapacity != null && parsedCapacity > 0));
  const action = label(edit);
  const base =
    edit.kind === "claim" ? scopedStorage(edit.namespace) : storageBase;
  const endpoint =
    base +
    "/" +
    (edit.kind === "class" ? "classes" : edit.kind + "s") +
    "/change";

  function resetReview() {
    setReview(undefined);
    setTypedName("");
  }

  function draft(): StorageChange {
    const common = {
      action: edit.action,
      name,
      targetUid: edit.action === "create" ? undefined : edit.uid,
    };
    if (edit.action === "create" && edit.kind === "claim") {
      return {
        ...common,
        storageClass,
        capacity,
        accessMode: local ? "ReadWriteOnce" : accessMode,
        volumeMode: local ? "Filesystem" : volumeMode,
      };
    }
    if (edit.action === "create" && edit.kind === "class") {
      return {
        ...common,
        storageClass,
        profile: profileByDriver.get(selected?.provisioner ?? ""),
        reclaimPolicy,
      };
    }
    return edit.action === "grow" ? { ...common, capacity } : common;
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || (review ? typedName !== review.result.name : !canReview))
      return;
    const request = new AbortController();
    operation.current = request;
    const intent: StorageChange = review
      ? {
          ...review.intent,
          confirm: {
            name: typedName,
            token: review.token,
            expires: review.expires,
          },
        }
      : draft();
    setBusy(true);
    setMessage("");
    try {
      const response = await fetch(endpoint, {
        method: "POST",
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
        const error = await response.json().catch(() => ({}));
        throw new Error(
          error.message || "The storage change could not be completed.",
        );
      }
      const result: StorageChangeResult = await response.json();
      if (request.signal.aborted) return;
      if (result.state === "accepted") {
        accepted(result, edit);
      } else if (result.token && result.expires) {
        setReview({
          intent,
          result,
          token: result.token,
          expires: result.expires,
        });
      } else {
        throw new Error(
          "The review response was incomplete. Review the change again.",
        );
      }
    } catch (error) {
      if (request.signal.aborted) return;
      if (review) resetReview();
      setMessage(
        error instanceof Error ? error.message : "The storage request failed.",
      );
    } finally {
      if (!request.signal.aborted) setBusy(false);
    }
  }

  return (
    <Drawer
      title={review ? "Review storage change" : action}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              if (review) {
                resetReview();
                setMessage("");
              } else close();
            }}
          >
            {review ? "Back" : "Cancel"}
          </button>
          <button
            type="submit"
            form={formID}
            className={
              review && edit.action === "delete" ? "storage-remove" : "primary"
            }
            disabled={
              busy || (review ? typedName !== review.result.name : !canReview)
            }
          >
            {busy
              ? review
                ? "Applying…"
                : "Reviewing…"
              : review
                ? action
                : "Review change"}
          </button>
        </>
      }
    >
      <form id={formID} onSubmit={submit} className="storage-change">
        {message && (
          <p className="error" role="alert">
            {message}
          </p>
        )}
        {review ? (
          <>
            <Pair name="Change">{action}</Pair>
            <Pair name="Resource">{review.result.name}</Pair>
            {review.result.namespace && (
              <Pair name="Namespace">{review.result.namespace}</Pair>
            )}
            {review.result.storageClass &&
              review.result.storageClass !== review.result.name && (
                <Pair name="StorageClass">{review.result.storageClass}</Pair>
              )}
            {review.result.volumeName &&
              review.result.volumeName !== review.result.name && (
                <Pair name="Bound PV">{review.result.volumeName}</Pair>
              )}
            {review.result.previousRequest && (
              <Pair name="Current request">
                {displayCapacity(review.result.previousRequest)}
              </Pair>
            )}
            {review.result.requested && (
              <Pair name="Requested capacity">
                {displayCapacity(review.result.requested)}
              </Pair>
            )}
            {review.result.reclaimPolicy && (
              <Pair name="Reclaim policy">{review.result.reclaimPolicy}</Pair>
            )}
            <ul className="storage-impact">
              {review.result.impact.map((detail) => (
                <li key={detail}>{detail}</li>
              ))}
            </ul>
            <p className="muted">
              Kubernetes admitted the dry run. Review expires at{" "}
              {new Date(review.expires * 1000).toLocaleTimeString()}.
            </p>
            <label className="field">
              Confirm resource name
              <input
                ref={confirmation}
                value={typedName}
                onChange={(e) => setTypedName(e.target.value)}
                autoComplete="off"
                spellCheck={false}
                required
              />
            </label>
          </>
        ) : (
          <>
            {edit.kind === "claim" && (
              <Pair name="Namespace">{edit.namespace}</Pair>
            )}
            {edit.action === "create" ? (
              <>
                <label className="field">
                  {edit.kind === "claim" ? "Claim name" : "StorageClass name"}
                  <input
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                    maxLength={253}
                    required
                  />
                </label>
                <label className="field">
                  {edit.kind === "claim"
                    ? "StorageClass"
                    : "Installed provisioner class"}
                  <select
                    value={storageClass}
                    onChange={(e) => setStorageClass(e.target.value)}
                    required
                  >
                    <option value="">
                      {classes.busy ? "Loading classes…" : "Choose a class"}
                    </option>
                    {options.map((sc) => (
                      <option key={sc.uid} value={sc.name}>
                        {sc.name}
                        {sc.isDefault ? " (default)" : ""}
                      </option>
                    ))}
                  </select>
                </label>
                {classes.error && (
                  <p role="alert" className="error">
                    {classes.error}
                  </p>
                )}
                {!classes.busy && !options.length && (
                  <p role="status">
                    No eligible StorageClasses could be loaded.
                  </p>
                )}
              </>
            ) : (
              <Pair name="Resource">{name}</Pair>
            )}
            {edit.action === "grow" && (
              <Pair name="Current request">
                {displayCapacity(edit.requested)}
              </Pair>
            )}
            {(edit.action === "grow" ||
              (edit.kind === "claim" && edit.action === "create")) && (
              <label className="field">
                {edit.action === "grow"
                  ? "New requested capacity"
                  : "Requested capacity"}
                <input
                  value={capacity}
                  onChange={(e) => setCapacity(e.target.value)}
                  placeholder="8Gi"
                  maxLength={48}
                  autoComplete="off"
                  required
                />
              </label>
            )}
            {edit.kind === "claim" && edit.action === "create" && (
              <>
                <label className="field">
                  Access mode
                  <select
                    value={local ? "ReadWriteOnce" : accessMode}
                    disabled={local}
                    onChange={(e) => {
                      const mode = accessModes.find(
                        (mode) => mode === e.target.value,
                      );
                      if (mode) setAccessMode(mode);
                    }}
                  >
                    {accessModes.map((mode) => (
                      <option key={mode}>{mode}</option>
                    ))}
                  </select>
                </label>
                <label className="field">
                  Volume mode
                  <select
                    value={local ? "Filesystem" : volumeMode}
                    disabled={local}
                    onChange={(e) => {
                      const mode = volumeModes.find(
                        (mode) => mode === e.target.value,
                      );
                      if (mode) setVolumeMode(mode);
                    }}
                  >
                    {volumeModes.map((mode) => (
                      <option key={mode}>{mode}</option>
                    ))}
                  </select>
                </label>
              </>
            )}
            {edit.kind === "class" && edit.action === "create" && (
              <>
                <label className="field">
                  Reclaim policy
                  <select
                    value={reclaimPolicy}
                    onChange={(e) => {
                      const policy = reclaimPolicies.find(
                        (policy) => policy === e.target.value,
                      );
                      if (policy) setReclaimPolicy(policy);
                    }}
                  >
                    {reclaimPolicies.map((policy) => (
                      <option key={policy}>{policy}</option>
                    ))}
                  </select>
                </label>
                <p className="muted">
                  The provisioner supplies its defaults. The new class is
                  non-default.
                </p>
              </>
            )}
          </>
        )}
      </form>
    </Drawer>
  );
}
