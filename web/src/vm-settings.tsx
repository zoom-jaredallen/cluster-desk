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

function SettingsForm({
  vm,
  cancel,
  notify,
  initial,
}: Props & { initial: VMSettings }) {
  const [cpu, setCPU] = useState(String(initial.cpu ?? ""));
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
  if (initial.cpu !== undefined && Number(cpu) !== initial.cpu)
    change.cpu = Number(cpu);
  if (initial.memoryMiB !== undefined && Number(memory) !== initial.memoryMiB)
    change.memoryMiB = Number(memory);
  if (devices.some((key) => order[key] !== initial.bootOrder[key]))
    change.bootOrder = order;
  const changed =
    change.cpu !== undefined ||
    change.memoryMiB !== undefined ||
    !!change.bootOrder;

  async function save() {
    if (busy || duplicate || !changed) return;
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
        <div className="vm-resources">
          {initial.cpu === undefined ? (
            <small>{initial.cpuReason}</small>
          ) : (
            <label className="field">
              CPU cores
              <input
                type="number"
                min={1}
                max={128}
                required
                value={cpu}
                onChange={(e) => setCPU(e.target.value)}
              />
            </label>
          )}
          {initial.memoryMiB === undefined ? (
            <small>{initial.memoryReason}</small>
          ) : (
            <label className="field">
              Memory (MiB)
              <input
                aria-label="Memory (MiB)"
                type="number"
                min={1}
                max={1048576}
                required
                value={memory}
                onChange={(e) => setMemory(e.target.value)}
              />
              <small>
                Updates matching guest memory, requests and limits where
                configured.
              </small>
            </label>
          )}
        </div>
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
          <button className="primary" disabled={duplicate || !changed}>
            {busy ? "Saving…" : "Save settings"}
          </button>
        </div>
      </fieldset>
    </form>
  );
}
