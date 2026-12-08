import { NamespaceField } from "./access";
import { useEffect, useRef, useState } from "react";
import { StorageClassInput, classSelection } from "./disk-actions";
import { NodePlacement } from "./placement";
import type {
  Node,
  Placement,
  StorageClassList,
  UploadState,
} from "./api/generated";
import { useData } from "./use-data";
import { imageCapacityGiB } from "./image-capacity";
import type { FormEvent } from "react";
import { CircleCheck, FileUp } from "lucide-react";
import { Drawer, Pair } from "./components";
import { validNamespace } from "./model";
import type { Disk, VM } from "./model";
export type Format = "QCOW2" | "ISO";
export type KnownDisk = {
  name: string;
  namespace: string;
  uid?: string;
  format?: Format;
};
const mutationHeaders = { "X-ClusterDesk-Request": "1" };
const uploads = (d: KnownDisk) =>
  "/api/v1/namespaces/" + encodeURIComponent(d.namespace) + "/uploads";
const uploadPath = (d: KnownDisk) =>
  uploads(d) + "/" + encodeURIComponent(d.name);
function message(status: number, text: string) {
  try {
    const obj = JSON.parse(text);
    return (
      obj.message ||
      obj.error?.message ||
      (typeof obj.error === "string" && obj.error) ||
      "Request failed (" + status + ")"
    );
  } catch {
    return "Request failed (" + status + ")";
  }
}
async function json<T>(
  url: string,
  method: string,
  signal: AbortSignal,
  body?: unknown,
): Promise<T> {
  const r = await fetch(url, {
    method,
    signal,
    credentials: "same-origin",
    headers: {
      Accept: "application/json",
      ...(method === "POST"
        ? { ...mutationHeaders, "Content-Type": "application/json" }
        : {}),
    },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  if (!r.ok) throw new Error(message(r.status, await r.text()));
  return (await r.json()) as T;
}
function wait(signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    signal.throwIfAborted();
    const stop = () => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", stop);
      resolve();
    }, 1500);
    signal.addEventListener("abort", stop, { once: true });
  });
}
function transfer(
  d: KnownDisk,
  file: File,
  signal: AbortSignal,
  progress: (v: number) => void,
): Promise<void> {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    const xhr = new XMLHttpRequest(),
      stop = () => xhr.abort();
    xhr.open("POST", uploadPath(d) + "/content");
    xhr.setRequestHeader("X-ClusterDesk-Request", "1");
    if (d.uid) xhr.setRequestHeader("X-ClusterDesk-Disk-UID", d.uid);
    xhr.setRequestHeader("Content-Type", "application/octet-stream");
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) progress(Math.round((100 * e.loaded) / e.total));
    };
    xhr.onloadend = () => signal.removeEventListener("abort", stop);
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) resolve();
      else reject(new Error(message(xhr.status, xhr.responseText)));
    };
    xhr.onerror = () =>
      reject(
        new Error(
          "The connection closed during the upload. Check the disk phase before retrying.",
        ),
      );
    xhr.onabort = () => reject(new Error("Transfer cancelled."));
    signal.addEventListener("abort", stop, { once: true });
    xhr.send(file);
  });
}
export function UploadDrawer({
  nodes,
  namespace,
  allowed,
  resume,
  onClose,
  onDone,
}: {
  nodes: Node[];
  namespace: string;
  allowed?: string[];
  resume?: KnownDisk;
  onClose: () => void;
  onDone: (d: KnownDisk, ready: boolean) => void;
}) {
  const [file, setFile] = useState<File | null>(null),
    [name, setName] = useState(resume?.name ?? ""),
    [ns, setNS] = useState(
      resume?.namespace ?? (namespace || allowed?.[0] || "default"),
    ),
    [cap, setCap] = useState(24),
    [sc, setSC] = useState(""),
    [override, setOverride] = useState<string>(),
    [placement, setPlacement] = useState<Placement | null>(),
    [blocked, setBlocked] = useState(""),
    [minimum, setMinimum] = useState(1);
  const selectedFile = useRef<File | null>(null);
  const [stage, setStage] = useState(""),
    [phase, setPhase] = useState(""),
    [guidance, setGuidance] = useState(""),
    [percent, setPercent] = useState(0),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const target = useRef<KnownDisk | undefined>(resume),
    task = useRef<AbortController | null>(null);
  useEffect(() => () => task.current?.abort(), []);
  const classes = useData<StorageClassList>(
    resume ? "" : "/api/v1/storage-classes?profiles=true",
    0,
  );
  const { items, defaults, selected } = classSelection(classes.data, sc);
  const profile = selected?.uploadDefaults;
  const ready =
    profile?.state === "ready" &&
    !!profile.volumeMode &&
    !!profile.accessModes?.length;
  const volumeMode = override ?? (ready ? "" : "Filesystem");
  const needsClass = !sc.trim() && items.length > 0 && defaults.length !== 1;
  const waitingNode = stage === "Choose a node";
  const needsNode =
    waitingNode ||
    (!target.current && selected?.bindingMode === "WaitForFirstConsumer");
  const incomplete =
    (!target.current &&
      (classes.busy || needsClass || (!volumeMode && !ready))) ||
    (needsNode && !placement);
  async function readStatus(d: KnownDisk, signal: AbortSignal) {
    const result = await json<UploadState>(uploadPath(d), "GET", signal);
    if (
      !d.uid ||
      result.uid !== d.uid ||
      (d.format && result.format && d.format !== result.format)
    )
      throw new Error(
        "Disk identity changed. Reopen the disk before continuing.",
      );
    setBlocked(result.blockedReason || "");
    setPhase(result.phase);
    setGuidance(result.guidance || "");
    return result;
  }
  async function checkStatus() {
    if (!target.current || busy) return;
    const controller = new AbortController();
    task.current = controller;
    setBusy(true);
    setError("");
    setPhase("");
    setBlocked("");
    setPlacement(undefined);
    setGuidance("");
    try {
      const result = await readStatus(target.current, controller.signal);
      setStage(
        result.phase === "Succeeded"
          ? "Ready"
          : result.blockedReason
            ? "Claim rejected"
            : result.phase === "WaitForFirstConsumer"
              ? "Choose a node"
              : "Status checked",
      );
    } catch (err) {
      if (!controller.signal.aborted) {
        setStage("Interrupted");
        setError(
          err instanceof Error ? err.message : "Could not check the disk.",
        );
      }
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  const recovering =
    !!target.current &&
    (stage === "Interrupted" ||
      stage === "Status checked" ||
      stage === "Claim rejected");
  const retryable =
    recovering &&
    stage === "Status checked" &&
    phase === "UploadReady" &&
    !blocked;
  async function start(e: FormEvent) {
    e.preventDefault();
    if (
      !file ||
      busy ||
      incomplete ||
      (recovering && !retryable) ||
      stage === "Ready"
    )
      return;
    setError("");
    const ext = file.name.split(".").pop()?.toLowerCase();
    if (ext !== "qcow2" && ext !== "iso") {
      setError("Choose a QCOW2 or ISO image.");
      return;
    }
    const format = ext.toUpperCase() as Format;
    if (
      (allowed && !allowed.includes(ns)) ||
      !name ||
      !ns ||
      !validNamespace(name) ||
      !validNamespace(ns)
    ) {
      setError("Enter valid Kubernetes disk and namespace names.");
      return;
    }
    if (target.current?.format && format !== target.current.format) {
      setError("The selected file type does not match the existing disk.");
      return;
    }
    const d: KnownDisk = target.current
        ? { ...target.current }
        : { name, namespace: ns, format },
      controller = new AbortController();
    task.current = controller;
    setBusy(true);
    setPercent(0);
    try {
      if (!target.current) {
        setStage("Creating DataVolume");
        const created = await json<{ uid: string }>(
          uploads(d),
          "POST",
          controller.signal,
          {
            name,
            capacityGiB: cap,
            format,
            storageClass: selected?.name ?? sc.trim(),
            ...(volumeMode ? { volumeMode } : {}),
          },
        );
        d.uid = created.uid;
        target.current = d;
        if (!d.uid)
          throw new Error(
            "Creation returned no disk identity. Reopen the disk from inventory.",
          );
      }
      let sent = false;
      let bound = false;
      const started = Date.now();
      while (!controller.signal.aborted) {
        setStage(
          sent
            ? "Processing image"
            : bound
              ? "Preparing storage on " + placement?.node
              : "Waiting for upload target",
        );
        const result = await readStatus(d, controller.signal);
        if (result.phase === "Succeeded") {
          setStage("Ready");
          break;
        }
        if (result.blockedReason) {
          setStage("Claim rejected");
          break;
        }
        if (
          !sent &&
          result.phase !== "UploadReady" &&
          Date.now() - started > 300000
        )
          throw new Error(
            "Storage is still pending after five minutes. Inspect the disk events or check its status again. No file data was sent.",
          );
        if (!sent && result.phase === "WaitForFirstConsumer" && !bound) {
          if (!placement) {
            setStage("Choose a node");
            break;
          }
          await json(uploadPath(d) + "/bind", "POST", controller.signal, {
            expectedDiskUID: d.uid,
            placement,
          });
          bound = true;
          setGuidance("");
        }
        if (result.phase === "Failed")
          throw new Error(
            "CDI reported a failed DataVolume. Inspect its events before retrying.",
          );
        if (result.phase === "UploadReady" && !sent) {
          setStage("Transferring file");
          await transfer(d, file, controller.signal, setPercent);
          setPercent(100);
          sent = true;
          setStage("Processing image");
        }
        await wait(controller.signal);
      }
    } catch (err) {
      if (!controller.signal.aborted) {
        setError(err instanceof Error ? err.message : "Upload failed");
        setStage("Interrupted");
      }
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  const close = () => {
    if (
      busy &&
      stage === "Transferring file" &&
      !confirm(
        "Cancel the transfer and close this drawer? The DataVolume will remain in the cluster.",
      )
    )
      return;
    task.current?.abort();
    onClose();
  };
  return (
    <Drawer
      title={resume ? "Resume disk upload" : "Upload local image"}
      onClose={close}
      footer={
        <>
          <button onClick={close}>{busy ? "Close" : "Cancel"}</button>
          {recovering && target.current?.uid && (
            <button disabled={busy} onClick={() => void checkStatus()}>
              Check disk status
            </button>
          )}
          {recovering && target.current?.uid && (
            <button
              disabled={busy}
              onClick={() => onDone(target.current!, false)}
            >
              View disk
            </button>
          )}
          {stage === "Ready" ? (
            <button
              className="primary"
              onClick={() => onDone(target.current!, true)}
            >
              View ready disk
            </button>
          ) : !recovering || retryable ? (
            <button
              disabled={busy || !file || incomplete}
              className="primary"
              type="submit"
              form="upload-form"
            >
              {busy
                ? "Upload in progress"
                : waitingNode
                  ? "Continue upload"
                  : retryable
                    ? "Retry entire file"
                    : error
                      ? "Retry upload"
                      : "Start upload"}
            </button>
          ) : null}
        </>
      }
    >
      <form id="upload-form" onSubmit={start}>
        <fieldset disabled={busy || stage === "Ready"}>
          <label className="field file">
            <FileUp />
            Local disk image
            <input
              required
              type="file"
              accept=".qcow2,.iso"
              onChange={async (e) => {
                const f = e.target.files?.[0] ?? null;
                selectedFile.current = f;
                setFile(null);
                setError("");
                if (f && !target.current) {
                  setName(
                    f.name
                      .replace(/\.[^.]+$/, "")
                      .toLowerCase()
                      .replace(/[^a-z0-9-]+/g, "-")
                      .slice(0, 63)
                      .replace(/^-+|-+$/g, ""),
                  );
                  try {
                    const gib = await imageCapacityGiB(f);
                    if (selectedFile.current !== f) return;
                    setMinimum(gib);
                    setCap(gib);
                  } catch (err) {
                    if (selectedFile.current === f)
                      setError(
                        err instanceof Error
                          ? err.message
                          : "Could not read image",
                      );
                    return;
                  }
                }
                if (selectedFile.current === f) setFile(f);
              }}
            />
            <small>QCOW2 disk or ISO installation media</small>
          </label>
          <label className="field">
            Disk name
            <input
              required
              maxLength={63}
              value={name}
              disabled={!!target.current}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <NamespaceField
            value={ns}
            allowed={allowed}
            disabled={!!target.current}
            onChange={setNS}
          />
          {!resume && (
            <>
              <label className="field">
                Requested capacity (GiB)
                <input
                  type="number"
                  min={minimum}
                  step="1"
                  required
                  disabled={!!target.current}
                  max={65536}
                  value={cap}
                  onChange={(e) => setCap(Number(e.target.value))}
                />
                <small>
                  Minimum {minimum} GiB for the expanded image. CDI accounts for
                  filesystem overhead.
                </small>
              </label>
              <StorageClassInput
                classes={classes}
                disabled={!!target.current}
                value={sc}
                onChange={(v) => {
                  setSC(v);
                  setOverride(undefined);
                  setPlacement(undefined);
                }}
              />
              <label className="field">
                Volume mode
                <select
                  disabled={!!target.current}
                  value={volumeMode}
                  onChange={(e) => setOverride(e.target.value)}
                >
                  <option value="" disabled={!ready}>
                    Storage profile default
                  </option>
                  <option value="Filesystem">Filesystem · single writer</option>
                  <option value="Block">Raw block · single writer</option>
                </select>
                <small>
                  {ready
                    ? "CDI default · " +
                      profile.volumeMode +
                      " · " +
                      profile.accessModes?.join(", ") +
                      ". "
                    : profile?.state === "missing"
                      ? "This class has no complete writable CDI default. "
                      : classes.busy || needsClass
                        ? ""
                        : "CDI defaults could not be verified. "}
                  {volumeMode &&
                    "Requests ReadWriteOnce. Choose a mode supported by your storage class."}
                </small>
              </label>
            </>
          )}
          {needsNode && (
            <section aria-label="Upload placement">
              <h3>Storage placement</h3>
              <p>
                Choose a node that supports this class. A temporary job binds
                the claim there. A local disk can only be used on that host.
              </p>
              <NodePlacement
                key={selected?.name ?? sc}
                automatic
                nodes={nodes}
                value={placement}
                onChange={setPlacement}
              />
            </section>
          )}
        </fieldset>
      </form>
      {stage && (
        <section className="upload-status" aria-live="polite">
          <h3>
            {stage === "Ready" && <CircleCheck size={18} />} {stage}
          </h3>
          {stage === "Transferring file" && (
            <>
              <progress max={100} value={percent} />
              <small>{percent}% transferred</small>
            </>
          )}
          {phase && (
            <Pair
              name={
                stage === "Interrupted"
                  ? "Last observed CDI phase"
                  : "CDI phase"
              }
            >
              {phase}
            </Pair>
          )}
          {recovering && !blocked && target.current?.uid && (
            <p>
              {retryable
                ? "CDI is ready. The retry starts from the beginning and uses the same disk."
                : phase === "Failed"
                  ? "Inspect the disk events before removing the unfinished upload."
                  : "Check disk status to see whether CDI finished. This sends no file data."}
            </p>
          )}
          {blocked && <p role="alert">{blocked}</p>}
          {guidance && phase !== "WaitForFirstConsumer" && <p>{guidance}</p>}
        </section>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </Drawer>
  );
}
export function AttachDrawer({
  disk,
  vms,
  onClose,
  onDone,
}: {
  disk: Disk & { format?: Format };
  vms: VM[];
  onClose: () => void;
  onDone: (v: VM) => void;
}) {
  const [format, setFormat] = useState<Format>(disk.format || "QCOW2"),
    [selectedUID, setSelectedUID] = useState(""),
    [busy, setBusy] = useState(false),
    [err, setErr] = useState("");
  const eligible = vms.filter(
    (v) => v.namespace === disk.namespace && v.status === "Stopped",
  );
  // Store the UID selected by the operator. A replacement VM can have the same name.
  const selectedVM = selectedUID
    ? eligible.find((vm) => vm.uid === selectedUID)
    : undefined;
  async function submit(e: FormEvent) {
    e.preventDefault();
    const v = selectedVM;
    if (!v?.uid || !disk.uid || busy) return;
    setErr("");
    setBusy(true);
    try {
      const r = await fetch(
        "/api/v1/namespaces/" +
          encodeURIComponent(v.namespace) +
          "/vms/" +
          encodeURIComponent(v.name) +
          "/attachments",
        {
          method: "POST",
          credentials: "same-origin",
          headers: { ...mutationHeaders, "Content-Type": "application/json" },
          body: JSON.stringify({
            disk: disk.name,
            format: disk.blank ? "Blank" : format,
            expectedVmUID: v.uid,
            expectedDiskUID: disk.uid,
          }),
        },
      );
      if (!r.ok) throw new Error(message(r.status, await r.text()));
      onDone(v);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Attachment failed");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer
      title="Attach disk to VM"
      onClose={() => {
        if (!busy) onClose();
      }}
      footer={
        <>
          <button disabled={busy} onClick={onClose}>
            Cancel
          </button>
          <button
            disabled={!selectedVM?.uid || !disk.uid || busy}
            className="primary"
            form="attach-form"
          >
            {busy ? "Attaching…" : "Attach to VM"}
          </button>
        </>
      }
    >
      <Pair name="DataVolume">{disk.name}</Pair>
      <Pair name="Namespace">{disk.namespace}</Pair>
      <form id="attach-form" onSubmit={submit}>
        {disk.blank ? (
          <Pair name="Device type">VirtIO disk</Pair>
        ) : (
          <label className="field">
            Device type
            <select
              value={format}
              disabled={!!disk.format || busy}
              onChange={(e) => setFormat(e.target.value as Format)}
            >
              <option value="QCOW2">Disk (QCOW2)</option>
              <option value="ISO">Read-only CD-ROM (ISO)</option>
            </select>
          </label>
        )}
        <label className="field">
          Stopped VM
          <select
            required
            value={selectedVM?.uid || ""}
            disabled={busy}
            onChange={(e) => setSelectedUID(e.target.value)}
          >
            <option value="">Choose a VM</option>
            {eligible.map((v) => (
              <option
                key={v.uid || v.name}
                value={v.uid || ""}
                disabled={!v.uid}
              >
                {v.name}
                {!v.uid ? " (identity unavailable)" : ""}
              </option>
            ))}
          </select>
          <small>
            {eligible.length
              ? "The device will be available on the next VM start."
              : "No stopped VMs are visible in this namespace."}
          </small>
        </label>
      </form>
      {err && (
        <p role="alert" className="error">
          {err}
        </p>
      )}
    </Drawer>
  );
}
