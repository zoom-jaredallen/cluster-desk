import { Workspace } from "./longhorn-workspace";
import { useEffect, useRef, useState } from "react";
import type {
  LonghornBackup,
  LonghornCapacity,
  LonghornDetail,
  LonghornDisk,
  LonghornInventory,
  LonghornReplica,
  LonghornVolume,
} from "./api/generated";
import { Pair, Status } from "./components";
import { displayCapacity } from "./model";
import { RowTable, useRows } from "./resource-table";
import { LonghornHistory } from "./storage-provider-history";
import { useData } from "./use-data";
import "./network-detail.css";
import "./storage-provider.css";

const api = "/api/v1/storage/longhorn";
const bytes = (value?: number) =>
  value == null ? "Unknown" : displayCapacity(String(value));
const label = (value: string) =>
  value
    .replace(/([a-z])([A-Z])/g, "$1 $2")
    .replace(/^./, (c) => c.toUpperCase());

function date(value?: string) {
  return value ? (
    <time dateTime={value}>{new Date(value).toLocaleString()}</time>
  ) : (
    "Unavailable"
  );
}

function longhornLink(namespace: string, volume?: string) {
  const query = new URLSearchParams(location.hash.split("?")[1]);
  if (namespace) query.set("namespace", namespace);
  else query.delete("namespace");
  if (volume) query.set("volume", volume);
  else {
    query.delete("volume");
    query.delete("identity");
  }
  return "#/longhorn" + (query.size ? "?" + query : "");
}

function storageLink(namespace: string, name: string, claimScope?: string) {
  const query = new URLSearchParams();
  if (namespace) query.set("namespace", namespace);
  if (claimScope) {
    query.set("scope", claimScope);
    query.set("claim", name);
  } else {
    query.set("volume", name);
  }
  return "#/storage?" + query;
}

const readMessages = {
  available: "",
  partial: "Showing the results read before the request stopped.",
  missing: "This Longhorn resource is unavailable.",
  denied: "Kubernetes denied access to these Longhorn records.",
  unsupported: "This Longhorn API cannot provide these records.",
  unavailable: "Longhorn data could not be read. Refresh to retry.",
  scopeRequired: "Select a managed namespace to see its Longhorn volumes.",
} satisfies Record<LonghornInventory["state"], string>;

function longhornStatus(value: string) {
  const color = /^(healthy|completed)$/i.test(value)
    ? "green"
    : /faulted|failed|degraded|error/i.test(value)
      ? "red"
      : /creating|attaching|detaching|deleting|in progress|pending/i.test(value)
        ? "amber"
        : "";
  return color ? (
    <span className={"status " + color}>
      <i />
      {label(value)}
    </span>
  ) : (
    <Status value={label(value)} />
  );
}

function DiskCapacity({ capacity }: { capacity: LonghornCapacity }) {
  const disks = useRows<LonghornDisk>({
    name: "Longhorn disks",
    rows: capacity.disks,
    searchLabel: "Search Longhorn disks",
    placeholder: "Search disks, nodes or zones",
    initialOrder: "node:asc",
    initialSize: 10,
    columns: [
      { key: "name", label: "Disk", value: (disk) => disk.name },
      { key: "node", label: "Node", value: (disk) => disk.node },
      { key: "zone", label: "Zone", value: (disk) => disk.zone },
      {
        key: "ready",
        label: "Ready",
        value: (disk) => disk.ready,
        render: (disk) => <Status value={disk.ready} />,
      },
      {
        key: "schedulable",
        label: "Schedulable",
        value: (disk) => disk.schedulable,
        render: (disk) => <Status value={disk.schedulable} />,
      },
      {
        key: "capacity",
        label: "Capacity",
        value: (disk) => disk.capacityBytes,
        render: (disk) => bytes(disk.capacityBytes),
      },
      {
        key: "available",
        label: "Free",
        value: (disk) => disk.availableBytes,
        render: (disk) => bytes(disk.availableBytes),
      },
      {
        key: "reserved",
        label: "Reserved",
        value: (disk) => disk.reservedBytes,
        render: (disk) => bytes(disk.reservedBytes),
      },
      {
        key: "scheduled",
        label: "Scheduled",
        value: (disk) => disk.scheduledBytes,
        render: (disk) => bytes(disk.scheduledBytes),
      },
    ],
  });
  const available =
    capacity.state === "available" || capacity.state === "partial";
  return (
    <section className="panel longhorn-capacity" aria-label="Longhorn capacity">
      <h3>Longhorn capacity</h3>
      {capacity.message && <p role="status">{capacity.message}</p>}
      {available && (
        <>
          {capacity.disks.length > 0 && (
            <>
              <dl className="longhorn-totals">
                <div>
                  <dt>Disk capacity</dt>
                  <dd>{bytes(capacity.capacityBytes)}</dd>
                </div>
                <div>
                  <dt>Physical free space</dt>
                  <dd>{bytes(capacity.availableBytes)}</dd>
                </div>
                <div>
                  <dt>Reserved space</dt>
                  <dd>{bytes(capacity.reservedBytes)}</dd>
                </div>
                <div>
                  <dt>Scheduled replica space</dt>
                  <dd>{bytes(capacity.scheduledBytes)}</dd>
                </div>
              </dl>
              <p>
                Longhorn also applies placement and scheduling limits when
                provisioning.
              </p>
            </>
          )}
          <RowTable
            view={disks}
            rowKey={(d) => d.node + "/" + d.name}
            empty="No Longhorn disks have been configured."
          />
        </>
      )}
    </section>
  );
}

function LonghornDirectory({ namespace, revision }: LonghornProps) {
  const result = useData<LonghornInventory>(
    api + (namespace ? "?" + new URLSearchParams({ namespace }) : ""),
    revision,
  );
  const report = result.data;
  const list = useRows<LonghornVolume>({
    name: "Longhorn volumes",
    rows: report?.items ?? [],
    searchLabel: "Search Longhorn volumes",
    placeholder: "Search volumes, claims or nodes",
    initialOrder: "name:asc",
    share: true,
    extra: (volume) => [volume.pv, volume.engineNode],
    facets: [
      {
        key: "health",
        label: "Health",
        all: "All health states",
        value: (volume) => volume.health,
        display: label,
      },
    ],
    columns: [
      {
        key: "name",
        label: "Volume",
        value: (volume) => volume.name,
        render: (volume) => (
          <a href={longhornLink(namespace, volume.name)}>{volume.name}</a>
        ),
      },
      {
        key: "claim",
        label: "Claim",
        value: (volume) =>
          volume.claim ? volume.namespace + "/" + volume.claim : "",
      },
      {
        key: "attachment",
        label: "Attachment",
        value: (volume) => volume.attachment,
        render: (volume) => longhornStatus(volume.attachment),
      },
      {
        key: "health",
        label: "Health",
        value: (volume) => volume.health,
        render: (volume) => longhornStatus(volume.health),
      },
      {
        key: "provisioned",
        label: "Provisioned",
        value: (volume) => volume.provisionedBytes,
        render: (volume) => bytes(volume.provisionedBytes),
      },
      {
        key: "used",
        label: "Used per replica",
        value: (volume) => volume.actualBytes,
        render: (volume) => bytes(volume.actualBytes),
      },
      { key: "node", label: "Attached node", value: (volume) => volume.node },
    ],
  });
  const available =
    report?.state === "available" || report?.state === "partial";
  return (
    <div className="longhorn-directory">
      <section
        className="panel"
        aria-label="Longhorn volume inventory"
        aria-busy={result.busy}
      >
        {available ? (
          <>
            {report?.message && (
              <p className="longhorn-notice" role="status">
                {report.message}
              </p>
            )}
            <RowTable
              view={list}
              rowKey={(volume) => volume.uid}
              empty="No Longhorn volumes in this scope."
            />
          </>
        ) : (
          <p
            className="empty"
            role={
              result.busy || report?.state === "scopeRequired"
                ? "status"
                : "alert"
            }
          >
            {result.error || report?.message || "Loading Longhorn volumes…"}
          </p>
        )}
      </section>
      {report?.capacity &&
        !(
          report.state === "missing" && report.capacity.state === "missing"
        ) && <DiskCapacity capacity={report.capacity} />}
    </div>
  );
}

function Replicas({ report }: { report: LonghornDetail }) {
  const replicas = useRows<LonghornReplica>({
    name: "Longhorn replicas",
    rows: report.replicas,
    searchLabel: "Search Longhorn replicas",
    placeholder: "Search replicas, nodes or disks",
    initialOrder: "name:asc",
    initialSize: 10,
    columns: [
      { key: "name", label: "Replica", value: (row) => row.name },
      { key: "node", label: "Node", value: (row) => row.node },
      { key: "disk", label: "Disk ID", value: (row) => row.disk },
      {
        key: "state",
        label: "Runtime",
        value: (row) => row.state,
        render: (row) => longhornStatus(row.state),
      },
      {
        key: "health",
        label: "Health",
        value: (row) => row.health,
        render: (row) => longhornStatus(row.health),
      },
    ],
  });
  const show =
    report.replicaState === "available" || report.replicaState === "partial";
  return (
    <section className="panel network-summary" aria-label="Replicas">
      <h3>Replicas</h3>
      <Pair name="Desired replicas">
        {report.volume.desiredReplicas ?? "Unknown"}
      </Pair>
      <Pair name="Running replicas">
        {report.replicaState === "available"
          ? report.replicas.filter((replica) => replica.state === "running").length
          : "Unknown"}
      </Pair>
      {report.replicaState !== "available" && (
        <p role="status">{readMessages[report.replicaState]}</p>
      )}
      {show && (
        <RowTable
          view={replicas}
          rowKey={(row) => row.name}
          empty="No replica records for this Longhorn volume."
        />
      )}
    </section>
  );
}

function Backups({ report }: { report: LonghornDetail }) {
  const backups = useRows<LonghornBackup>({
    name: "Longhorn backups",
    rows: report.backups,
    searchLabel: "Search Longhorn backups",
    placeholder: "Search backups",
    initialOrder: "created:desc",
    initialSize: 10,
    columns: [
      { key: "name", label: "Backup", value: (row) => row.name },
      {
        key: "state",
        label: "State",
        value: (row) => row.state,
        render: (row) => longhornStatus(row.state),
      },
      {
        key: "progress",
        label: "Progress",
        value: (row) => row.progress,
        render: (row) =>
          row.progress == null ? "Unknown" : row.progress + "%",
      },
      {
        key: "created",
        label: "Created",
        value: (row) => row.createdAt,
        sort: (row) => (row.createdAt ? Date.parse(row.createdAt) : null),
        render: (row) => date(row.createdAt),
      },
    ],
  });
  const show =
    report.backupState === "available" || report.backupState === "partial";
  return (
    <section className="panel network-summary" aria-label="Backup status">
      <h3>Backup status</h3>
      <Pair name="Last successful backup">
        {report.volume.lastBackup || "No successful backup reported"}
      </Pair>
      {report.volume.lastBackupAt && (
        <Pair name="Last backup time">{date(report.volume.lastBackupAt)}</Pair>
      )}
      {report.backupState !== "available" && (
        <p role="status">{readMessages[report.backupState]}</p>
      )}
      {show && (
        <RowTable
          view={backups}
          rowKey={(row) => row.name}
          empty="No verified backups for this volume. Historical or unverified records may still exist in the backup catalog."
        />
      )}
    </section>
  );
}

type LonghornProps = { namespace: string; revision: number };

function VolumeDetail({
  name,
  namespace,
  revision,
}: LonghornProps & { name: string }) {
  const scoped = namespace ? "?" + new URLSearchParams({ namespace }) : "";
  const path = api + "/" + encodeURIComponent(name);
  const data = useData<LonghornDetail>(path + scoped, revision);
  const [history, showHistory] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current?.focus({ preventScroll: true }), []);
  const report = data.data;
  const volume = report?.volume;
  return (
    <div className="network-detail longhorn-detail" aria-busy={data.busy}>
      <header>
        <div>
          <a href={longhornLink(namespace)}>Longhorn volumes</a>
          <h2 ref={heading} tabIndex={-1}>
            {name}
          </h2>
        </div>
        {volume && longhornStatus(volume.health)}
      </header>
      {!report || !volume ? (
        <section
          className="panel network-summary empty"
          role={data.error ? "alert" : "status"}
        >
          {data.error || "Loading Longhorn volume…"}
        </section>
      ) : (
        <>
          <section className="panel" aria-label="Volume overview">
            <h3>Volume overview</h3>
            <Pair name="Attachment">{longhornStatus(volume.attachment)}</Pair>
            <Pair name="Provisioned">{bytes(volume.provisionedBytes)}</Pair>
            <Pair name="Used per replica">{bytes(volume.actualBytes)}</Pair>
            <Pair name="Data engine">{volume.dataEngine || "Unknown"}</Pair>
            <Pair name="Claim">
              {report.bindingState === "bound" &&
              volume.claim &&
              volume.namespace ? (
                <a
                  href={storageLink(namespace, volume.claim, volume.namespace)}
                >
                  {volume.namespace}/{volume.claim}
                </a>
              ) : (
                "Current binding unverified"
              )}
            </Pair>
            {report.bindingState === "bound" && volume.pv && (
              <Pair name="Persistent volume">
                <a href={storageLink(namespace, volume.pv)}>{volume.pv}</a>
              </Pair>
            )}
          </section>
          <section className="panel" aria-label="Placement">
            <h3>Placement</h3>
            <Pair name="Attached node">{volume.node || "None reported"}</Pair>
            <Pair name="Engine node">
              {volume.engineNode || "None reported"}
            </Pair>
            <Pair name="Volume scheduled">
              <Status value={volume.schedulable || "Unknown"} />
            </Pair>
          </section>
          <Replicas report={report} />
          <Backups report={report} />
          <section className="panel network-summary" aria-label="I/O history">
            <h3>I/O history</h3>
            {!report.metricsAllowed ? (
              <p>Available to local and unrestricted managed administrators.</p>
            ) : history ? (
              <LonghornHistory
                key={volume.uid}
                path={path}
                namespace={namespace}
                uid={volume.uid}
                revision={revision}
              />
            ) : (
              <button type="button" onClick={() => showHistory(true)}>
                Load I/O history
              </button>
            )}
          </section>
        </>
      )}
    </div>
  );
}

function ScopedDirectory({ namespace, revision }: LonghornProps) {
  const name = new URLSearchParams(location.hash.split("?")[1]).get("volume");
  return name ? (
    <VolumeDetail
      key={namespace + "/" + name}
      name={name}
      namespace={namespace}
      revision={revision}
    />
  ) : (
    <LonghornDirectory
      key={namespace}
      namespace={namespace}
      revision={revision}
    />
  );
}

export function Longhorn(props: LonghornProps & { viewScope?: string }) {
  if (props.namespace) return <ScopedDirectory {...props} />;
  return (
    <Workspace
      viewScope={props.viewScope}
      revision={props.revision}
      legacy={<ScopedDirectory {...props} />}
      detail={(name, revision) => (
        <VolumeDetail key={name} name={name} namespace="" revision={revision} />
      )}
    />
  );
}
