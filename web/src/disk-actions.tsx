import { NamespaceField } from "./access";
import { useId, useState } from "react";
import type { FormEvent } from "react";
import type {
  BlankDiskCreate,
  Detachment,
  StorageClassList,
  UploadResource,
} from "./api/generated";
import { Drawer, Pair } from "./components";
import { validNamespace } from "./model";
import type { Disk, VM } from "./model";
import { useData } from "./use-data";
import "./disk-actions.css";

const namespacePath = (ns: string) =>
  "/api/v1/namespaces/" + encodeURIComponent(ns);

async function post(path: string, body: BlankDiskCreate | Detachment) {
  const response = await fetch(path, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-ClusterDesk-Request": "1",
    },
    body: JSON.stringify(body),
  });
  if (!response.ok) {
    const detail = await response.json().catch(() => ({}));
    throw new Error(
      detail.message || "Storage request failed (" + response.status + ")",
    );
  }
  return response;
}

type ClassProps = {
  value: string;
  onChange: (s: string) => void;
  disabled: boolean;
};
export function StorageClassField(props: ClassProps) {
  const classes = useData<StorageClassList>("/api/v1/storage-classes", 0);
  return <StorageClassInput {...props} classes={classes} />;
}

export function classSelection(
  data: StorageClassList | undefined,
  value: string,
) {
  const items = data?.items ?? [];
  const defaults = items.filter((c) => c.isDefault);
  const selected = value.trim()
    ? items.find((c) => c.name === value.trim())
    : defaults.length === 1
      ? defaults[0]
      : undefined;
  return { items, defaults, selected };
}

export function StorageClassInput({
  value,
  onChange,
  disabled,
  classes,
}: ClassProps & {
  classes: { data?: StorageClassList; error?: string; busy: boolean };
}) {
  const id = useId();
  const { items, defaults, selected } = classSelection(classes.data, value);
  return (
    <div className="disk-class">
      <label className="field" htmlFor={id}>
        Storage class
      </label>
      <input
        id={id}
        list={id + "-options"}
        aria-describedby={id + "-hint"}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        disabled={disabled}
        maxLength={253}
        placeholder="Cluster default"
      />
      <datalist id={id + "-options"}>
        {items.map((c) => (
          <option key={c.name} value={c.name}>
            {[c.isDefault ? "Default" : "", c.provisioner, c.bindingMode]
              .filter(Boolean)
              .join(" · ")}
          </option>
        ))}
      </datalist>
      <small id={id + "-hint"}>
        {classes.error ? (
          "Class list unavailable. Enter a known name or leave blank for cluster defaults. " +
          classes.error
        ) : classes.busy ? (
          "Loading storage classes…"
        ) : selected ? (
          <>
            {selected.isDefault ? "Default · " : ""}
            {selected.name} · {selected.provisioner || "Provisioner unknown"} ·{" "}
            {selected.bindingMode || "Binding policy unknown"} ·{" "}
            {selected.allowExpansion
              ? "Expansion allowed by class"
              : "Expansion disabled by class"}
            {selected.bindingMode === "WaitForFirstConsumer" && (
              <span>
                Provisioning can wait until a consumer selects a node.
              </span>
            )}
          </>
        ) : value.trim() ? (
          "This name is outside the visible list. Check it before submitting."
        ) : defaults.length > 1 ? (
          "Multiple defaults are marked. Choose a class to control placement."
        ) : items.length ? (
          "No default is marked. Choose a class or enter its name."
        ) : (
          "No classes reported. Enter a known name or leave blank for cluster defaults."
        )}
      </small>
    </div>
  );
}

export function BlankDiskDrawer({
  namespace,
  allowed,
  onClose,
  onDone,
}: {
  namespace: string;
  allowed?: string[];
  onClose: () => void;
  onDone: (d: UploadResource) => void;
}) {
  const [ns, setNS] = useState(namespace || allowed?.[0] || "default"),
    [name, setName] = useState(""),
    [capacity, setCapacity] = useState("20"),
    [mode, setMode] = useState<BlankDiskCreate["volumeMode"]>(),
    [sc, setSC] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    if (
      (allowed && !allowed.includes(ns)) ||
      !name ||
      !ns ||
      !validNamespace(ns) ||
      !validNamespace(name)
    ) {
      setError("Enter valid Kubernetes disk and namespace names.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const response = await post(namespacePath(ns) + "/disks", {
        name,
        capacityGiB: Number(capacity),
        volumeMode: mode,
        storageClass: sc.trim() || undefined,
      });
      const disk: UploadResource = await response.json();
      if (!disk.uid || disk.name !== name || disk.namespace !== ns)
        throw new Error(
          "The disk identity could not be verified. Check inventory before retrying.",
        );
      onDone(disk);
    } catch (err) {
      setError(
        err instanceof Error ? err.message : "Check inventory before retrying.",
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer
      title="Create blank disk"
      onClose={() => {
        if (!busy) onClose();
      }}
      footer={
        <>
          <button disabled={busy} onClick={onClose}>
            Cancel
          </button>
          <button className="primary" form="blank-disk" disabled={busy}>
            {busy ? "Creating…" : "Create disk"}
          </button>
        </>
      }
    >
      <p>
        CDI will request an empty DataVolume for VM storage. Provisioning may
        continue after creation.
      </p>
      <form id="blank-disk" onSubmit={submit}>
        <fieldset className="disk-fields" disabled={busy}>
          <label className="field">
            Disk name
            <input
              required
              maxLength={63}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <NamespaceField value={ns} allowed={allowed} onChange={setNS} />
          <label className="field">
            Requested capacity (GiB)
            <input
              required
              type="number"
              min={1}
              max={65536}
              step={1}
              value={capacity}
              onChange={(e) => setCapacity(e.target.value)}
            />
          </label>
          <StorageClassField value={sc} onChange={setSC} disabled={busy} />
          <label className="field">
            Volume mode
            <select
              value={mode || ""}
              onChange={(e) =>
                setMode(
                  (e.target.value ||
                    undefined) as BlankDiskCreate["volumeMode"],
                )
              }
            >
              <option value="">Storage profile default</option>
              <option>Filesystem</option>
              <option value="Block">Raw block</option>
            </select>
            <small>
              {mode
                ? "Requests ReadWriteOnce access. Check that the provisioner supports this mode."
                : "CDI uses the storage profile for volume and access modes."}
            </small>
          </label>
        </fieldset>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
      </form>
    </Drawer>
  );
}

export function canAttachDisk(disk: Disk) {
  return (
    disk.phase === "Succeeded" ||
    (disk.blank === true && disk.phase === "WaitForFirstConsumer")
  );
}

export function BlankDiskInfo({ disk }: { disk: Disk }) {
  return (
    <>
      {disk.volumeMode && (
        <Pair name="Requested volume mode">{disk.volumeMode}</Pair>
      )}
      {disk.blank && (
        <>
          <Pair name="Source">Created blank</Pair>
          {disk.phase === "WaitForFirstConsumer" && (
            <p className="notice">
              This disk is waiting for its first consumer. Attach it to a
              stopped VM. Starting the VM can trigger binding on a compatible
              node.
            </p>
          )}
          {disk.phase === "Failed" && (
            <p className="notice">
              CDI reported a failure. Check the DataVolume and claim events
              before retrying.
            </p>
          )}
        </>
      )}
    </>
  );
}

export function DetachDisk({
  vm,
  disk,
  onDone,
}: {
  vm: VM;
  disk: Disk;
  onDone: () => void;
}) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  if (vm.status !== "Stopped") return null;
  async function detach() {
    if (
      busy ||
      !vm.uid ||
      !disk.uid ||
      !confirm(
        "Detach " +
          disk.name +
          " from " +
          vm.namespace +
          "/" +
          vm.name +
          "? The DataVolume, claim and stored data will be kept. You can detach secondary disks or a read-only installer with a separate boot disk.",
      )
    )
      return;
    setBusy(true);
    setError("");
    try {
      await post(
        namespacePath(vm.namespace) +
          "/vms/" +
          encodeURIComponent(vm.name) +
          "/detachments",
        { disk: disk.name, expectedVmUID: vm.uid, expectedDiskUID: disk.uid },
      );
      onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Detach failed");
    } finally {
      setBusy(false);
    }
  }
  return (
    <span className="disk-detach">
      <button
        type="button"
        aria-label={"Detach " + disk.name}
        title={
          !vm.uid || !disk.uid
            ? "Refresh to verify both identities"
            : "Detach a secondary disk or installer and keep its data"
        }
        disabled={busy || !vm.uid || !disk.uid}
        onClick={() => void detach()}
      >
        {busy ? "Detaching…" : "Detach…"}
      </button>
      {error && (
        <span className="error" role="alert">
          {error}
        </span>
      )}
    </span>
  );
}
