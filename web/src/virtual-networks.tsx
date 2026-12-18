import { applicationName } from "./brand";
import { IconButton } from "./vm-tool-button";
import { useState } from "react";
import { GitBranch, Globe, Network, Plus, Trash2 } from "lucide-react";
import { Drawer, PageActions, Pair } from "./components";
import { NamespaceField } from "./access";
import { validNamespace } from "./model";
import { guestURL } from "./vm-route";
import { BridgeNetworks } from "./bridge-networks";
import { bridgeURL } from "./guest-network";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import type { BridgeInventory, BridgeNetwork, VM } from "./api/generated";

type Row = {
  name: string;
  namespace: string;
  id: string;
  definition?: BridgeNetwork;
  guests: VM[];
};
function connection(r: Row) {
  return (
    r.definition?.bridge ||
    r.definition?.plugin ||
    (r.definition ? "Unknown" : "Pod network")
  );
}
function tag(r: Row) {
  return r.definition?.vlan
    ? "VLAN " + r.definition.vlan
    : r.definition?.bridge
      ? "Untagged"
      : "";
}
function address(r: Row) {
  return !r.definition
    ? "Cluster"
    : r.definition.ipam || (r.definition.bridge ? "Guest" : "Unknown");
}
function owner(r: Row) {
  const n = r.definition;
  return !n
    ? "Kubernetes"
    : n.fluxOwner
      ? "Flux"
      : n.managed
        ? applicationName()
        : "External";
}
export function VirtualNetworks({
  namespace,
  revision,
  vms,
  partial,
  allowed,
  admin,
  writable,
}: {
  namespace: string;
  revision: number;
  vms?: VM[];
  partial: boolean;
  allowed?: string[];
  admin: boolean;
  writable: (ns: string) => boolean;
}) {
  const [rev, refresh] = useState(0),
    [selected, select] = useState(""),
    [create, open] = useState(false),
    [ns, setNS] = useState(namespace || allowed?.[0] || ""),
    [remove, setRemove] = useState<BridgeNetwork>(),
    [notice, setNotice] = useState("");
  const data = useData<BridgeInventory>(bridgeURL(namespace), revision + rev);
  const refs = new Map<string, VM[]>();
  for (const v of vms ?? [])
    for (const key of [
      ...(v.networkRefs ?? []),
      ...(v.podNetwork ? ["pod"] : []),
    ]) {
      if (!refs.has(key)) refs.set(key, []);
      refs.get(key)!.push(v);
    }
  const rows: Row[] = [
    {
      name: "Default pod network",
      namespace: "Cluster",
      id: "pod",
      guests: refs.get("pod") ?? [],
    },
    ...(data.data?.items ?? []).map((n) => ({
      name: n.name,
      namespace: n.namespace || namespace,
      id: n.uid,
      definition: n,
      guests: refs.get((n.namespace || namespace) + "/" + n.name) ?? [],
    })),
  ];
  const current = rows.find((r) => r.id === selected),
    n = current?.definition;
  const view = useRows<Row>({
    name: "Virtual networks",
    rows,
    share: true,
    placeholder: "Search networks, namespaces, bridges or subnets",
    extra: (r) => [
      r.definition?.fluxOwner,
      r.definition?.hosts?.join(" "),
      r.guests.map((v) => v.name).join(" "),
    ],
    facets: [
      { key: "owner", label: "Owner", all: "All owners", value: owner },
      {
        key: "scope",
        label: "Namespace",
        all: "All in scope",
        value: (r) => r.namespace,
      },
    ],
    columns: [
      {
        key: "name",
        label: "Network",
        value: (r) => r.name,
        render: (r) => (
          <button className="vn-link" onClick={() => select(r.id)}>
            {r.definition ? <Globe /> : <Network />}
            {r.name}
          </button>
        ),
      },
      { key: "ns", label: "Namespace", value: (r) => r.namespace },
      {
        key: "bridge",
        label: "Connection",
        value: (r) => connection(r) + " " + tag(r),
        render: (r) => (
          <div>
            {connection(r)}
            <small>{tag(r)}</small>
          </div>
        ),
      },
      {
        key: "ip",
        label: "Addressing",
        value: (r) => address(r) + " " + (r.definition?.subnet || ""),
        render: (r) => (
          <div>
            {address(r)}
            <small>{r.definition?.subnet}</small>
          </div>
        ),
      },
      {
        key: "guests",
        label: "Visible VMs",
        value: (r) => (vms && !partial ? r.guests.length : "—"),
      },
      {
        key: "owner",
        label: "Owner",
        value: owner,
        render: (r) =>
          r.definition?.fluxOwner ? (
            <span title={r.definition.fluxOwner} className="vn-flux">
              <GitBranch />
              Flux
            </span>
          ) : (
            owner(r)
          ),
      },
    ],
  });
  function close() {
    open(false);
    setRemove(undefined);
    select("");
  }
  function changed() {
    setNotice(
      remove
        ? "Removal requested. Refresh to check completion."
        : "Network created in " +
            ns +
            ". Choose it during VM creation or attach it to a stopped guest.",
    );
    refresh((v) => v + 1);
  }
  return (
    <>
      <PageActions>
        {admin && (
          <IconButton
            name="Create network"
            icon={<Plus />}
            className="primary"
            onClick={() => {
              setNotice("");
              open(true);
            }}
          />
        )}
      </PageActions>
      {notice && (
        <p role="status" className="notice">
          {notice}
        </p>
      )}
      {data.busy && <p role="status">Loading network definitions…</p>}
      {data.error && (
        <p role="alert" className="error">
          {data.error}{" "}
          {!namespace && "Try selecting a namespace to use scoped permissions."}
        </p>
      )}
      {data.data && !data.data.available && (
        <p className="notice">
          Multus definitions are unavailable. Check the network attachment API.
        </p>
      )}
      {(partial || !vms) && (
        <p className="notice">
          VM visibility is incomplete. Counts are unavailable. References cover
          visible templates only.
        </p>
      )}
      <section className="panel vn-directory">
        <RowTable
          view={view}
          rowKey={(r) => r.id}
          activateRow={(r) => select(r.id)}
          empty="No matching virtual networks."
        />
      </section>
      {create && (
        <Drawer title="Create virtual network" onClose={close}>
          <NamespaceField
            value={ns}
            allowed={allowed}
            scopeLocked={!!namespace}
            onChange={setNS}
          />
          {ns && validNamespace(ns) && writable(ns) && (
            <BridgeNetworks
              key={ns}
              namespace={ns}
              admin
              initial="create"
              changed={changed}
              close={close}
            />
          )}
        </Drawer>
      )}
      {remove && (
        <Drawer title="Remove virtual network" onClose={close}>
          <BridgeNetworks
            namespace={remove.namespace || namespace}
            admin
            initial={remove}
            changed={changed}
            close={close}
          />
        </Drawer>
      )}
      {selected && !remove && (
        <Drawer title={current?.name || "Network unavailable"} onClose={close}>
          {!current ? (
            <p>Refresh and select the current network definition.</p>
          ) : (
            <>
              <Pair name="Namespace">{current.namespace}</Pair>
              <Pair name="Owner">
                {n?.fluxOwner ? "Flux · " + n.fluxOwner : owner(current)}
              </Pair>
              {n ? (
                <>
                  <Pair name="Bridge">{n.bridge || "Unavailable"}</Pair>
                  <Pair name="VLAN">
                    {n.vlan || (n.bridge ? "Untagged" : "Unknown")}
                  </Pair>
                  <Pair name="Declared subnet">
                    {n.subnet || "Unspecified"}
                  </Pair>
                  <Pair name="Eligible hosts">
                    {n.hosts?.join(", ") || "Verify on each host"}
                  </Pair>
                  {n.issue ? (
                    <p className="notice">{n.issue}</p>
                  ) : (
                    <p>
                      Use the LAN DHCP server or configure a static address
                      inside the guest. Verify the uplink, VLAN and guest
                      firewall before starting.
                    </p>
                  )}
                  {n.fluxOwner && (
                    <p>
                      Change this shared definition in its Flux source.{" "}
                      <a href="#/gitops">Open delivery</a>
                    </p>
                  )}
                </>
              ) : (
                <p>
                  {applicationName()} uses masquerade for the default pod adapter on
                  new VMs. Select LAN only to omit it.
                </p>
              )}
              <h3>VM references</h3>
              {current.guests.length ? (
                current.guests.map((v) => (
                  <p key={v.uid}>
                    <a href={guestURL(v, "Network")}>
                      {v.namespace}/{v.name}
                    </a>{" "}
                    · {v.status}
                    {v.node && " · " + v.node}
                  </p>
                ))
              ) : (
                <p>No visible VM template references this network.</p>
              )}
              <p>
                References show configuration. A running guest or a listed host
                does not establish DHCP availability.
              </p>
              {n?.managed && writable(current.namespace) && (
                <button
                  disabled={!!current.guests.length}
                  onClick={() => setRemove(n)}
                >
                  <Trash2 size={16} />
                  Remove network
                </button>
              )}
            </>
          )}
        </Drawer>
      )}
    </>
  );
}
