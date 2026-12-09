import { PersistentEFI, firmwareLabels, useStateStorage } from "./boot";
import { useEffect, useState } from "react";
import type { VM, VMSettings, VMSettingsChange } from "./api/generated";
import "./vm-settings.css";

async function request(
  vm: Pick<VM, "namespace" | "name" | "uid">,
  change?: VMSettingsChange,
  signal?: AbortSignal,
) {
  const url = `/api/v1/namespaces/${encodeURIComponent(vm.namespace)}/vms/${encodeURIComponent(vm.name)}/settings`;
  const response = await fetch(url, {
    method: change ? "PATCH" : "GET",
    signal,
    headers: {
      "X-ClusterDesk-VM-UID": vm.uid,
      ...(change && {
        "X-ClusterDesk-Request": "1",
        "Content-Type": "application/json",
      }),
    },
    body: change && JSON.stringify(change),
  });
  if (!response.ok) {
    const body = await response.json().catch(() => ({}));
    throw Error(
      body.message || `VM settings request failed (${response.status})`,
    );
  }
  return response;
}

type Props = {
  vm: VM;
  cancel: () => void;
  notify: (message: string) => void;
};

export function VMSettingsEditor(props: Props) {
  const { namespace, name, uid } = props.vm;
  const [settings, setSettings] = useState<VMSettings>();
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    void request({ namespace, name, uid }, undefined, controller.signal)
      .then((response) => response.json())
      .then(setSettings)
      .catch((e) => {
        if (!controller.signal.aborted) setError(e.message);
      });
    return () => controller.abort();
  }, [namespace, name, uid]);

  return (
    <section className="vm-settings">
      <h3>Next boot</h3>
      {settings ? (
        <SettingsForm {...props} initial={settings} />
      ) : (
        <>
          {error ? (
            <p className="error" role="alert">
              {error}
            </p>
          ) : (
            <p role="status">Loading settings…</p>
          )}
          <button onClick={props.cancel}>Cancel edits</button>
        </>
      )}
    </section>
  );
}

const memoryLabels: Record<string, string> = {
  guest: "Guest memory",
  request: "Memory request",
  limit: "Memory limit",
};
function Quantity({
  label,
  value,
  set,
  max,
  disabled,
}: {
  label: string;
  value: string;
  set: (value: string) => void;
  max: number;
  disabled?: boolean;
}) {
  return (
    <label className="field">
      {label}
      <input
        type="number"
        min={1}
        max={max}
        required
        disabled={disabled}
        value={value}
        onChange={(e) => set(e.target.value)}
      />
    </label>
  );
}

function SettingsForm({
  vm,
  cancel,
  notify,
  initial,
}: Props & { initial: VMSettings }) {
  const [cpu, setCPU] = useState(
    String(initial.topology?.cores ?? initial.cpu ?? ""),
  );
  const [sockets, setSockets] = useState(
    String(initial.topology?.sockets ?? 1),
  );
  const [threads, setThreads] = useState(
    String(initial.topology?.threads ?? 1),
  );
  const total = Number(sockets) * Number(cpu) * Number(threads);
  const invalidCPU =
    !!initial.topology &&
    (!Number.isInteger(total) || total < 1 || total > 128);
  const [firmware, setFirmware] = useState<string>(
    initial.firmware ?? "default",
  );
  const [persistent, persist] = useState(!!initial.persistentEFI);
  const [separate, setSeparate] = useState(initial.memoryMiB === undefined);
  const [fields, setFields] = useState(() =>
    Object.fromEntries(
      Object.entries(initial.memoryFields ?? {}).map(([key, n]) => [
        key,
        String(n),
      ]),
    ),
  );
  const invalidMemory =
    separate &&
    fields.limit !== undefined &&
    Math.max(Number(fields.guest ?? 0), Number(fields.request ?? 0)) >
      Number(fields.limit);
  const [memory, setMemory] = useState(String(initial.memoryMiB ?? ""));
  const [order, setOrder] = useState(initial.bootOrder);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const devices = Object.keys(order);
  const active = Object.values(order).filter(Boolean);
  const duplicate = new Set(active).size !== active.length;
  const priorities = Array.from(
    new Set([
      ...devices.map((_, i) => i + 1),
      ...Object.values(initial.bootOrder).filter(Boolean),
    ]),
  ).sort((a, b) => a - b);
  const change: VMSettingsChange = { resourceVersion: initial.resourceVersion };
  const topology = {
    cores: Number(cpu),
    sockets: Number(sockets),
    threads: Number(threads),
  };
  if (
    initial.topology &&
    (topology.cores !== initial.topology.cores ||
      topology.sockets !== initial.topology.sockets ||
      topology.threads !== initial.topology.threads)
  )
    change.topology = topology;
  else if (
    !initial.topology &&
    initial.cpu !== undefined &&
    Number(cpu) !== initial.cpu
  )
    change.cpu = Number(cpu);
  if (separate) {
    const edits = Object.fromEntries(
      Object.entries(fields)
        .filter(([key, n]) => Number(n) !== initial.memoryFields?.[key])
        .map(([key, n]) => [key, Number(n)]),
    );
    if (Object.keys(edits).length) change.memoryFields = edits;
  } else if (
    initial.memoryMiB !== undefined &&
    Number(memory) !== initial.memoryMiB
  )
    change.memoryMiB = Number(memory);
  const selectedMode = initial.firmwareOptions?.find(
    (mode) => mode === firmware,
  );
  if (selectedMode && selectedMode !== initial.firmware)
    change.firmware = selectedMode;
  if (
    persistent &&
    !initial.persistentEFI &&
    (firmware === "uefi" || firmware === "uefi-secure")
  )
    change.persistentEFI = true;
  if (devices.some((key) => order[key] !== initial.bootOrder[key]))
    change.bootOrder = order;
  const storage = useStateStorage(
    firmware.startsWith("uefi") && !initial.persistentEFI,
    initial.architecture,
    initial.stateNode,
  );
  const disabled =
    (!!change.persistentEFI && storage.blocked) ||
    duplicate ||
    invalidCPU ||
    (invalidMemory && !!change.memoryFields) ||
    Object.keys(change).length === 1;

  async function save() {
    if (busy || disabled) return;
    setBusy(true);
    setError("");
    try {
      await request(vm, change);
      notify(`Settings saved for ${vm.name}. Changes apply on the next boot.`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save VM settings");
    } finally {
      setBusy(false);
    }
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <fieldset disabled={busy}>
        <h4>CPU{initial.architecture && " · " + initial.architecture}</h4>
        <div className="vm-resources">
          {initial.topology && (
            <Quantity
              label="Sockets"
              value={sockets}
              set={setSockets}
              max={128}
            />
          )}
          {initial.cpu !== undefined || initial.topology ? (
            <Quantity label="CPU cores" value={cpu} set={setCPU} max={128} />
          ) : (
            <small>{initial.cpuReason}</small>
          )}
          {initial.topology && (
            <Quantity
              label="Threads per core"
              value={threads}
              set={setThreads}
              max={128}
              disabled={initial.architecture === "arm64"}
            />
          )}
        </div>
        {initial.topology &&
          (invalidCPU ? (
            <p className="error" role="alert">
              Choose 1–128 total vCPUs.
            </p>
          ) : (
            <p>
              {total} vCPU{total === 1 ? "" : "s"} · sockets × cores per socket
              × threads per core
            </p>
          ))}
        <h4>Memory</h4>
        {initial.memoryMiB !== undefined && Object.keys(fields).length > 1 && (
          <label className="vm-separate">
            <input
              type="checkbox"
              checked={separate}
              onChange={(e) => {
                setSeparate(e.target.checked);
                if (e.target.checked)
                  setFields(
                    Object.fromEntries(
                      Object.keys(fields).map((key) => [key, memory]),
                    ),
                  );
              }}
            />
            Edit memory values separately
          </label>
        )}
        {separate ? (
          Object.keys(fields).length ? (
            <>
              <div className="vm-resources">
                {Object.entries(fields).map(([key, n]) => (
                  <Quantity
                    key={key}
                    label={memoryLabels[key] + " (MiB)"}
                    value={n}
                    set={(value) => setFields({ ...fields, [key]: value })}
                    max={1048576}
                  />
                ))}
              </div>
              <p>
                Guest memory is visible inside the VM. Kubernetes uses the
                request for scheduling. Allow room for virtualization overhead
                when setting a limit.
              </p>
              {invalidMemory && (
                <p role="alert" className="error">
                  The limit must cover the request and guest memory.
                </p>
              )}
            </>
          ) : (
            <small>{initial.memoryReason}</small>
          )
        ) : (
          <>
            <Quantity
              label="Memory (MiB)"
              value={memory}
              set={setMemory}
              max={1048576}
            />
            <p>
              {Object.keys(fields).length
                ? "Updates " +
                  Object.keys(fields)
                    .map((key) => memoryLabels[key].toLowerCase())
                    .join(", ") +
                  "."
                : "Updates matching guest memory, requests and limits where configured."}
            </p>
          </>
        )}
        {initial.firmware && (
          <>
            <h4>Firmware</h4>
            {initial.firmwareOptions?.some(
              (mode) => mode !== initial.firmware,
            ) ? (
              <label className="field">
                Boot firmware
                <select
                  value={firmware}
                  onChange={(e) => {
                    setFirmware(e.target.value);
                    if (!e.target.value.startsWith("uefi")) persist(false);
                  }}
                >
                  {[
                    ...new Set([initial.firmware, ...initial.firmwareOptions]),
                  ].map((mode) => (
                    <option key={mode} value={mode}>
                      {firmwareLabels[mode]}
                    </option>
                  ))}
                </select>
              </label>
            ) : (
              <p>{firmwareLabels[initial.firmware]}</p>
            )}
            {(initial.persistentEFI ||
              ((firmware === "uefi" || firmware === "uefi-secure") &&
                initial.firmwareOptions?.some((m) => m === firmware))) && (
              <PersistentEFI
                storage={storage}
                value={persistent}
                change={persist}
                locked={!!initial.persistentEFI}
              />
            )}
            {initial.firmwareReason && <small>{initial.firmwareReason}</small>}
            {change.firmware && (
              <p role="status">
                Changing firmware can prevent an installed guest from booting.
                Check that the boot disk supports this mode.{" "}
                {change.firmware === "uefi-secure" &&
                  "Secure Boot requires signed boot software and enables System Management Mode (SMM) if absent."}
              </p>
            )}
          </>
        )}
        {devices.length > 0 && (
          <>
            <h3>Boot order</h3>
            <p>
              Lower numbers boot first. Only numbered devices participate. Set
              all devices to Off to use firmware defaults.
            </p>
            {devices.map((key) => {
              const [kind, name] = key.split("/");
              const label = `${kind === "disk" ? "Disk" : "Network"} ${name}`;
              return (
                <label className="vm-priority" key={key}>
                  <span>{label}</span>
                  <select
                    aria-label={label}
                    value={order[key]}
                    onChange={(e) =>
                      setOrder({ ...order, [key]: Number(e.target.value) })
                    }
                  >
                    <option value={0}>Off</option>
                    {priorities.map((n) => (
                      <option key={n} value={n}>
                        {n}
                      </option>
                    ))}
                  </select>
                </label>
              );
            })}
            {duplicate && (
              <p role="alert" className="error">
                Choose a different priority for each enabled device.
              </p>
            )}
          </>
        )}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        <div className="vm-settings-actions">
          <button type="button" onClick={cancel}>
            Cancel edits
          </button>
          <button className="primary" disabled={disabled}>
            {busy ? "Saving…" : "Save settings"}
          </button>
        </div>
      </fieldset>
    </form>
  );
}
