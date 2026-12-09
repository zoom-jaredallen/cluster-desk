import { useState } from "react";
import {
  ArrowUp,
  Globe,
  Network,
  Plus,
  RefreshCw,
  Trash2,
  Waypoints,
} from "lucide-react";
import type {
  BridgeInventory,
  BridgeNetwork,
  GuestAdapter,
  GuestNetworkPlan,
  Placement,
} from "./api/generated";
import { useData } from "./use-data";
import { validNamespace } from "./model";
import "./virtual-networks.css";

export function bridgeURL(ns: string) {
  return (
    "/api/v1/" +
    (ns ? "namespaces/" + encodeURIComponent(ns) + "/" : "") +
    "bridge-networks"
  );
}
export function linkLabel(n: BridgeNetwork) {
  return [n.bridge, n.vlan ? "VLAN " + n.vlan : "", n.subnet]
    .filter(Boolean)
    .join(" · ");
}
type Mode = "pod" | "lan" | "dual";
const options = [
  ["pod", "Pod only", Network],
  ["lan", "LAN only", Globe],
  ["dual", "Pod + LAN", Waypoints],
] as const;
function randomMAC() {
  return [
    "02",
    ...Array.from(crypto.getRandomValues(new Uint8Array(5)), (b) =>
      b.toString(16).padStart(2, "0"),
    ),
  ].join(":");
}
function fresh(index: number): GuestAdapter {
  return {
    name: index ? "lan-" + (index + 1) : "lab-lan",
    attachment: "",
    uid: "",
    resourceVersion: "",
    model: "virtio",
    macAddress: randomMAC(),
  };
}
function validMAC(mac: string) {
  return (
    /^[0-9a-f][02468ace](:[0-9a-f]{2}){5}$/i.test(mac) &&
    mac !== "00:00:00:00:00:00"
  );
}
export function useGuestNetwork(
  ns: string,
  placement: Placement | null | undefined,
  cloud: boolean,
  identity: string,
) {
  const [mode, setMode] = useState<Mode>("pod"),
    [adapters, setAdapters] = useState<GuestAdapter[]>([]),
    [dhcp, setDHCP] = useState(false),
    [approval, approve] = useState(""),
    [revision, refresh] = useState(0);
  const lan = mode !== "pod";
  const data = useData<BridgeInventory>(
    lan && ns && validNamespace(ns) ? bridgeURL(ns) : "",
    revision,
  );
  const items = data.data?.items ?? [];
  const selected = adapters.map((a) =>
    items.find(
      (n) =>
        n.uid === a.uid &&
        n.resourceVersion === a.resourceVersion &&
        n.name === a.attachment,
    ),
  );
  const canDHCP =
    mode === "lan" &&
    adapters.length === 1 &&
    cloud &&
    !!adapters[0].macAddress;
  const useDHCP = canDHCP && dhcp;
  const fingerprint = JSON.stringify([
    ns,
    mode,
    adapters,
    placement,
    identity,
    useDHCP,
    revision,
  ]);
  if (approval && approval !== fingerprint) approve("");
  if (dhcp && !canDHCP) setDHCP(false);
  const confirmed = approval === fingerprint;
  const plan: GuestNetworkPlan | undefined =
    mode === "pod"
      ? undefined
      : { mode, adapters, acknowledge: confirmed, dhcp: useDHCP };
  function update(next: GuestAdapter[]) {
    setAdapters(next);
    approve("");
  }
  function change(i: number, patch: Partial<GuestAdapter>) {
    update(adapters.map((a, j) => (i === j ? { ...a, ...patch } : a)));
  }
  function clear() {
    setMode("pod");
    update([]);
    setDHCP(false);
  }
  function problem() {
    if (!lan) return "";
    if (data.busy) return "Checking network definitions…";
    if (data.error || !data.data?.available)
      return "Check Multus access in this namespace";
    if (!adapters.length) return "Add a LAN adapter";
    const names = new Set(mode === "dual" ? ["default"] : []),
      macs = new Set<string>();
    for (const [i, a] of adapters.entries()) {
      const n = selected[i];
      if (!n)
        return a.uid
          ? "Network changed. Select the current definition."
          : "Choose a LAN network";
      if (n.issue || !n.bridge) return n.issue || "Choose a Linux bridge";
      if (!a.name || !validNamespace(a.name) || names.has(a.name))
        return "Use distinct interface names";
      names.add(a.name);
      const mac = a.macAddress?.toLowerCase();
      if (mac && (!validMAC(mac) || macs.has(mac)))
        return "Use distinct unicast MAC addresses";
      if (mac) macs.add(mac);
      if (n.hosts?.length && !n.hosts.includes(placement?.node ?? ""))
        return "Select a target node listed for " + n.name;
    }
    return confirmed ? "" : "Confirm LAN connectivity";
  }
  const issue = problem();
  const title =
    mode === "pod"
      ? "Default pod network"
      : (mode === "dual" ? "Pod + " : "LAN only · ") +
        adapters.map((a) => a.attachment || "Choose LAN").join(", ");
  const review = (
    <>
      {mode !== "lan" && <p>Default pod network · Masquerade</p>}
      {lan &&
        adapters.map((a, i) => (
          <p key={i}>
            <strong>
              {a.name} · {a.attachment}
            </strong>
            <br />
            {selected[i] && linkLabel(selected[i]!)} ·{" "}
            {a.model || "Default model"} · {a.macAddress || "Automatic MAC"}
          </p>
        ))}
      {lan && (
        <p>
          {mode === "lan" ? "No pod adapter. " : ""}
          {useDHCP
            ? "Cloud-init will request DHCPv4 on first boot."
            : "Configure addressing inside the guest."}{" "}
          Check the guest firewall for direct LAN traffic.
        </p>
      )}
    </>
  );
  const editor = (
    <section id="build-network" tabIndex={-1}>
      <h3>Networking</h3>
      <div
        className="network-modes"
        role="group"
        aria-label="Guest connectivity"
      >
        {options.map(([key, label, Icon]) => (
          <button
            key={key}
            type="button"
            aria-pressed={mode === key}
            onClick={() => {
              if (key !== "pod" && !adapters.length) update([fresh(0)]);
              setMode(key);
              approve("");
            }}
          >
            <Icon />
            {label}
          </button>
        ))}
      </div>
      <p>
        {mode === "pod"
          ? "Use Kubernetes networking with masquerade. Choose LAN only for a guest directly on your physical network."
          : mode === "lan"
            ? "Only LAN adapters will be visible in the guest. Pod port forwarding and pod network policies do not cover this path."
            : "Keep the pod adapter and add LAN access. Check the default route inside the guest."}
      </p>
      {lan && (
        <>
          <div className="vn-between">
            <strong>LAN adapters</strong>
            <button
              type="button"
              onClick={() => {
                approve("");
                refresh((v) => v + 1);
              }}
            >
              <RefreshCw />
              Refresh networks
            </button>
          </div>
          {data.error && <p role="alert">{data.error}</p>}
          {!data.busy && !items.length && (
            <p>
              Define a bridge under Networking → Virtual networks in{" "}
              {ns || "the VM namespace"}.
            </p>
          )}
          {adapters.map((a, i) => {
            const n = selected[i];
            return (
              <div className="guest-nic" key={i}>
                <div className="vn-between">
                  <strong>
                    {mode === "lan" && !i
                      ? "First adapter"
                      : "Adapter " + (i + 1 + (mode === "dual" ? 1 : 0))}
                  </strong>
                  {i > 0 && (
                    <button
                      type="button"
                      aria-label={"Move adapter " + (i + 1) + " up"}
                      onClick={() => {
                        const next = [...adapters];
                        next.splice(i, 1);
                        next.splice(i - 1, 0, a);
                        update(next);
                      }}
                    >
                      <ArrowUp />
                    </button>
                  )}
                  {adapters.length > 1 && (
                    <button
                      type="button"
                      aria-label={"Remove LAN adapter " + (i + 1)}
                      onClick={() => update(adapters.filter((_, j) => j !== i))}
                    >
                      <Trash2 />
                    </button>
                  )}
                </div>
                <label className="field">
                  LAN network
                  <select
                    aria-label="LAN network"
                    required
                    value={n?.uid ?? ""}
                    onChange={(e) => {
                      const def = items.find((v) => v.uid === e.target.value);
                      change(i, {
                        attachment: def?.name ?? "",
                        uid: def?.uid ?? "",
                        resourceVersion: def?.resourceVersion ?? "",
                      });
                    }}
                  >
                    <option value="">Choose a network in {ns}</option>
                    {items.map((v) => (
                      <option
                        key={v.uid}
                        value={v.uid}
                        disabled={!!v.issue || !v.bridge}
                      >
                        {v.name} · {v.issue || linkLabel(v)}
                        {v.fluxOwner ? " · Flux" : ""}
                      </option>
                    ))}
                  </select>
                </label>
                {n && (
                  <p>
                    {n.hosts?.length
                      ? "Declared hosts · " + n.hosts.join(", ")
                      : "Host coverage unknown. Check " +
                        n.bridge +
                        " on every eligible node."}{" "}
                    {n.fluxOwner && "Flux manages this definition."}
                  </p>
                )}
                <div className="builder-row">
                  <label className="field">
                    Interface name
                    <input
                      required
                      maxLength={63}
                      value={a.name}
                      onChange={(e) => change(i, { name: e.target.value })}
                    />
                  </label>
                  <label className="field">
                    Adapter model
                    <select
                      aria-label="Adapter model"
                      value={a.model}
                      onChange={(e) => change(i, { model: e.target.value })}
                    >
                      <option value="virtio">VirtIO</option>
                      <option value="e1000">Intel E1000</option>
                      <option value="e1000e">Intel E1000E</option>
                      <option value="">Cluster default</option>
                    </select>
                  </label>
                </div>
                <label className="field">
                  MAC address
                  <input
                    aria-label="MAC address"
                    placeholder="Automatic"
                    value={a.macAddress ?? ""}
                    onChange={(e) => change(i, { macAddress: e.target.value })}
                  />
                  <small>
                    Use this fixed address for a DHCP reservation. Clear for
                    automatic assignment.
                  </small>
                </label>
                <button
                  type="button"
                  onClick={() => change(i, { macAddress: randomMAC() })}
                >
                  Generate MAC
                </button>
              </div>
            );
          })}
          <button
            type="button"
            onClick={() => update([...adapters, fresh(adapters.length)])}
          >
            <Plus />
            Add LAN adapter
          </button>
          <h4>IP addressing</h4>
          <p>
            Use the LAN DHCP server or set a static address inside the guest.
            The bridge does not allocate addresses.
          </p>
          {canDHCP ? (
            <label className="vn-check">
              <input
                type="checkbox"
                checked={dhcp}
                onChange={(e) => setDHCP(e.target.checked)}
              />
              Request DHCPv4 with cloud-init on first boot
            </label>
          ) : (
            <p>
              Automatic first-boot DHCP setup requires one LAN-only adapter with
              a fixed MAC and a compatible disk image.
            </p>
          )}
          {useDHCP && (
            <p>
              Requires NoCloud network configuration v2. This supplies a new
              network configuration. Leave it off for appliances with their own
              setup.
            </p>
          )}
          <label className="vn-check">
            <input
              type="checkbox"
              checked={confirmed}
              onChange={(e) => approve(e.target.checked ? fingerprint : "")}
            />
            I verified the host bridges, VLAN access and MAC addresses for
            direct LAN traffic.
          </label>
          {issue && <p role="status">{issue}</p>}
        </>
      )}
    </section>
  );
  return { plan, editor, review, title, issue, clear };
}
