import { applicationName } from "./brand";
import { useData } from "./use-data";
import type { GitConnection } from "./api/generated";
import { PermissionButton } from "./permission-button";
import { useRef, useState } from "react";
import type {
  BridgeInventory,
  BridgeNetwork,
  BridgeCreate,
  BridgeRemoval,
} from "./api/generated";

type Mode = "list" | "create" | "review" | BridgeNetwork;
export function BridgeNetworks({
  namespace,
  admin,
  changed,
  initial,
  close,
}: {
  namespace: string;
  admin: boolean;
  changed: () => void;
  initial?: "create" | BridgeNetwork;
  close?: () => void;
}) {
  const [data, setData] = useState<BridgeInventory>();
  const [mode, setMode] = useState<Mode>(initial ?? "list");
  const [name, setName] = useState("");
  const [bridge, setBridge] = useState("");
  const [vlan, setVlan] = useState(""),
    [subnet, setSubnet] = useState(""),
    [hosts, setHosts] = useState(""),
    [manifest, setManifest] = useState("");
  const git = useData<GitConnection>(
    manifest ? "/api/v1/git/connection" : "",
    0,
  );
  const details = {
    vlan: vlan ? Number(vlan) : undefined,
    subnet: subnet.trim() || undefined,
    hosts: hosts.trim() ? hosts.trim().split(/[\s,]+/) : undefined,
  };
  const [confirmation, confirm] = useState("");
  const [acknowledge, ack] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  const url =
    "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/bridge-networks";
  const removal = typeof mode === "object" ? mode : undefined;
  const expected = removal?.name ?? namespace;
  function choose(next: Mode) {
    if (next === "list" && initial) {
      close?.();
      return;
    }
    setManifest("");
    setMode(next);
    confirm("");
    ack(false);
    setNotice("");
    setError("");
    if (next === "list") requestAnimationFrame(() => opener.current?.focus());
  }
  async function request(
    method: string,
    body?: BridgeCreate | BridgeRemoval,
    suffix = "",
  ) {
    const response = await fetch(url + suffix, {
      method,
      cache: "no-store",
      headers: body
        ? { "Content-Type": "application/json", "X-ClusterDesk-Request": "1" }
        : undefined,
      body: body && JSON.stringify(body),
    });
    if (!response.ok) {
      if (response.status === 401)
        window.dispatchEvent(new Event("clusterdesk-session-expired"));
      throw Error(
        (await response.json().catch(() => ({}))).message ||
          "Network request failed (" + response.status + ")",
      );
    }
    return response;
  }
  async function load(write = false) {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (write) {
        if (
          !admin ||
          !acknowledge ||
          confirmation !== expected ||
          (!removal && mode !== "review")
        )
          return;
        if (removal)
          await request("DELETE", {
            name: removal.name,
            uid: removal.uid,
            resourceVersion: removal.resourceVersion,
            confirmName: confirmation,
            acknowledge,
          });
        else
          await request("POST", {
            name,
            bridge,
            ...details,
            confirmNamespace: confirmation,
            acknowledge,
          });
        if (initial) {
          changed();
          close?.();
          return;
        }
        choose("list");
        setNotice(
          removal
            ? "Removal requested for " + removal.name + ". Refresh to confirm."
            : "Created " + name + ". Attach it separately to a stopped VM.",
        );
        setName("");
        setBridge("");
        setVlan("");
        setSubnet("");
        setHosts("");
        changed();
      }
      setData(await (await request("GET")).json());
    } catch (e) {
      if (!write) {
        setMode("list");
        setData(undefined);
      }
      setError(
        e instanceof Error
          ? e.message
          : "Refresh the network inventory before retrying.",
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <section
      className="bridge-definitions"
      aria-label="Namespace network definitions"
    >
      {!initial && (
        <button
          ref={opener}
          disabled={busy || mode !== "list"}
          onClick={() => void load()}
        >
          {data ? "Refresh definitions" : "Namespace networks"}
        </button>
      )}
      {busy && <p role="status">Checking network definitions…</p>}
      {notice && <p role="status">{notice}</p>}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {data && !data.available && (
        <p>
          The Multus definition API is unavailable. Check the network plugin
          installation.
        </p>
      )}
      {(initial || data?.available) && (
        <>
          <h4>Network definitions in {namespace}</h4>
          {mode === "list" && data && (
            <>
              {!data.items.length && (
                <p>No network definitions in this namespace.</p>
              )}
              {data.items.map((item) => (
                <div className="vm-nic" key={item.uid}>
                  <div>
                    <strong>{item.name}</strong>
                    <small>
                      {[
                        item.plugin || "Plugin unknown",
                        item.bridge,
                        item.managed ? applicationName() : "Managed elsewhere",
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    </small>
                  </div>
                  {admin && item.managed && (
                    <PermissionButton
                      namespace={namespace}
                      permission="bridgeDelete"
                      resourceName={item.name}
                      aria-label={"Remove " + item.name}
                      onClick={() => choose(item)}
                    >
                      Remove
                    </PermissionButton>
                  )}
                </div>
              ))}
              {admin && (
                <PermissionButton
                  namespace={namespace}
                  permission="bridgeCreate"
                  onClick={() => choose("create")}
                >
                  Define bridge
                </PermissionButton>
              )}
            </>
          )}
          {admin && mode === "create" && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                choose("review");
              }}
            >
              <p>
                Use an existing Linux bridge on every eligible node. Verify
                Multus and the bridge CNI plugin first. This network assigns no
                IP addresses. Configure addressing in the guest.
              </p>
              <label className="field">
                Definition name
                <input
                  autoFocus
                  required
                  maxLength={63}
                  pattern="^[a-z0-9]([a-z0-9\-]*[a-z0-9])?$"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>
              <label className="field">
                Existing node bridge
                <input
                  required
                  maxLength={15}
                  pattern="[A-Za-z][A-Za-z0-9_.\-]{0,14}"
                  placeholder="br-lab"
                  value={bridge}
                  onChange={(e) => setBridge(e.target.value)}
                />
              </label>
              <label className="field">
                VLAN ID (optional)
                <input
                  type="number"
                  min={1}
                  max={4094}
                  step={1}
                  placeholder="Untagged"
                  value={vlan}
                  onChange={(e) => setVlan(e.target.value)}
                />
                <small>
                  For a tagged uplink, confirm the switch and bridge allow this
                  VLAN. The guest receives untagged traffic.
                </small>
              </label>
              <label className="field">
                LAN subnet (optional)
                <input
                  placeholder="192.168.50.0/23"
                  value={subnet}
                  onChange={(e) => setSubnet(e.target.value)}
                />
                <small>
                  For reference only. Configure DHCP on the LAN or assign
                  addresses inside guests.
                </small>
              </label>
              <label className="field">
                Eligible hosts (optional)
                <input
                  value={hosts}
                  onChange={(e) => setHosts(e.target.value)}
                  placeholder="Node names separated by commas"
                />
                <small>
                  List verified hosts to require a matching target node in
                  {applicationName()}. Leave empty if you manage placement separately.
                </small>
              </label>
              {bridge === "lo" && (
                <p role="alert">Choose a bridge other than loopback.</p>
              )}
              <div className="bridge-actions">
                <button
                  className="primary"
                  disabled={!name || !bridge || bridge === "lo"}
                >
                  Review definition
                </button>
                <button type="button" onClick={() => choose("list")}>
                  Cancel
                </button>
              </div>
            </form>
          )}
          {admin && (mode === "review" || removal) && (
            <form
              className="bridge-review"
              onSubmit={(e) => {
                e.preventDefault();
                void load(true);
              }}
            >
              <h4>
                {removal
                  ? "Remove " + namespace + "/" + removal.name
                  : "Create " + namespace + "/" + name}
              </h4>
              <p>
                {removal
                  ? "Removal affects future attachments. " + applicationName() + " checks standard workload and guest references across namespaces. External controllers, saved templates and concurrent changes can still refer to this name."
                  : "Guests attached later can reach the layer-two network on " +
                    bridge +
                    ". The plugin may create a missing bridge when attaching. This action only registers the definition."}
              </p>
              {!removal && (
                <>
                  <p>
                    {vlan ? "VLAN " + vlan : "Untagged"} ·{" "}
                    {subnet || "Subnet unspecified"} · {hosts || "No host list"}
                  </p>
                  <details>
                    <summary>Manage through Flux</summary>
                    <p>
                      Prepare a new definition for your Git repository. Add it
                      to the owning Kustomization, review and merge there. Skip
                      direct creation below.
                    </p>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={async () => {
                        setBusy(true);
                        setError("");
                        try {
                          const r = await request(
                            "POST",
                            {
                              name,
                              bridge,
                              ...details,
                              confirmNamespace: namespace,
                              acknowledge: false,
                            },
                            "/manifest",
                          );
                          setManifest((await r.json()).yaml);
                        } catch (e) {
                          setError(
                            e instanceof Error ? e.message : "Preview failed",
                          );
                        } finally {
                          setBusy(false);
                        }
                      }}
                    >
                      Prepare Git manifest
                    </button>
                    {manifest && (
                      <>
                        <pre className="vn-manifest">{manifest}</pre>
                        <button
                          type="button"
                          onClick={() => {
                            const a = document.createElement("a");
                            a.href = URL.createObjectURL(
                              new Blob([manifest], {
                                type: "application/yaml",
                              }),
                            );
                            a.download = name + ".yaml";
                            a.click();
                            setTimeout(() => URL.revokeObjectURL(a.href), 1000);
                          }}
                        >
                          Download YAML
                        </button>{" "}
                        {git.data?.repository && (
                          <a
                            target="_blank"
                            rel="noreferrer"
                            href={"https://github.com/" + git.data.repository}
                          >
                            Open configured repository
                          </a>
                        )}
                      </>
                    )}
                  </details>
                </>
              )}
              <label className="bridge-check">
                <input
                  type="checkbox"
                  required
                  disabled={busy}
                  checked={acknowledge}
                  onChange={(e) => ack(e.target.checked)}
                />
                {removal
                  ? "I checked external consumers and coordinated changes."
                  : "I verified the bridge and CNI plugin on every eligible node."}
              </label>
              <label className="field">
                {removal ? "Confirm definition" : "Confirm namespace"}
                <input
                  autoFocus
                  autoComplete="off"
                  placeholder={expected}
                  required
                  value={confirmation}
                  disabled={busy}
                  onChange={(e) => confirm(e.target.value)}
                />
              </label>
              <div className="bridge-actions">
                <PermissionButton
                  namespace={namespace}
                  permission={removal ? "bridgeDelete" : "bridgeCreate"}
                  resourceName={removal?.name}
                  className={removal ? "bridge-remove" : "primary"}
                  disabled={busy || !acknowledge || confirmation !== expected}
                >
                  {removal ? "Remove definition" : "Create definition"}
                </PermissionButton>
                {!removal && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => choose("create")}
                  >
                    Back
                  </button>
                )}
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => choose("list")}
                >
                  Cancel
                </button>
              </div>
            </form>
          )}
        </>
      )}
    </section>
  );
}
