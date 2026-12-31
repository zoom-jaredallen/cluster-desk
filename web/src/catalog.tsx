import type { useModuleInventory } from "./use-console-inventory";
import { hostReading, HostUsage } from "./host-usage";
import { ViewerTable } from "./viewer-table";
import { guestURL } from "./vm-route";
import { useContext, useLayoutEffect, useRef, useState } from "react";
import { ToolButton } from "./vm-tool-button";
import { InventoryFavourites } from "./inventory-favourites";
import { resourceURL } from "./resource-route";
import { namespaced } from "./model";
import type { ControlledPresentation } from "./table-presentation";
import { Monitor, Star, SquareTerminal, Settings2 } from "lucide-react";
import { VMAddresses, addressText } from "./vm-addresses";
import { Badge, Status } from "./components";
import { arch, quantityGiB, displayCapacity } from "./model";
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
    presentation: ControlledPresentation;
    inventory: VM[];
  };
  canManage: (ns: string) => boolean;
  refresh: () => void;
  page: Page;
  s: Snapshot;
  items: ModuleItem[];
  select: (s: Selection) => void;
};
export function Catalog(props: Props) {
  if (props.page.startsWith("module/")) {
    return (
      <ViewerTable
        items={props.items}
        select={(item) => props.select({ type: "module", item })}
      />
    );
  }
  return <InventoryTable {...props} />;
}

function InventoryTable({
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
              data-resource-id={JSON.stringify([
                e.type,
                scope(e),
                e.type === "module" ? e.item.kind : "",
                e.item.name,
                "uid" in e.item ? e.item.uid || "" : "",
              ])}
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
      const basis = s.nodes.length && s.nodes.every((n) => n.capacityBasis === "allocatable")
        ? "allocatable" : "capacity";
      for (const cpu of [true, false]) {
        const key = cpu ? "cpu" : "memory";
        const label = cpu ? "CPU" : "Memory";
        columns.push(
          {
            key,
            label: label + " " + basis,
            value: (e) => e.type === "nodes" ? (cpu ? e.item.cpuCores : e.item.memoryGiB) : null,
            render: (e) => e.type === "nodes" && hostReading(e.item, cpu).total,
          },
          {
            key: key + "Used",
            label: label + " used",
            value: (e) => e.type === "nodes" ? hostReading(e.item, cpu).used : null,
            sort: (e) => e.type === "nodes" ? hostReading(e.item, cpu).ratio : null,
            render: (e) => e.type === "nodes" && <HostUsage host={e.item} cpu={cpu} />,
          },
        );
      }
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
    columns,
    presentation: fleet?.presentation,
    quickStatus: !!fleet,
    collapseFacets: fleet ? true : "phone",
    groups:
      page === "nodes"
        ? facets
        : [
            {
              key: "namespace",
              label: "Namespace",
              all: "All namespaces",
              value: scope,
            },
            ...facets,
          ],
    sharePage: true,
    facets,
    share: true,
    searchLabel: "Search resources",
    placeholder:
      page === "vms" ? "Search VMs, nodes or namespaces…" : page === "nodes" ? "Search host nodes…" : "Search resources…",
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
  const favourites = useContext(InventoryFavourites);
  const ns =
    new URLSearchParams(location.hash.split("?")[1]).get("namespace") || "";
  const destination = (e: Selection) =>
    resourceURL(page, e, new URLSearchParams(namespaced(ns)));
  const canPin = (e: Selection) => e.type === "nodes" || !!e.item.uid;
  const collect =
    !!favourites && !fleet && ["nodes", "disks", "workloads"].includes(page);
  const [marked, mark] = useState<string[]>([]);
  const shown = view.shown;
  const pageURLs = shown.filter(canPin).map(destination);
  const visibleMarks = pageURLs.filter((url) => marked.includes(url));
  const allMarked =
    pageURLs.length > 0 && visibleMarks.length === pageURLs.length;
  const markRows = (urls: string[], on: boolean) =>
    mark((previous) =>
      on
        ? [...new Set([...previous, ...urls])].slice(0, 50)
        : previous.filter((u) => !urls.includes(u)),
    );
  const hiddenMarks = marked.length - visibleMarks.length;
  const options = collect
    ? {
        head: (
          <input
            type="checkbox"
            aria-label="Select resources on this page"
            checked={allMarked}
            ref={(el) => {
              if (el) el.indeterminate = !!visibleMarks.length && !allMarked;
            }}
            disabled={!pageURLs.length || (!allMarked && marked.length === 50)}
            onChange={(e) => markRows(pageURLs, e.target.checked)}
          />
        ),
        cell: (e: Selection) => (
          <input
            type="checkbox"
            aria-label={
              "Select " +
              [scope(e), e.type === "module" ? e.item.kind : "", e.item.name]
                .filter(Boolean)
                .join("/")
            }
            checked={marked.includes(destination(e))}
            disabled={
              !canPin(e) ||
              (!marked.includes(destination(e)) && marked.length === 50)
            }
            onChange={(ev) => markRows([destination(e)], ev.target.checked)}
          />
        ),
      }
    : undefined;
  const selection = fleet?.selection ?? [],
    setSelection = fleet?.setSelection ?? (() => {});
  const pageCheckbox = useRef<HTMLInputElement | null>(null);
  const focusAfterRemoval = useRef(false);
  useLayoutEffect(() => {
    if (focusAfterRemoval.current && !selection.length) {
      focusAfterRemoval.current = false;
      pageCheckbox.current?.focus();
    }
  }, [selection]);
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
  return (
    <>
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
            fleet && selection.length > 0 ? (
              <VMToolbar
                pageSelection={selectable}
                remove={(vm) => {
                  focusAfterRemoval.current = selection.length === 1;
                  toggle([vm], false);
                }}
                favourite={
                  favourites
                    ? () =>
                        favourites.change(
                          shown
                            .filter((e) => e.type === "vms" && picked(e.item))
                            .map(destination),
                          true,
                        )
                    : undefined
                }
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
            ) : (
              collect &&
              marked.length > 0 && (
                <div
                  className="collection-selection"
                  role="group"
                  aria-label="Selected resources"
                >
                  <span aria-live="polite">
                    {marked.length} selected · {hiddenMarks} outside this page
                    {marked.length === 50 ? " · Selection limit reached" : ""}
                  </span>
                  <button
                    disabled={!visibleMarks.length}
                    onClick={() => favourites.change(visibleMarks, true)}
                  >
                    <Star size={16} />
                    Favourite {visibleMarks.length} on this page
                  </button>
                  <button onClick={() => mark([])}>Clear selection</button>
                </div>
              )
            )
          }
          rowActions={
            fleet || collect
              ? (e) => {
                  const url = destination(e),
                    pinned = favourites?.pinned(url),
                    identity = [scope(e), e.item.name]
                      .filter(Boolean)
                      .join("/");
                  return (
                    <>
                      {favourites && canPin(e) && (
                        <ToolButton
                          name={
                            pinned
                              ? "Unfavourite resource"
                              : "Favourite resource"
                          }
                          label={pinned ? "Unfavourite" : "Favourite"}
                          description={identity}
                          pressed={!!pinned}
                          icon={
                            <Star
                              size={17}
                              fill={pinned ? "currentColor" : "none"}
                            />
                          }
                          run={() => favourites.change([url], !pinned)}
                        />
                      )}
                      {e.type === "vms" && e.item.uid && (
                        <>
                          {e.item.status === "Running" &&
                            (!e.item.serialDisabled ||
                              !e.item.graphicsDisabled) && (
                              <ToolButton
                                name="Open guest console"
                                label="Console"
                                description={identity}
                                icon={<SquareTerminal size={18} />}
                                run={() =>
                                  (location.hash = guestURL(e.item, "Console"))
                                }
                              />
                            )}
                          <ToolButton
                            name="Open guest settings"
                            label="Settings"
                            description={identity}
                            icon={<Settings2 size={18} />}
                            run={() =>
                              (location.hash = guestURL(e.item, "Settings"))
                            }
                          />
                        </>
                      )}
                    </>
                  );
                }
              : undefined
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
                        pageCheckbox.current = node;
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
              : options
          }
        />
      </section>
    </>
  );
}

// Keep navigation mounted while resetting filters and selection for each batch.
export function InventoryCatalog({
  inventory,
  namespace,
  ...props
}: Omit<Props, "items"> & {
  inventory: ReturnType<typeof useModuleInventory>;
  namespace: string;
}) {
  const { mod, token, tokens, pagedViewer, moveBatch } = inventory;
  return (
    <>
      {pagedViewer && (tokens.length > 0 || mod.data?.next) && (
        <nav className="viewer-pages" aria-label="Kubernetes result pages">
          <span role="status" aria-atomic="true">
            Batch {tokens.length + 1} · Search, filters and sorting apply to this batch
          </span>
          <button disabled={!tokens.length} onClick={() => moveBatch([])}>
            First batch
          </button>
          <button disabled={!tokens.length} onClick={() => moveBatch(tokens.slice(0, -1))}>
            Previous batch
          </button>
          <button
            disabled={!mod.data?.next || mod.busy}
            onClick={() => {
              if (mod.data?.next) moveBatch([...tokens, mod.data.next]);
            }}
          >
            Next batch
          </button>
        </nav>
      )}
      <Catalog key={props.page + namespace + token} {...props} items={mod.data?.items || []} />
    </>
  );
}
