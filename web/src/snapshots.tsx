import { applicationName } from "./brand";
import { Archive, Camera, History, RefreshCw, Trash2 } from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { snapshotDirectoryLink as directoryLink } from "./storage-navigation";
import { useState } from "react";
import type {
  RecoverySnapshot,
  RecoverySnapshotClass,
  RecoverySnapshotClassList,
  RecoverySnapshotList,
  StorageRecoveryRequest,
} from "./api/generated";
import { PageActions, Pair, Status } from "./components";
import { RowTable, useRows } from "./resource-table";
import {
  StorageRecoveryDrawer,
  recoveryKind,
  retentionText,
  snapshotAPI,
} from "./storage-recovery-drawer";
import { useSelectedUID } from "./use-selected-uid";
import { useData } from "./use-data";
import "./network-detail.css";
import "./storage-recovery.css";

type Props = { namespace: string; revision: number; writable: boolean };
const params = () => new URLSearchParams(location.hash.split("?")[1]);

export function snapshotLocation() {
  const query = params();
  return {
    name: query.get("snapshot") || "",
    ns: query.get("scope") || "",
    uid: query.get("uid") || "",
  };
}

function snapshotLink(ns: string, name: string, uid?: string) {
  const query = new URLSearchParams(directoryLink().split("?")[1]);
  query.set("scope", ns);
  query.set("snapshot", name);
  if (uid) query.set("uid", uid);
  return "#/snapshots?" + query;
}

function claimLink(namespace: string, scope: string, name: string) {
  const query = new URLSearchParams({ scope, claim: name });
  if (namespace) query.set("namespace", namespace);
  return "#/storage?" + query;
}

const statuses: Record<RecoverySnapshot["status"], string> = {
  ready: "Ready",
  pending: "Pending",
  error: "Controller error",
  deleting: "Deleting",
};

function SnapshotClasses({ revision }: { revision: number }) {
  const result = useData<RecoverySnapshotClassList>(
    "/api/v1/storage/snapshot-classes",
    revision,
  );
  const rows = useRows<RecoverySnapshotClass>({
    name: "Snapshot classes",
    rows: result.data?.items ?? [],
    searchLabel: "Search snapshot classes",
    initialOrder: "name:asc",
    columns: [
      { key: "name", label: "Class", value: (item) => item.name },
      { key: "driver", label: "CSI driver", value: (item) => item.driver },
      {
        key: "kind",
        label: "Recovery type",
        value: (item) => recoveryKind(item.kind),
      },
      {
        key: "policy",
        label: "Retention policy",
        value: (item) => item.retentionPolicy,
      },
      {
        key: "default",
        label: "Default",
        value: (item) => (item.isDefault ? "Yes" : "No"),
      },
    ],
  });
  if (!result.data?.items.length && result.data?.state !== "available") {
    return (
      <p
        className="storage-recovery-notice"
        role={result.busy ? "status" : "alert"}
      >
        {result.error || result.data?.message || "Loading snapshot classes…"}
      </p>
    );
  }
  return (
    <>
      {result.data?.message && (
        <p className="storage-recovery-notice" role="status">
          {result.data.message}
        </p>
      )}
      <RowTable
        view={rows}
        rowKey={(item) => item.name}
        empty="No snapshot classes are installed."
      />
    </>
  );
}

function SnapshotDirectory({ namespace, revision, writable }: Props) {
  const query = params();
  const linkedCreate = query.get("create") === "1";
  const scope = query.get("scope") || "";
  const linkedScope = scope || namespace;
  const linkedClaim = query.get("claim") || "";
  const claimFilter = !linkedCreate && scope ? linkedClaim : "";
  const inventoryScope = linkedCreate || claimFilter ? linkedScope : namespace;
  const [action, setAction] = useState<"snapshot" | "backup">();
  const [classesOpen, setClassesOpen] = useState(false);
  const result = useData<RecoverySnapshotList>(
    "/api/v1/storage/snapshots" +
      (inventoryScope
        ? "?" + new URLSearchParams({ namespace: inventoryScope })
        : ""),
    revision,
  );
  const list = result.data;
  const rows = useRows<RecoverySnapshot>({
    name: "Volume snapshots",
    rows: claimFilter
      ? (list?.items ?? []).filter((item) => item.sourceClaim === claimFilter)
      : (list?.items ?? []),
    searchLabel: "Search snapshots",
    placeholder: "Search…",
    initialOrder: "name:asc",
    share: true,
    collapseFacets: "drawer",
    facets: [
      {
        key: "status",
        label: "Status",
        all: "All statuses",
        value: (item) => statuses[item.status],
      },
    ],
    columns: [
      {
        key: "name",
        label: "Snapshot",
        value: (item) => item.name,
        render: (item) => (
          <a href={snapshotLink(item.namespace, item.name, item.uid)}>{item.name}</a>
        ),
      },
      { key: "namespace", label: "Namespace", value: (item) => item.namespace },
      {
        key: "status",
        label: "Status",
        value: (item) => statuses[item.status],
        render: (item) => <Status value={statuses[item.status]} />,
      },
      {
        key: "claim",
        label: "Source claim",
        value: (item) => item.sourceClaim,
      },
      {
        key: "class",
        label: "Snapshot class",
        value: (item) => item.snapshotClass,
      },
      {
        key: "created",
        label: "Created",
        value: (item) => item.createdAt,
        render: (item) => snapshotTime(item.createdAt),
      },
    ],
  });
  const available = list?.state === "available" || list?.state === "partial";
  function close() {
    setAction(undefined);
    if (linkedCreate) location.replace(directoryLink());
  }
  return (
    <div className="storage-recovery-stack">
      {writable && available && (
        <PageActions>
          <IconButton
            name="Create backup"
            icon={<Archive />}
            onClick={() => setAction("backup")}
          />
          <IconButton
            name="New snapshot"
            icon={<Camera />}

            className="primary"
            onClick={() => setAction("snapshot")}
          />
        </PageActions>
      )}
      <section
        className="panel storage-recovery-inventory"
        aria-busy={result.busy}
      >
        {claimFilter && (
          <div className="storage-recovery-claim-filter">
            <span>
              Source claim{" "}
              <a href={claimLink(namespace, scope, claimFilter)}>
                {scope}/{claimFilter}
              </a>
            </span>
            <a href={directoryLink(true)}>Clear claim filter</a>
          </div>
        )}
        {list?.state === "partial" && (
          <p className="storage-recovery-notice" role="status">
            {list.message}
          </p>
        )}
        {available ? (
          <RowTable
            view={rows}
            rowKey={(item) => `${item.namespace}/${item.name}/${item.uid}`}
            empty={
              claimFilter
                ? "No volume snapshots for this claim."
                : "No volume snapshots in this scope."
            }
          />
        ) : (
          <p className="empty" role={result.busy ? "status" : "alert"}>
            {result.error || list?.message || "Loading volume snapshots…"}
            {list?.state === "denied" &&
              !inventoryScope &&
              " Select a namespace to check its access."}
          </p>
        )}
        {linkedCreate && (!available || !writable) && !result.busy && (
          <p className="storage-recovery-notice" role="status">
            Snapshot creation requires CSI snapshot access and permission to
            write in the selected namespace.
          </p>
        )}
      </section>
      <details
        className="panel storage-recovery-classes storage-recovery-inventory"
        onToggle={(event) => setClassesOpen(event.currentTarget.open)}
      >
        <summary>Snapshot classes</summary>
        {classesOpen && <SnapshotClasses revision={revision} />}
      </details>
      {writable && available && (action || linkedCreate) && (
        <StorageRecoveryDrawer
          key={`${action || "snapshot"}/${linkedScope}/${linkedClaim}`}
          namespace={linkedCreate || claimFilter ? linkedScope : namespace}
          initialClaim={linkedCreate || claimFilter ? linkedClaim : ""}
          operation={action || "snapshot"}
          revision={revision}
          close={close}
          accepted={(change) => {
            setAction(undefined);
            const target = snapshotLink(change.namespace, change.name, change.uid);
            if (linkedCreate) location.replace(target);
            else location.hash = target;
          }}
        />
      )}
    </div>
  );
}

function snapshotTime(value?: string) {
  return value ? (
    <time dateTime={value}>{new Date(value).toLocaleString()}</time>
  ) : (
    "—"
  );
}

function SnapshotDetail({
  namespace,
  revision,
  writable,
  ns,
  name,
  uid,
}: Props & { ns: string; name: string; uid: string }) {
  const [action, setAction] =
    useState<
      Extract<StorageRecoveryRequest["operation"], "restore" | "delete">
    >();
  const [notice, setNotice] = useState<{ text: string; claim?: string }>();
  const [refresh, setRefresh] = useState(0);
  const result = useData<RecoverySnapshot>(
    snapshotAPI(ns) + "/" + encodeURIComponent(name),
    revision + refresh,
  );
  const item = result.data;
  const selected = useSelectedUID(uid, item?.uid);
  if (item && (!selected || item.uid !== selected)) {
    return (
      <p className="panel storage-recovery-notice" role="alert">
        This snapshot was replaced. <a href={directoryLink()}>Return to Volume snapshots</a> and select the current snapshot.
      </p>
    );
  }
  const backup = item?.kind === "backup";
  return (
    <div className="network-detail storage-recovery-detail">
      <PageActions>
        <IconButton
          name="Refresh snapshot"
          icon={<RefreshCw />}

          onClick={() => setRefresh((v) => v + 1)}
          disabled={result.busy}
        />
        {writable && item?.deletable && (!notice || notice.claim) && (
          <IconButton
            name="Delete snapshot"
            icon={<Trash2 />}
            onClick={() => setAction("delete")}
            className="destructive"
          />
        )}
        {writable && item?.restorable && (!notice || notice.claim) && (
          <IconButton
            name="Restore to new claim"
            icon={<History />}

            className="primary"
            onClick={() => setAction("restore")}
          />
        )}
      </PageActions>
      <header>
        <div>
          <h2>{name}</h2>
          <small>{ns}</small>
        </div>
        {item && <Status value={statuses[item.status]} />}
      </header>
      {notice && (
        <p className="panel storage-recovery-wide" role="status">
          {notice.text}
          {notice.claim && (
            <>
              {" "}
              <a href={claimLink(namespace, ns, notice.claim)}>
                View restored claim {notice.claim}
              </a>
              .
            </>
          )}
        </p>
      )}
      {!item ? (
        <section
          className="panel empty storage-recovery-wide"
          role={result.error ? "alert" : "status"}
        >
          {result.status === 404 && notice
            ? "The snapshot is no longer in Kubernetes."
            : result.error || "Loading snapshot…"}
        </section>
      ) : (
        <>
          <section className="panel" aria-label="Snapshot source">
            <h3>Source</h3>
            <Pair name="Source claim">
              {item.sourceClaim ? (
                <a href={claimLink(namespace, ns, item.sourceClaim)}>
                  {item.sourceClaim}
                </a>
              ) : (
                "Pre-provisioned content"
              )}
            </Pair>
            <Pair name="Snapshot class">{item.snapshotClass || "—"}</Pair>
            <Pair name="Created">{snapshotTime(item.createdAt)}</Pair>
            <Pair name="Managed by">
              {item.managed ? applicationName() : "External"}
            </Pair>
          </section>
          <section className="panel" aria-label="Snapshot content">
            <h3>Snapshot content</h3>
            <Pair name="Content">{item.content || "Waiting for binding"}</Pair>
            <Pair name="Binding">
              {item.binding ? bindingLabel(item.binding) : "Unknown"}
            </Pair>
            <Pair name="CSI driver">{item.driver || "—"}</Pair>
            <Pair name="Recovery type">{recoveryKind(item.kind)}</Pair>
            <Pair name="Restore size">{item.restoreSize || "—"}</Pair>
            <Pair name="Volume mode">{item.volumeMode || "—"}</Pair>
            <Pair name="Retention policy">
              {item.retentionPolicy || "Unverified"}
            </Pair>
            {item.retentionPolicy && (
              <p>{retentionText(item.retentionPolicy, backup)}</p>
            )}
            {item.message && <p role="status">{item.message}</p>}
          </section>
        </>
      )}
      {action && writable && item && (
        <StorageRecoveryDrawer
          key={action}
          namespace={ns}
          operation={action}
          snapshot={item}
          revision={revision + refresh}
          close={() => setAction(undefined)}
          accepted={(change) => {
            setAction(undefined);
            setNotice(
              change.operation === "restore"
                ? {
                    text: "Kubernetes accepted the new claim. The CSI driver restores data asynchronously.",
                    claim: change.name,
                  }
                : {
                    text: "Kubernetes accepted deletion. Refresh to check controller cleanup.",
                  },
            );
            setRefresh((v) => v + 1);
          }}
        />
      )}
    </div>
  );
}

function bindingLabel(binding: NonNullable<RecoverySnapshot["binding"]>) {
  return {
    verified: "Verified",
    pending: "Pending",
    denied: "Access denied",
    missing: "Content missing",
    mismatch: "Identity mismatch",
    unavailable: "Unavailable",
  }[binding];
}

export function Snapshots(props: Props) {
  const { ns, name, uid } = snapshotLocation();
  return ns && name ? (
    <SnapshotDetail key={JSON.stringify([ns, name, uid])} {...props} ns={ns} name={name} uid={uid} />
  ) : (
    <SnapshotDirectory key={props.namespace} {...props} />
  );
}
