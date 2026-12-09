import { useState } from "react";
import { Disc3, HardDrive, Network, RotateCcw } from "lucide-react";
import type {
  BootConfiguration,
  FirmwareStorage,
  GuestNetworkPlan,
  VM,
  VMCreate,
} from "./api/generated";
import { Pair } from "./components";
import "./boot.css";
import { useData } from "./use-data";

export const firmwareLabels = {
  default: "Cluster default",
  custom: "Custom firmware",
  bios: "BIOS",
  uefi: "UEFI without Secure Boot",
  "uefi-secure": "UEFI with Secure Boot",
};
function automatic(arch: string) {
  return arch === "arm64"
    ? "Automatic · UEFI without Secure Boot"
    : arch === "amd64"
      ? "Automatic · BIOS"
      : "Cluster default";
}
export function useStateStorage(enabled: boolean, arch = "", node = "") {
  const q = new URLSearchParams({ architecture: arch, node });
  const info = useData<FirmwareStorage>(
    enabled ? "/api/v1/firmware-storage?" + q : "",
    0,
  );
  const message =
    info.data?.message ||
    (info.error
      ? "Storage discovery unavailable. Verify KubeVirt backend storage and host access."
      : "Checking VM state storage…");
  return {
    message,
    arch,
    blocked: enabled && (info.busy || info.data?.state === "blocked"),
  };
}
export function PersistentEFI({
  storage,
  value,
  change,
  locked = false,
}: {
  value: boolean;
  change: (v: boolean) => void;
  locked?: boolean;
  storage: ReturnType<typeof useStateStorage>;
}) {
  return (
    <div className="efi-state">
      <label>
        <input
          type="checkbox"
          checked={value}
          disabled={locked || (!value && storage.blocked)}
          onChange={(e) => change(e.target.checked)}
        />
        Keep UEFI variables across stops
      </label>
      {!locked && <p role="status">{storage.message}</p>}
      <p>
        {locked
          ? "Persistent NVRAM is protected. Review the state volume before changing firmware or deleting the VM."
          : value
            ? "KubeVirt needs a state volume on the next start. Check cluster storage and quota. Deleting the VM can remove its saved variables."
            : "Enable persistent NVRAM for guests that save boot entries or firmware settings. This requires KubeVirt backend storage."}
      </p>
      {value && storage.arch === "arm64" && (
        <p>
          Some ARM64 guests need a 64 MiB variable file. Allow extra space for
          the filesystem in the KubeVirt state volume.
        </p>
      )}
    </div>
  );
}
function ordered(order: Record<string, number>) {
  return Object.entries(order)
    .filter(([, n]) => n > 0)
    .sort((a, b) => a[1] - b[1]);
}
function report(b: BootConfiguration, arch: string) {
  const devices = ordered(b.bootOrder);
  return (
    <>
      <Pair name="Boot firmware">
        {b.firmware === "default"
          ? automatic(arch)
          : firmwareLabels[b.firmware]}
      </Pair>
      {(b.persistentEFI ||
        b.firmware.startsWith("uefi") ||
        (b.firmware === "default" && arch === "arm64")) && (
        <Pair name="UEFI variables">
          {b.persistentEFI ? "Persistent" : "Temporary"}
        </Pair>
      )}
      <Pair name="Boot order">
        {devices.length
          ? devices
              .map(([key, n]) => n + ". " + key.replace("/", " "))
              .join(" → ")
          : "Firmware defaults"}
      </Pair>
    </>
  );
}
export function BootHardware({ vm }: { vm: VM }) {
  const next = vm.templateBoot,
    active = vm.instanceBoot;
  const same =
    next &&
    active &&
    next.firmware === active.firmware &&
    next.persistentEFI === active.persistentEFI &&
    JSON.stringify(ordered(next.bootOrder)) ===
      JSON.stringify(ordered(active.bootOrder));
  return (
    <section className="vm-card boot-hardware">
      <h3>Firmware and boot order</h3>
      {next ? (
        <>
          <h4>{same ? "Instance and next boot" : "Next boot"}</h4>
          {report(next, vm.guestArch)}
        </>
      ) : (
        <p>Template firmware unavailable.</p>
      )}
      {active && !same && (
        <>
          <h4>Current instance</h4>
          {report(active, vm.guestArch)}
        </>
      )}
      <p>
        {vm.fluxOwner
          ? "Change this VM in its Flux source."
          : "To change the next boot, stop the VM and open Settings → Edit VM settings."}{" "}
        Automatic values show architecture defaults. A preference can override
        them.
      </p>
    </section>
  );
}

type Mode = NonNullable<VMCreate["firmware"]> | "";
type Device = {
  key: string;
  label: string;
  detail: string;
  priority: number;
  icon: typeof HardDrive;
};
export function useBoot(
  arch: string,
  iso: boolean,
  install: boolean,
  source: string,
  target: string,
  node: string,
  network?: GuestNetworkPlan,
) {
  const devices: Device[] = [
    {
      key: install ? "disk/installer" : "disk/boot",
      label: iso ? "Optical drive" : "Boot disk",
      detail: source || "Choose boot media",
      priority: 1,
      icon: iso ? Disc3 : HardDrive,
    },
  ];
  if (install)
    devices.push({
      key: "disk/boot",
      label: "Installation disk",
      detail: target || "Choose a target",
      priority: 2,
      icon: HardDrive,
    });
  if (network?.mode !== "lan")
    devices.push({
      key: "interface/default",
      label: "Pod adapter",
      detail: "default",
      priority: 0,
      icon: Network,
    });
  for (const [i, nic] of (network?.adapters ?? []).entries())
    devices.push({
      key: "interface/" + nic.name,
      label: "LAN adapter " + (i + 1),
      detail: [nic.name, nic.attachment].filter(Boolean).join(" · "),
      priority: 0,
      icon: Network,
    });
  const identity = JSON.stringify([
    devices.map((d) => [d.key, d.detail, d.priority]),
    network?.adapters.map((n) => [n.uid, n.macAddress]),
  ]);
  const [previous, setPrevious] = useState(arch),
    [mode, setMode] = useState<Mode>(""),
    [persistent, persist] = useState(false);
  const [custom, setOrder] = useState<{
      identity: string;
      order: Record<string, number>;
    }>(),
    [reset, setReset] = useState(false);
  const defaults = Object.fromEntries(devices.map((d) => [d.key, d.priority]));
  const order = custom?.order ?? defaults;
  function clear() {
    setMode("");
    persist(false);
    setOrder(undefined);
    setReset(false);
  }
  if (previous !== arch) {
    setPrevious(arch);
    clear();
    setReset(!!mode || !!custom);
  }
  if (custom && custom.identity !== identity) {
    setOrder(undefined);
    setReset(true);
  }
  const efi = mode === "uefi" || mode === "uefi-secure";
  const storage = useStateStorage(efi, arch, node);
  const label = mode ? firmwareLabels[mode] : automatic(arch);
  const options: Mode[] =
    arch === "amd64" ? ["bios", "uefi", "uefi-secure"] : ["uefi"];
  const request: Pick<VMCreate, "firmware" | "persistentEFI" | "bootOrder"> = {
    firmware: mode || undefined,
    persistentEFI: (efi && persistent) || undefined,
    bootOrder: custom?.order,
  };
  function setPriority(key: string, n: number) {
    const next = { ...order };
    if (n > 0)
      for (const k of Object.keys(next))
        if (next[k] === n) next[k] = order[key];
    next[key] = n;
    setOrder({ identity, order: next });
    setReset(false);
  }
  const ranked = ordered(order);
  const names =
    ranked
      .map(([key, n]) => {
        const device = devices.find((d) => d.key === key);
        return (
          n +
          ". " +
          (device?.label ?? key) +
          (key.startsWith("interface/") ? " (" + key.slice(10) + ")" : "")
        );
      })
      .join(" → ") || "Firmware defaults";
  const editor = (
    <section id="build-firmware" tabIndex={-1}>
      <h3>Firmware and boot order</h3>
      {reset && (
        <p role="status">
          Boot options changed with the hardware. Review the current settings.
        </p>
      )}
      <label className="field">
        Boot firmware
        <select
          aria-label="Boot firmware"
          value={mode}
          onChange={(e) => {
            const m = e.target.value as Mode;
            setMode(m);
            if (!m || m === "bios") persist(false);
          }}
        >
          <option value="">{automatic(arch)}</option>
          {options.map(
            (m) =>
              m && (
                <option key={m} value={m}>
                  {firmwareLabels[m]}
                </option>
              ),
          )}
        </select>
      </label>
      <p>
        {mode === "uefi-secure"
          ? "Requires a signed bootloader. KubeVirt will use System Management Mode (SMM)."
          : arch === "arm64"
            ? "ARM64 uses UEFI without Secure Boot. Select explicit UEFI to keep firmware variables."
            : "Match the firmware to the image. An installed disk may boot in only one mode."}
      </p>
      {efi && (
        <PersistentEFI storage={storage} value={persistent} change={persist} />
      )}
      <div className="boot-heading">
        <h4>Boot priority</h4>
        <button
          type="button"
          disabled={!custom}
          onClick={() => {
            setOrder(undefined);
            setReset(false);
          }}
        >
          <RotateCcw size={15} />
          Reset order
        </button>
      </div>
      <p>
        Lower numbers boot first. Choosing an occupied priority swaps the two.
        Set every device to Off to use firmware defaults.
      </p>
      <div className="boot-list">
        {devices.map(({ key, label, detail, icon: Icon }, i) => (
          <label key={i}>
            <Icon size={18} />
            <span>
              {label}
              <small>{detail}</small>
            </span>
            <select
              aria-label={"Priority for " + key}
              value={order[key]}
              onChange={(e) => setPriority(key, Number(e.target.value))}
            >
              <option value={0}>Off</option>
              {devices.map((_, j) => (
                <option key={j} value={j + 1}>
                  {j + 1}
                </option>
              ))}
            </select>
          </label>
        ))}
      </div>
      <p aria-live="polite">{names}</p>
      {ranked.some(([key]) => key.startsWith("interface/")) && (
        <p>
          Network boot requires a compatible adapter and a reachable boot
          server. Verify DHCP and PXE on the chosen network.
        </p>
      )}
      {install && order["disk/installer"] !== 1 && (
        <p>
          The installer is not first. Check that the target already contains a
          bootable system if it should start first.
        </p>
      )}
    </section>
  );
  const review = (
    <>
      <Pair name="Boot firmware">{label}</Pair>
      {efi && (
        <Pair name="UEFI variables">
          {persistent ? "Persistent · separate state volume" : "Temporary"}
        </Pair>
      )}
      <Pair name="Boot order">{names}</Pair>
    </>
  );
  return {
    request,
    editor,
    review,
    label,
    clear,
    issue: persistent && storage.blocked ? "Review VM state storage" : "",
  };
}
