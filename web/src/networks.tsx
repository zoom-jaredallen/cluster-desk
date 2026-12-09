import { NameList } from "./components";
import { BridgeNetworks } from "./bridge-networks";
import { useState, useEffect } from "react";
import type { VM, VMNetworkChange, VMNetworks } from "./api/generated";
import "./networks.css";

async function request(vm: VM, change?: VMNetworkChange) {
  const response = await fetch(
    `/api/v1/namespaces/${encodeURIComponent(vm.namespace)}/vms/${encodeURIComponent(vm.name)}/networks`,
    {
      method: change ? "PATCH" : "GET",
      headers: {
        "X-ClusterDesk-VM-UID": vm.uid,
        ...(change && {
          "X-ClusterDesk-Request": "1",
          "Content-Type": "application/json",
        }),
      },
      body: change && JSON.stringify(change),
    },
  );
  if (!response.ok) {
    const body = await response.json().catch(() => ({}));
    throw Error(body.message || `Network request failed (${response.status})`);
  }
  return response;
}

export function VMNetworksPanel({
  vm,
  writable,
  admin,
}: {
  vm: VM;
  writable: boolean;
  admin: boolean;
}) {
  const [data, setData] = useState<VMNetworks>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [name, setName] = useState("");
  const [network, setNetwork] = useState("");
  const [model, setModel] = useState<VMNetworkChange["model"]>();
  const [mac, setMac] = useState("");
  const selected = data?.attachments.find((a) => a.name === network);
  const duplicate = data?.interfaces.some((nic) => nic.name === name);
  const editable = writable && vm.status === "Stopped" && !data?.readOnlyReason;

  useEffect(() => {
    void refresh();
  }, [vm.uid]);
  async function refresh(change?: VMNetworkChange) {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (change) {
        await request(vm, change);
        setNotice(
          `${change.action === "add" ? "Added" : "Removed"} ${change.name}. Changes apply on the next boot.`,
        );
      }
      setData(undefined);
      setName("");
      setNetwork("");
      setModel(undefined);
      setMac("");
      const response = await request(vm);
      setData(await response.json());
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load VM networks");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="vm-networks">
      <h3>Network interfaces</h3>
      <button disabled={!vm.uid || busy} onClick={() => void refresh()}>
        {data ? "Refresh networks" : "View networks"}
      </button>
      {!vm.uid && <p>Refresh the VM inventory to verify its identity.</p>}
      {busy && <p role="status">Updating networks…</p>}
      {notice && <p role="status">{notice}</p>}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {data && (
        <>
          <p>VM template · Changes apply on the next boot.</p>
          {!data.interfaces.length && <p>No interfaces configured.</p>}
          {data.interfaces.map((nic, index) => (
            <div className="vm-nic" key={index}>
              <div>
                <strong>{nic.name}</strong>
                <small>
                  {[nic.network, nic.binding, nic.model, nic.macAddress]
                    .filter(Boolean)
                    .join(" · ")}
                </small>
                {vm.interfaces
                  ?.filter((i) => i.name === nic.name)
                  .map((i, j) => (
                    <small key={j}>
                      Observed · {i.device || "Device unknown"} ·{" "}
                      {i.mac || "MAC unavailable"} ·{" "}
                      {i.address || "Address unknown"} ·{" "}
                      {i.source || "VMI status"}
                    </small>
                  ))}
                {!vm.interfaces?.some((i) => i.name === nic.name) && (
                  <small>No live interface report.</small>
                )}
                <small>
                  {nic.primary && nic.network === "Pod network"
                    ? "Primary network · Review selected pod policies for coverage."
                    : "Multus attachment · Policy enforcement is unverified. Multus alone does not enforce pod policy."}
                </small>
                {nic.reason && <small>{nic.reason}</small>}
              </div>
              {editable && nic.removable && !nic.primary && (
                <button
                  disabled={busy}
                  aria-label={`Remove interface ${nic.name}`}
                  onClick={() => {
                    if (
                      confirm(
                        `Remove ${nic.name} (${nic.network}) from ${vm.namespace}/${vm.name} on the next boot? The network attachment definition will be kept.`,
                      )
                    )
                      void refresh({
                        action: "remove",
                        name: nic.name,
                        resourceVersion: data.resourceVersion,
                      });
                  }}
                >
                  Remove
                </button>
              )}
            </div>
          ))}
          {data.readOnlyReason && <p>{data.readOnlyReason}</p>}
          {data.discoveryWarning && <p>{data.discoveryWarning}</p>}
          {!editable && !data.discoveryWarning && (
            <div>
              Network attachments in {vm.namespace} ·{" "}
              {data.attachments.length ? (
                <NameList
                  items={data.attachments.map((a) => a.name)}
                  label="attachments"
                />
              ) : (
                "None available"
              )}
            </div>
          )}
          {editable &&
            !data.discoveryWarning &&
            (!data.attachments.length ? (
              <p>No network attachments available in {vm.namespace}.</p>
            ) : (
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  if (!selected || duplicate) return;
                  void refresh({
                    action: "add",
                    name,
                    resourceVersion: data.resourceVersion,
                    attachment: selected.name,
                    attachmentUID: selected.uid,
                    attachmentVersion: selected.resourceVersion,
                    model,
                    macAddress: mac || undefined,
                  });
                }}
              >
                <fieldset disabled={busy}>
                  <legend>Add a secondary bridge interface</legend>
                  <label className="field">
                    Network attachment
                    <select
                      required
                      value={network}
                      onChange={(e) => setNetwork(e.target.value)}
                    >
                      <option value="">
                        Select a network in {vm.namespace}
                      </option>
                      {data.attachments.map((a) => (
                        <option key={a.uid} value={a.name}>
                          {a.name}
                        </option>
                      ))}
                    </select>
                    <small>
                      {selected?.plugin && (
                        <>
                          {selected.plugin}
                          {selected.ipam
                            ? " · IP allocation via " + selected.ipam
                            : ""}
                          .{" "}
                        </>
                      )}
                      Choose a network that supports KubeVirt bridge binding.
                    </small>
                  </label>
                  <label className="field">
                    Interface name
                    <input
                      required
                      maxLength={63}
                      pattern="[a-z0-9](([a-z0-9]|-)*[a-z0-9])?"
                      value={name}
                      onChange={(e) => setName(e.target.value)}
                    />
                    <small>
                      {duplicate
                        ? "This name is already in use."
                        : "Use lowercase letters, digits and internal hyphens."}
                    </small>
                  </label>
                  <details className="adapter-options">
                    <summary>Adapter options</summary>
                    <label className="field">
                      Adapter model
                      <select
                        value={model || ""}
                        onChange={(e) =>
                          setModel(
                            (e.target.value ||
                              undefined) as VMNetworkChange["model"],
                          )
                        }
                      >
                        <option value="">Cluster default</option>
                        <option value="virtio">VirtIO</option>
                        <option value="e1000">Intel E1000</option>
                        <option value="e1000e">Intel E1000E</option>
                      </select>
                      <small>
                        Choose a device supported by the host and guest drivers.
                      </small>
                    </label>
                    <label className="field">
                      MAC address (optional)
                      <input
                        value={mac}
                        maxLength={17}
                        placeholder="02:00:00:00:00:01"
                        pattern="([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}"
                        onChange={(e) => setMac(e.target.value)}
                      />
                      <small>
                        Leave blank for automatic allocation. A manual address
                        must be unique on the network.
                      </small>
                    </label>
                  </details>
                  <button
                    className="primary"
                    disabled={!selected || !name || duplicate}
                  >
                    Add interface
                  </button>
                </fieldset>
              </form>
            ))}
        </>
      )}
      <BridgeNetworks
        namespace={vm.namespace}
        admin={writable && admin}
        changed={() => void refresh()}
      />
    </section>
  );
}
