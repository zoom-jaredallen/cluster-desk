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
}: {
  namespace: string;
  admin: boolean;
  changed: () => void;
}) {
  const [data, setData] = useState<BridgeInventory>();
  const [mode, setMode] = useState<Mode>("list");
  const [name, setName] = useState("");
  const [bridge, setBridge] = useState("");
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
    setMode(next);
    confirm("");
    ack(false);
    setNotice("");
    setError("");
    if (next === "list") requestAnimationFrame(() => opener.current?.focus());
  }
  async function request(method: string, body?: BridgeCreate | BridgeRemoval) {
    const response = await fetch(url, {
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
            confirmNamespace: confirmation,
            acknowledge,
          });
        choose("list");
        setNotice(
          removal
            ? "Removal requested for " + removal.name + ". Refresh to confirm."
            : "Created " + name + ". Attach it separately to a stopped VM.",
        );
        setName("");
        setBridge("");
        changed();
      }
      setData(await (await request("GET")).json());
    } catch (e) {
      setMode("list");
      setData(undefined);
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
      <button
        ref={opener}
        disabled={busy || mode !== "list"}
        onClick={() => void load()}
      >
        {data ? "Refresh definitions" : "Namespace networks"}
      </button>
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
      {data?.available && (
        <>
          <h4>Network definitions in {namespace}</h4>
          {mode === "list" && (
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
                        item.managed ? "Cluster Desk" : "Managed elsewhere",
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
                  ? "Removal affects future attachments. Cluster Desk checks standard workload and guest references across namespaces. External controllers, saved templates and concurrent changes can still refer to this name."
                  : "Guests attached later can reach the layer-two network on " +
                    bridge +
                    ". The plugin may create a missing bridge when attaching. This action only registers the definition."}
              </p>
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
