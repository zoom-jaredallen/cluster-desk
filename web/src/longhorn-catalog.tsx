import { SavedViews } from "./longhorn-views";
import { useState } from "react";
import type { LonghornRecord as Entry } from "./api/generated";
import { RowTable, useRows } from "./resource-table";
import {
  Actions,
  Facts,
  Notice,
  nested,
  title,
  when,
  size,
  type Collection,
} from "./longhorn-actions";

export const sections = [
  ["dashboard", "Dashboard"],
  ["nodes", "Nodes"],
  ["volumes", "Volumes"],
  ["recurringjobs", "Recurring Jobs"],
  ["recovery", "Backup & Restore"],
  ["events", "Events"],
  ["advanced", "Advanced"],
  ["settings", "Settings"],
];
export const views: Record<string, string[][]> = {
  nodes: [
    ["placement", "Placement"],
    ["nodes", "Nodes & disks"],
    ["replicas", "Replicas"],
    ["volumeattachments", "Attachments"],
  ],
  recovery: [
    ["timeline", "Recovery points"],
    ["snapshots", "Snapshots"],
    ["backups", "Backups"],
    ["backupvolumes", "Backup volumes"],
    ["backuptargets", "Backup targets"],
    ["systembackups", "System backups"],
    ["systemrestores", "System restores"],
    ["backupbackingimages", "Backing image backups"],
  ],
  advanced: [
    ["backingimages", "Backing images"],
    ["orphans", "Orphans"],
    ["engineimages", "Engine images"],
    ["engines", "Engines"],
    ["instancemanagers", "Instance managers"],
    ["supportbundles", "Support"],
    ["tasks", "Longhorn tasks"],
  ],
};
export function link(kind: string, params: Record<string, string> = {}) {
  const section = Object.keys(views).find((s) =>
    views[s].some(([key]) => key === kind),
  );
  return (
    "#/longhorn?" +
    new URLSearchParams(
      section
        ? { section, view: kind, ...params }
        : { section: kind, ...params },
    )
  );
}
export const query = () => new URLSearchParams(location.hash.split("?")[1]);
export const volumeLink = (name: string) => link("volumes", { volume: name });
const columns: Record<string, string> = {
  nodes:
    "condition.Ready allowScheduling evictionRequested replicaCount zone tags",
  replicas: "nodeID volumeName currentState active diskID healthyAt failedAt",
  volumeattachments: "volume tickets",
  snapshots:
    "volume creationTime readyToUse size parent userCreated markRemoved",
  backups:
    "volumeName backupTargetName backupCreatedAt state progress size snapshotName",
  backupvolumes: "volumeName backupTargetName lastBackupAt dataStored size",
  backuptargets: "available lastSyncedAt pollInterval",
  recurringjobs:
    "task cron nextRunUTC retain concurrency groups assignments executionCount",
  systembackups: "version volumeBackupPolicy state createdAt",
  systemrestores: "systemBackup state",
  backingimages: "dataEngine sourceType size minNumberOfCopies",
  backupbackingimages: "backingImage backupTargetName state progress size",
  orphans: "nodeID orphanType dataEngine DiskName InstanceName",
  engineimages: "image state default refCount incompatible version",
  engines: "volumeName nodeID currentState currentSize instanceManagerName",
  instancemanagers: "nodeID currentState type dataEngine image",
  supportbundles: "nodeID state progress filesize",
  events: "lastSeen type reason kind subject source count guidance",
  tasks: "submitted title state reason flux commit",
  settings: "category value default applied readOnly",
  volumes:
    "namespace claim state robustness size currentNodeID workloadName actualSize numberOfReplicas dataEngine lastBackupAt accessMode frontend backingImage encrypted image",
};
const subfields = [
  "disks",
  "diskStatus",
  "attachmentTickets",
  "attachmentTicketStatuses",
  "diskFileStatusMap",
  "instanceReplicas",
  "instanceEngines",
  "replicaModeMap",
  "rebuildStatus",
  "restoreStatus",
  "purgeStatus",
  "backupStatus",
  "nodeDeploymentMap",
];
function diskFacts(node: Entry, name: string, disk: Record<string, string>) {
  const status = nested(node, "diskStatus")[name] ?? {};
  const result: Record<string, string> = { ...disk, ...status };
  const total = Number(status.storageMaximum),
    free = Number(status.storageAvailable),
    reserved = Number(disk.storageReserved),
    scheduled = Number(status.storageScheduled);
  const ratio = Number(node.fields.overProvisioningPercent),
    floor = Number(node.fields.minimumAvailablePercent);
  if ([total, free, reserved, scheduled, ratio, floor].every(Number.isFinite)) {
    const limit = Math.floor(((total - reserved) * ratio) / 100);
    result.allocationLimit = size(limit);
    result.unscheduledCapacity = size(Math.max(0, limit - scheduled));
    result.freeAboveThreshold = size(
      Math.max(0, free - Math.floor((total * floor) / 100)),
    );
  }
  return result;
}
export function Details({
  row,
  data,
  refresh,
}: {
  row: Entry;
  data: Collection;
  refresh: () => void;
}) {
  const fields = row.fields;
  return (
    <section className="panel lh-pad lh-detail">
      <header className="lh-row">
        <h3>{row.name}</h3>
        <Actions rows={[row]} data={data} refresh={refresh} />
      </header>
      {row.fields.fluxOwner || row.fields.fluxRelease ? (
        <p>
          Managed through Flux ·{" "}
          {row.fields.fluxOwner || row.fields.fluxRelease}
        </p>
      ) : (
        row.managed && (
          <p>Managed externally. Make changes at the management source.</p>
        )
      )}
      {fields.description && <p>{fields.description}</p>}
      {data.kind === "snapshots" && (
        <div className="lh-row">
          {fields.parent && (
            <a href={link("snapshots", { item: fields.parent })}>
              Parent · {fields.parent}
            </a>
          )}
          {fields.children?.split(", ").map((child) =>
            child === "volume-head" ? (
              <b key={child}>Current head</b>
            ) : (
              <a key={child} href={link("snapshots", { item: child })}>
                Child · {child}
              </a>
            ),
          )}
        </div>
      )}
      {data.kind === "recurringjobs" && fields.assignedVolumes && (
        <div className="lh-legend">
          {fields.assignedVolumes.split(", ").map((v) => (
            <a key={v} href={volumeLink(v)}>
              {v}
            </a>
          ))}
        </div>
      )}
      {data.kind === "nodes" && (
        <div className="lh-row">
          <a href={link("instancemanagers", { node: row.name })}>
            Instance managers
          </a>
          <a href={link("orphans", { node: row.name })}>Orphans</a>
        </div>
      )}
      <Facts
        fields={{
          created: when(row.created),
          ...Object.fromEntries(
            Object.entries(fields).filter(
              ([k]) =>
                !subfields.includes(k) &&
                k !== "description" &&
                k !== "assignedVolumes",
            ),
          ),
        }}
      />
      {subfields
        .filter((k) => k !== "diskStatus")
        .map((key) =>
          Object.entries(nested(row, key)).map(([name, m]) => (
            <details key={key + name} open={key === "disks"}>
              <summary>
                {title(key)} · {name}
              </summary>
              <Facts fields={key === "disks" ? diskFacts(row, name, m) : m} />
            </details>
          )),
        )}
      <div className="lh-row">
        {fields.nodeID && (
          <a href={link("nodes", { item: fields.nodeID })}>
            Inspect {fields.nodeID}
          </a>
        )}
        {fields.ownerName && (
          <a
            href={link("volumes", {
              volume: fields.ownerName,
              identity: fields.ownerUID,
            })}
          >
            Inspect owner volume
          </a>
        )}
        {data.kind === "nodes" && (
          <a href={link("replicas", { node: row.name })}>
            Replicas on this node
          </a>
        )}
        {data.kind === "backupvolumes" && (
          <a
            href={link("backups", {
              source: fields.volumeName,
              target: fields.backupTargetName,
            })}
          >
            Recovery points
          </a>
        )}
        {data.kind === "backuptargets" && (
          <a href={link("backups", { target: row.name })}>Target backups</a>
        )}
        {data.kind === "tasks" && fields.collection && (
          <a
            href={
              fields.collection === "volumes"
                ? volumeLink(row.name)
                : link(fields.collection, { item: row.name })
            }
          >
            Inspect {row.name}
          </a>
        )}
        {data.kind === "events" && fields.kind === "Volume" && (
          <a
            href={link("volumes", {
              volume: fields.subject,
              identity: fields.subjectUID,
            })}
          >
            Inspect volume
          </a>
        )}
        {data.kind !== "events" && data.kind !== "tasks" && (
          <a href={link("events", { subject: row.uid })}>Related events</a>
        )}
      </div>
    </section>
  );
}
export function Catalog({
  viewScope,
  data,
  refresh,
  label,
  embedded = false,
}: {
  data: Collection;
  refresh: () => void;
  label: string;
  viewScope?: string;
  embedded?: boolean;
}) {
  const { kind } = data,
    params = query();
  const [selected, select] = useState<string[]>([]);
  const [focus, setFocus] = useState(params.get("item") || "");
  const list = data.items.filter(
    (r) =>
      embedded ||
      ((!params.get("owner") || r.fields.ownerUID === params.get("owner")) &&
        (!params.get("node") || r.fields.nodeID === params.get("node")) &&
        (!params.get("subject") ||
          r.fields.subjectUID === params.get("subject")) &&
        (!params.get("source") ||
          r.fields.volumeName === params.get("source")) &&
        (!params.get("target") ||
          r.fields.backupTargetName === params.get("target"))),
  );
  const keys = columns[kind]?.split(" ") ?? [];
  const focusId = (r: Entry) => (kind === "tasks" ? r.uid : r.name);
  const view = useRows<Entry>({
    name: "Longhorn " + label,
    rows: list,
    share: !embedded,
    sharePage: true,
    searchLabel: "Search Longhorn " + label.toLowerCase(),
    placeholder: "Search " + label.toLowerCase(),
    initialOrder:
      kind === "tasks"
        ? "submitted:desc"
        : kind === "events"
          ? "lastSeen:desc"
          : kind === "backups"
            ? "backupCreatedAt:desc"
            : "name:asc",
    extra: (r) => Object.values(r.fields),
    facets: keys
      .filter((k) =>
        [
          "category",
          "task",
          "type",
          "kind",
          "orphanType",
          "robustness",
          "state",
          "nodeID",
          "backupTargetName",
          "dataEngine",
          "allowScheduling",
          "applied",
        ].includes(k),
      )
      .map((k) => ({
        key: k,
        label: title(k),
        all: k === "robustness" ? "All health states" : "All · " + title(k),
        value: (r: Entry) => r.fields[k] ?? "",
      })),
    columns: [
      {
        key: "name",
        label:
          kind === "volumes" ? "Volume" : kind === "events" ? "Event" : "Name",
        value: (r) => r.name,
        render: (r) =>
          kind === "volumes" ? (
            <a
              href={link("volumes", {
                ...Object.fromEntries(query()),
                volume: r.name,
                identity: r.uid,
              })}
            >
              {r.name}
            </a>
          ) : kind === "nodes" ? (
            <a href={link("nodes", focus === r.name ? {} : { item: r.name })}>
              {r.name}
            </a>
          ) : (
            <button
              className="lh-link"
              aria-expanded={focus === focusId(r)}
              onClick={() => {
                setFocus(focus === focusId(r) ? "" : focusId(r));
                if (focus !== focusId(r))
                  requestAnimationFrame(() =>
                    document
                      .querySelector(".lh-detail")
                      ?.scrollIntoView({ block: "nearest" }),
                  );
              }}
            >
              {kind === "events" ? r.fields.reason : r.name}
            </button>
          ),
      },
      ...keys
        .filter((k) => !(kind === "events" && k === "reason"))
        .map((k) => ({
          key: k,
          initiallyHidden: keys.indexOf(k) >= 6,
          label:
            (
              {
                currentNodeID: "Node",
                robustness: "Health",
                numberOfReplicas: "Copies",
                allowScheduling: "Scheduling",
                evictionRequested: "Eviction",
                replicaCount: "Replicas",
              } as Record<string, string>
            )[k] ?? title(k),
          value: (r: Entry) => r.fields[k],
          render: (r: Entry) => {
            const v = r.fields[k];
            if (!v) return "—";
            if (k === "robustness")
              return (
                <span className="lh-health" data-health={v}>
                  {title(v)}
                </span>
              );
            if (k === "nodeID" || k === "currentNodeID")
              return <a href={link("nodes", { item: v })}>{v}</a>;
            if (k === "size" || k === "dataStored" || k === "actualSize")
              return <span title={v + " bytes"}>{size(v)}</span>;
            if (/(At|Time|Seen)$/.test(k)) return when(v);
            return v;
          },
        })),
    ],
  });
  const rows = view.shown.filter((r) => selected.includes(r.uid) && !r.managed);
  const visible = view.shown.filter((r) => !r.managed);
  const row = list.find((r) => focusId(r) === focus);
  const missingDefinitions =
    kind === "settings" && data.complete
      ? data.items.filter((r) => r.fields.readOnly === undefined).length
      : 0;
  const selectable =
    data.commands.some((c) => !c.create) && kind !== "settings";
  return (
    <div className="lh-stack">
      {kind === "supportbundles" && (
        <section className="panel lh-pad lh-row">
          <h3>Longhorn support</h3>
          <a href="https://longhorn.io/docs/" target="_blank" rel="noreferrer">
            Documentation
          </a>
          <a
            href="https://github.com/longhorn/longhorn/issues"
            target="_blank"
            rel="noreferrer"
          >
            Issues
          </a>
          <a
            href="https://longhorn.io/community/"
            target="_blank"
            rel="noreferrer"
          >
            Community
          </a>
        </section>
      )}
      <Notice data={data} />
      {missingDefinitions > 0 && (
        <p className="lh-message" role="status">
          {missingDefinitions === 1
            ? "1 setting is missing its manager definition."
            : `${missingDefinitions} settings are missing their manager definitions.`}{" "}
          These values are read-only. Check Longhorn manager access and refresh.
        </p>
      )}
      {row && <Details key={row.uid} row={row} data={data} refresh={refresh} />}
      {focus && !row && data.complete && (
        <p role="status">This resource is no longer available.</p>
      )}
      {(data.observed || data.items.length > 0) && (
        <section className="panel lh-catalog" aria-label={label}>
          <header className="lh-row lh-pad">
            <h3>{label}</h3>
            {kind === "volumes" && viewScope && (
              <SavedViews scope={viewScope} />
            )}
            {!embedded &&
              ["node", "owner", "source", "subject", "target", "group"].some(
                (k) => params.has(k),
              ) && <a href={link(kind)}>Clear filter</a>}
            {rows.length > 0 && (
              <span>{rows.length} selected on this page</span>
            )}
            <Actions key={kind} data={data} rows={rows} refresh={refresh} />
          </header>
          <RowTable
            view={view}
            rowKey={(r) => r.uid}
            empty={"No matching " + label.toLowerCase() + "."}
            selection={
              !selectable
                ? undefined
                : {
                    head: (
                      <input
                        aria-label="Select visible rows"
                        type="checkbox"
                        checked={
                          !!rows.length && rows.length === visible.length
                        }
                        onChange={(e) =>
                          select(
                            e.target.checked ? visible.map((r) => r.uid) : [],
                          )
                        }
                      />
                    ),
                    cell: (r) => (
                      <input
                        aria-label={"Select " + r.name}
                        type="checkbox"
                        disabled={r.managed}
                        checked={selected.includes(r.uid)}
                        onChange={(e) =>
                          select(
                            e.target.checked
                              ? [...selected, r.uid]
                              : selected.filter((k) => k !== r.uid),
                          )
                        }
                      />
                    ),
                  }
            }
          />
        </section>
      )}
    </div>
  );
}
