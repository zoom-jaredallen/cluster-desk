import { guestURL } from "./vm-route";
import { Monitor } from "lucide-react";
import { VMAddresses, addressText } from "./vm-addresses";
import { Badge, Status } from "./components";
import { arch, fmt, quantityGiB, displayCapacity } from "./model";
import type { Snapshot, VM, Disk, Host, ModuleItem, Page } from "./model";
import { FluxMark } from "./git-vm";
import { VMToolbar } from "./vm-toolbar";
import { useRows, RowTable, type Column, type Facet } from "./resource-table";
import { sameVM } from "./vm-operations";
export type Selection =
  | { type: "vms"; item: VM }
  | { type: "disks"; item: Disk }
  | { type: "nodes"; item: Host }
  | { type: "module"; item: ModuleItem };
type Props = {
  fleet?: {
    admin: boolean;
    selection: VM[];
    setSelection: (v: VM[]) => void;
    cols: string[];
    inventory: VM[];
  };
  canManage: (ns: string) => boolean;
  refresh: () => void;
  page: Page;
  s: Snapshot;
  items: ModuleItem[];
  select: (s: Selection) => void;
};
export function Catalog({
  page,
  s,
  items,
  select,
  canManage,
  refresh,
  fleet,
}: Props) {
  const entries: Selection[] =
    page === "vms"
      ? s.vms.map((item) => ({ type: "vms", item }))
      : page === "disks"
        ? s.disks.map((item) => ({ type: "disks", item }))
        : page === "nodes"
          ? s.nodes.map((item) => ({ type: "nodes", item }))
          : items.map((item) => ({ type: "module", item }));
  const scope = (e: Selection) =>
    "namespace" in e.item ? e.item.namespace : "";
  const state = (e: Selection) =>
    e.type === "disks" ? e.item.phase : e.type === "nodes" ? "" : e.item.status;
  const host = (e: Selection) =>
    e.type === "vms"
      ? e.item.hostArch || (!e.item.node ? "Unassigned" : "Unknown")
      : e.type === "nodes"
        ? e.item.arch
        : "";
  const capacity = (e: Selection) =>
    e.type === "disks" ? e.item.claimRequest || e.item.capacity : "";
  const columns: Column<Selection>[] = [
    {
      key: "name",
      label:
        page === "vms"
          ? "Virtual machine"
          : page === "nodes"
            ? "Node"
            : page === "disks"
              ? "DataVolume"
              : "Resource",
      value: (e) => e.item.name,
      render: (e) => (
        <div className="name-cell">
          {e.type === "vms" && <Monitor size={17} />}
          <div>
            <button
              className="resource-name"
              data-guest={e.type === "vms" ? e.item.uid : undefined}
              onClick={() => select(e)}
            >
              {e.item.name}
            </button>
            {(e.type === "vms" || e.type === "disks") && (
              <FluxMark owner={e.item.fluxOwner} />
            )}
            {scope(e) && <small>{scope(e)}</small>}
          </div>
        </div>
      ),
    },
  ];
  const facets: Facet<Selection>[] = [];
  const status: Column<Selection> = {
    key: "status",
    label: page === "disks" ? "Phase" : "Status",
    value: state,
    render: (e) => (
      <>
        <Status value={state(e)} />
        {e.type === "disks" &&
          e.item.phase !== "Succeeded" &&
          e.item.transferProgress &&
          " · " + e.item.transferProgress}
      </>
    ),
  };
  if (page === "vms" || page === "nodes") {
    facets.push({
      key: "arch",
      label: "Host architecture filter",
      all: "All architectures",
      value: host,
      display: (v) => (["Unassigned", "Unknown"].includes(v) ? v : arch(v)),
    });
    if (page === "vms")
      columns.push({
        ...status,
        render: (e) => (
          <>
            <Status value={state(e)} />
            {e.type === "vms" &&
              e.item.uid &&
              (/error|failed|failure|backoff|unschedulable|unknown|notfound|waitingforvolume|invalid/i.test(
                e.item.status,
              ) ||
                (e.item.status === "Running" && e.item.ready === false)) && (
                <small>
                  <a href={guestURL(e.item, "Events")}>Check events</a>
                </small>
              )}
          </>
        ),
      });
    columns.push({
      key: "arch",
      label: page === "vms" ? "Host architecture" : "Architecture",
      value: host,
      render: (e) =>
        ["Unknown", "Unassigned"].includes(host(e)) ? (
          host(e)
        ) : (
          <Badge value={host(e)} />
        ),
    });
    if (page === "vms") {
      const node = (e: Selection) => (e.type === "vms" ? e.item.node : "");
      columns.push(
        {
          key: "node",
          label: "Host node",
          value: node,
          render: (e) => <span className="mono">{node(e) || "—"}</span>,
        },
        {
          key: "guest",
          label: "Guest architecture",
          value: (e) => (e.type === "vms" ? arch(e.item.guestArch) : ""),
        },
      );
      facets.push({
        key: "node",
        label: "Filter host node",
        all: "All nodes",
        value: (e) => node(e) || "Unassigned",
      });
    } else {
      columns.push(
        {
          key: "cpu",
          label: "CPU capacity",
          value: (e) => (e.type === "nodes" ? e.item.cpuCores : null),
          render: (e) => e.type === "nodes" && fmt(e.item.cpuCores),
        },
        {
          key: "memory",
          label: "Memory capacity",
          value: (e) => (e.type === "nodes" ? e.item.memoryGiB : null),
          render: (e) =>
            e.type === "nodes" && e.item.memoryGiB != null
              ? fmt(e.item.memoryGiB) + " GiB"
              : "Unavailable",
        },
      );
    }
  } else if (page === "disks") {
    const storage = (e: Selection) =>
      e.type === "disks" ? e.item.storageClass : "";
    columns.push(
      status,
      {
        key: "capacity",
        label: "Capacity",
        value: (e) => displayCapacity(capacity(e)),
        sort: (e) => quantityGiB(capacity(e)),
        render: (e) => (
          <span
            title={
              (e.type === "disks" && e.item.claimRequest
                ? "PVC request"
                : "Original DataVolume request") +
              " · " +
              (capacity(e) || "Unavailable")
            }
          >
            {displayCapacity(capacity(e))}
          </span>
        ),
      },
      {
        key: "storage",
        label: "Storage class",
        value: storage,
        render: (e) => storage(e) || "—",
      },
    );
    facets.push({
      key: "storage",
      label: "Filter storage class",
      all: "All storage classes",
      value: (e) => storage(e) || "Unspecified",
    });
  } else {
    const kind = (e: Selection) => (e.type === "module" ? e.item.kind : "");
    columns.push(
      {
        key: "kind",
        label: "Kind",
        value: kind,
        render: (e) => <span className="resource-kind">{kind(e)}</span>,
      },
      status,
      {
        key: "detail",
        label: "Detail",
        value: (e) => (e.type === "module" ? e.item.detail : ""),
        render: (e) =>
          e.type === "module" && e.item.detail ? (
            <span className="resource-detail" title={e.item.detail}>
              {e.item.detail}
            </span>
          ) : (
            "—"
          ),
      },
    );
    facets.push({
      key: "kind",
      label: page === "workloads" ? "Workload type filter" : "Filter kind",
      all: page === "workloads" ? "All workload types" : "All kinds",
      value: kind,
    });
  }
  if (page !== "nodes")
    facets.push({
      key: "status",
      label: "Filter status",
      all: "All statuses",
      value: state,
    });
  if (fleet) {
    const value = (key: string, e: Selection) => {
      if (e.type !== "vms") return "";
      const v = e.item;
      switch (key) {
        case "application":
          return v.application;
        case "address":
          return addressText(v);
        case "compute":
          return [v.vcpus ? v.vcpus + " vCPU" : "", v.guestMemory]
            .filter(Boolean)
            .join(" · ");
        case "disks":
          return v.diskNames?.length;
      }
    };
    for (const [key, label] of Object.entries({
      application: "Application",
      address: "IP addresses",
      compute: "Configured compute",
      disks: "Disks",
    }))
      columns.push({
        key,
        label,
        value: (e) => value(key, e),
        ...(key === "address"
          ? {
              render: (e: Selection) =>
                e.type === "vms" ? <VMAddresses vm={e.item} /> : null,
            }
          : {}),
      });
  }
  const view = useRows({
    name:
      page === "vms"
        ? "virtual machines"
        : page === "disks"
          ? "disks"
          : page === "nodes"
            ? "nodes"
            : "resources",
    rows: entries,
    columns: fleet
      ? columns.filter(
          (c) =>
            ["name", "status"].includes(c.key) || fleet.cols.includes(c.key),
        )
      : columns,
    sharePage: !!fleet,
    facets,
    share: true,
    searchLabel: "Search resources",
    placeholder:
      page === "vms" ? "Search VMs, nodes or namespaces…" : "Search resources…",
    extra: (e) => [
      scope(e),
      ...(e.type === "module"
        ? Object.values(e.item.fields || {})
        : e.type === "vms"
          ? [
              ...(e.item.diskNames || []),
              e.item.application,
              e.item.node,
              e.item.guestArch,
              e.item.hostArch,
              ...(e.item.interfaces || []).map((i) => i.address),
            ]
          : e.type === "disks"
            ? [
                capacity(e),
                e.item.format,
                e.item.volumeMode,
                e.item.transferProgress,
              ]
            : ["GiB"]),
    ],
  });
  const shown = view.shown;
  const selection = fleet?.selection ?? [],
    setSelection = fleet?.setSelection ?? (() => {});
  const selectable = shown.flatMap((e) =>
    e.type === "vms" && e.item.uid ? [e.item] : [],
  );
  const picked = (vm: VM) => selection.some((x) => sameVM(x, vm));
  const all = selectable.length > 0 && selectable.every(picked);
  function toggle(vms: VM[], on: boolean) {
    setSelection(
      on
        ? [...selection, ...vms.filter((v) => !picked(v))].slice(0, 50)
        : selection.filter((x) => !vms.some((v) => sameVM(x, v))),
    );
  }
  // Selection also opens read-only details. Each mutation checks write scope.
  const multiselect = page === "vms" && !!fleet;
  const running = s.vms.filter((v) => v.status === "Running"),
    arm = running.filter((v) => v.hostArch?.toLowerCase() === "arm64").length,
    amd = running.filter((v) => v.hostArch?.toLowerCase() === "amd64").length,
    other = running.length - arm - amd;
  return (
    <>
      {page === "vms" && (
        <div className="fleet-stats" aria-label="Running VM placement">
          Running VM placement <span>ARM64 {arm}</span>
          <span>AMD64 {amd}</span>
          {other > 0 && <span>Unknown {other}</span>}
        </div>
      )}
      <section className={fleet ? "panel vm-inventory" : "panel"}>
        <RowTable
          view={view}
          rowKey={(e) =>
            scope(e) +
            "/" +
            (e.type === "module" ? e.item.kind : "") +
            "/" +
            e.item.name
          }
          empty="No resources visible in this scope."
          above={
            fleet && (
              <VMToolbar
                disks={s.disks}
                admin={fleet.admin}
                hidden={
                  selection.filter((v) => !selectable.some((x) => sameVM(x, v)))
                    .length
                }
                selection={selection}
                inventory={fleet?.inventory ?? s.vms}
                canManage={canManage}
                clear={() => setSelection([])}
                refresh={refresh}
              />
            )
          }
          activateRow={
            multiselect
              ? (e) => {
                  if (e.type === "vms" && e.item.uid) setSelection([e.item]);
                }
              : undefined
          }
          selection={
            multiselect
              ? {
                  head: (
                    <input
                      type="checkbox"
                      aria-label="Select VMs on this page"
                      checked={all}
                      ref={(node) => {
                        if (node)
                          node.indeterminate = !all && selectable.some(picked);
                      }}
                      disabled={
                        !selectable.length || (!all && selection.length === 50)
                      }
                      onChange={(e) => toggle(selectable, e.target.checked)}
                    />
                  ),
                  cell: (e) =>
                    e.type === "vms" && (
                      <input
                        type="checkbox"
                        aria-label={
                          "Select " + e.item.namespace + "/" + e.item.name
                        }
                        checked={picked(e.item)}
                        disabled={
                          !e.item.uid ||
                          (!picked(e.item) && selection.length === 50)
                        }
                        onChange={(event) =>
                          toggle([e.item], event.target.checked)
                        }
                      />
                    ),
                }
              : undefined
          }
        />
      </section>
    </>
  );
}

/** Resolve drawer identities against the latest authorized inventory after a refresh. */
export function lookupSelection(
  selected: Selection,
  s: Snapshot,
  items: ModuleItem[],
): Selection | undefined {
  switch (selected.type) {
    case "nodes": {
      const item = s.nodes.find((n) => n.name === selected.item.name);
      return item && { type: "nodes", item };
    }
    case "vms": {
      const item = s.vms.find(
        (v) =>
          v.uid === selected.item.uid &&
          v.name === selected.item.name &&
          v.namespace === selected.item.namespace,
      );
      return item && { type: "vms", item };
    }
    case "disks": {
      const item = s.disks.find(
        (d) =>
          d.uid === selected.item.uid &&
          d.name === selected.item.name &&
          d.namespace === selected.item.namespace,
      );
      return item && { type: "disks", item };
    }
    case "module": {
      const item = items.find(
        (i) =>
          i.name === selected.item.name &&
          i.namespace === selected.item.namespace &&
          i.kind === selected.item.kind &&
          (!selected.item.uid || i.uid === selected.item.uid),
      );
      return item && { type: "module", item };
    }
  }
}
