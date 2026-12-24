import { applicationName } from "./brand";
import { Expand, Trash2, HardDrive, Database, Layers, ShieldCheck } from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { useActiveDirectory, useVisitedResource } from "./visited-resource";
import { useState, type ReactNode } from "react";
import { Plus } from "lucide-react";
import type {
  StorageAttachment,
  StorageAttachmentList,
  StorageCapacity,
  StorageCapacityLine,
  StorageChangeResult,
  StorageClaim,
  StorageClaimDetail,
  StorageClaimList,
  StorageClassDirectory,
  StorageClassSummary,
  StorageConsumer,
  StorageConsumerList,
  StorageVolume,
  StorageVolumeDetail,
  StorageVolumeList,
} from "./api/generated";
import { PageActions, Pair, ResourceContext, Status } from "./components";
import { displayCapacity, namespaced, quantityGiB } from "./model";
import { RowTable, useRows } from "./resource-table";
import {
  scopedStorage,
  StorageChangeDrawer,
  storageBase,
  type StorageEdit,
} from "./storage-core-change";
import { useData } from "./use-data";
import "./network-detail.css";
import "./storage-core.css";

const tabs = {
  claims: "Claims",
  volumes: "Volumes",
  classes: "Classes",
  capacity: "Capacity",
};

type StorageTab = keyof typeof tabs;
type Availability = StorageClaimList["state"];

const readQuery = () => new URLSearchParams(location.hash.split("?")[1]);

export function storageLocation() {
  const q = readQuery();
  return {
    ns: q.get("scope") ?? "",
    claim: q.get("claim") ?? "",
    volume: q.get("volume") ?? "",
    storageClass: q.get("class") ?? "",
  };
}

function storageLink(detail: Record<string, string> = {}, view?: StorageTab) {
  const q = readQuery();
  for (const key of ["scope", "claim", "volume", "class","uid"]) q.delete(key);
  if (view) {
    for (const key of ["q", "sort", "size", "classFilter", "phase"])
      q.delete(key);
    if (view === "claims") q.delete("view");
    else q.set("view", view);
  }
  for (const [key, value] of Object.entries(detail)) q.set(key, value);
  return "#/storage" + (q.size ? "?" + q : "");
}

export function storageBack() {
  return storageLink();
}

const claimLink = (v: StorageClaim) =>
  storageLink({ scope: v.namespace, claim: v.name });
const volumeLink = (name: string) => storageLink({ volume: name });
const classLink = (name: string) => storageLink({ class: name });

function relatedLink(
  page: "snapshots" | "longhorn",
  query: Record<string, string>,
) {
  const q = new URLSearchParams(query);
  const global = readQuery().get("namespace");
  if (global) q.set("namespace", global);
  return "#/" + page + "?" + q;
}

const availability: Record<Availability, string> = {
  available: "",
  denied: "Kubernetes denied access.",
  missing: "The API or resource is unavailable in this cluster.",
  partial: "Showing a partial inventory. Refresh or narrow the scope.",
  unavailable: "Kubernetes could not complete this read. Refresh to retry.",
};

function ReadNotice({ state, name }: { state: Availability; name: string }) {
  if (state === "available") return null;
  return (
    <p className="storage-notice" role="status">
      {name} · {availability[state]}
    </p>
  );
}

function DirectoryPanel({
  name,
  result,
  state,
  children,
}: {
  name: string;
  result: { busy: boolean; error?: string };
  state?: Availability;
  children: ReactNode;
}) {
  return (
    <section
      className="panel storage-grid"
      aria-label={name}
      aria-busy={result.busy}
    >
      {result.error && (
        <p className="empty" role="alert">
          {result.error}
        </p>
      )}
      {!state && !result.error && (
        <p className="empty" role="status">
          Loading {name.toLowerCase()}…
        </p>
      )}
      {state && <ReadNotice state={state} name={name} />}
      {(state === "available" || state === "partial") && children}
    </section>
  );
}

function ClaimDirectory({
  namespace,
  revision,
}: {
  namespace: string;
  revision: number;
}) {
  const result = useData<StorageClaimList>(
    storageBase + "/claims" + namespaced(namespace),
    revision,
  );
  useActiveDirectory({
    url: result.url,
    sampled: result.sampled,
    claims: result.busy || result.error ? undefined : result.data,
  });
  const view = useRows<StorageClaim>({
    name: "Persistent volume claims",
    rows: result.data?.items ?? [],
    share: true,
    initialOrder: "name:asc",
    searchLabel: "Search claims",
    placeholder: "Search claims",
    columns: [
      {
        key: "name",
        label: "Claim",
        value: (v) => v.name,
        render: (v) => <a href={claimLink(v)}>{v.name}</a>,
      },
      { key: "namespace", label: "Namespace", value: (v) => v.namespace },
      {
        key: "phase",
        label: "Status",
        value: (v) => v.phase,
        render: (v) => <Status value={v.phase} />,
      },
      {
        key: "class",
        label: "StorageClass",
        value: (v) => v.storageClass || "No class",
      },
      {
        key: "requested",
        label: "Requested",
        value: (v) => displayCapacity(v.requested),
        sort: (v) => quantityGiB(v.requested),
      },
      {
        key: "capacity",
        label: "Reported capacity",
        value: (v) => displayCapacity(v.capacity),
        sort: (v) => quantityGiB(v.capacity),
      },
      {
        key: "volume",
        label: "Volume name",
        value: (v) => v.volumeName || undefined,
      },
    ],
    collapseFacets: "drawer",
    facets: [
      {
        key: "phase",
        label: "Status",
        all: "All statuses",
        value: (v) => v.phase,
      },
      {
        key: "classFilter",
        label: "StorageClass",
        all: "All classes",
        value: (v) => v.storageClass || "No class",
      },
    ],
  });
  return (
    <DirectoryPanel
      name="Persistent volume claims"
      result={result}
      state={result.data?.state}
    >
      <RowTable
        view={view}
        rowKey={(v) => v.uid}
        empty="No persistent volume claims in this scope."
      />
    </DirectoryPanel>
  );
}

function VolumeDirectory({ revision }: { revision: number }) {
  const result = useData<StorageVolumeList>(storageBase + "/volumes", revision);
  const view = useRows<StorageVolume>({
    name: "Persistent volumes",
    rows: result.data?.items ?? [],
    share: true,
    initialOrder: "name:asc",
    searchLabel: "Search volumes",
    placeholder: "Search volumes",
    columns: [
      {
        key: "name",
        label: "Volume",
        value: (v) => v.name,
        render: (v) => <a href={volumeLink(v.name)}>{v.name}</a>,
      },
      {
        key: "phase",
        label: "Status",
        value: (v) => v.phase,
        render: (v) => <Status value={v.phase} />,
      },
      {
        key: "class",
        label: "StorageClass",
        value: (v) => v.storageClass || "No class",
      },
      {
        key: "capacity",
        label: "Capacity",
        value: (v) => displayCapacity(v.capacity),
        sort: (v) => quantityGiB(v.capacity),
      },
      {
        key: "reclaim",
        label: "Reclaim policy",
        value: (v) => v.reclaimPolicy,
      },
      {
        key: "driver",
        label: "Provisioner or driver",
        value: (v) => v.driver || undefined,
      },
    ],
    collapseFacets: "drawer",
    facets: [
      {
        key: "phase",
        label: "Status",
        all: "All statuses",
        value: (v) => v.phase,
      },
      {
        key: "classFilter",
        label: "StorageClass",
        all: "All classes",
        value: (v) => v.storageClass || "No class",
      },
    ],
  });
  return (
    <DirectoryPanel
      name="Persistent volumes"
      result={result}
      state={result.data?.state}
    >
      <RowTable
        view={view}
        rowKey={(v) => v.uid}
        empty="No persistent volumes in this cluster."
      />
    </DirectoryPanel>
  );
}

function ClassDirectory({ revision }: { revision: number }) {
  const result = useData<StorageClassDirectory>(
    storageBase + "/classes",
    revision,
  );
  const view = useRows<StorageClassSummary>({
    name: "StorageClasses",
    rows: result.data?.items ?? [],
    share: true,
    initialOrder: "name:asc",
    searchLabel: "Search StorageClasses",
    columns: [
      {
        key: "name",
        label: "StorageClass",
        value: (v) => v.name,
        render: (v) => (
          <>
            <a href={classLink(v.name)}>{v.name}</a>
            {v.isDefault && <small>Default</small>}
          </>
        ),
      },
      {
        key: "provisioner",
        label: "Provisioner",
        value: (v) => v.provisioner || undefined,
      },
      { key: "binding", label: "Binding mode", value: (v) => v.bindingMode },
      {
        key: "reclaim",
        label: "Reclaim policy",
        value: (v) => v.reclaimPolicy,
      },
      {
        key: "expansion",
        label: "Expansion",
        value: (v) => (v.allowExpansion ? "Allowed" : "Disabled"),
      },
    ],
  });
  return (
    <DirectoryPanel
      name="StorageClasses"
      result={result}
      state={result.data?.state}
    >
      <RowTable
        view={view}
        rowKey={(v) => v.uid}
        empty="No StorageClasses in this cluster."
      />
    </DirectoryPanel>
  );
}

function CapacityDirectory({
  namespace,
  revision,
}: {
  namespace: string;
  revision: number;
}) {
  const result = useData<StorageCapacity>(
    storageBase + "/capacity" + namespaced(namespace),
    revision,
  );
  const data = result.data;
  const totals = data?.totals;
  const claimComplete = data?.claimsState === "available";
  const volumeComplete = data?.volumesState === "available";
  const provisionedComplete = volumeComplete && (!namespace || claimComplete);
  const display = (raw: string, complete: boolean) =>
    complete ? displayCapacity(raw) : "Unavailable";
  const view = useRows<StorageCapacityLine>({
    name: "Capacity by StorageClass",
    rows: data?.classes ?? [],
    initialOrder: "name:asc",
    columns: [
      {
        key: "name",
        label: "StorageClass",
        value: (v) => v.storageClass || "No class",
        render: (v) =>
          v.storageClass ? (
            <a href={classLink(v.storageClass)}>{v.storageClass}</a>
          ) : (
            "No class"
          ),
      },
      {
        key: "requested",
        label: "Requested",
        value: (v) => display(v.requested, claimComplete),
        sort: (v) => (claimComplete ? quantityGiB(v.requested) : null),
      },
      {
        key: "provisioned",
        label: "Provisioned",
        value: (v) => display(v.provisioned, provisionedComplete),
        sort: (v) => (provisionedComplete ? quantityGiB(v.provisioned) : null),
      },
      {
        key: "available",
        label: "Available PVs",
        value: (v) => display(v.available, volumeComplete),
        sort: (v) => (volumeComplete ? quantityGiB(v.available) : null),
      },
      {
        key: "pending",
        label: "Pending claims",
        value: (v) => (claimComplete ? v.pendingClaims : undefined),
      },
    ],
  });
  return (
    <DirectoryPanel
      name="Storage capacity"
      result={result}
      state={data ? "available" : undefined}
    >
      {data && totals && (
        <>
          <ReadNotice name="Claims" state={data.claimsState} />
          <ReadNotice name="Volumes" state={data.volumesState} />
          <dl className="storage-totals">
            <div>
              <dt>Requested</dt>
              <dd>{display(totals.requested, claimComplete)}</dd>
              <small>{namespace || "All namespaces"}</small>
            </div>
            <div>
              <dt>Provisioned</dt>
              <dd>{display(totals.provisioned, provisionedComplete)}</dd>
              <small>
                {namespace
                  ? "Verified bindings in " + namespace
                  : "All persistent volumes"}
              </small>
            </div>
            <div>
              <dt>Available PVs</dt>
              <dd>{display(totals.available, volumeComplete)}</dd>
              <small>Unbound volumes across the cluster</small>
            </div>
          </dl>
          <RowTable
            view={view}
            rowKey={(v) => v.storageClass}
            empty="No storage capacity reported."
          />
        </>
      )}
    </DirectoryPanel>
  );
}

function Consumers({ data }: { data: StorageConsumerList }) {
  if (data.state === "available" && data.items.length <= 1) {
    const [item] = data.items;
    return (
      <section className="panel">
        <h2>Consumers and references</h2>
        {item ? (
          <>
            <Pair name={item.kind}>{item.name}</Pair>
            {item.phase && (
              <Pair name="Status">
                <Status value={item.phase} />
              </Pair>
            )}
            {item.node && <Pair name="Node">{item.node}</Pair>}
          </>
        ) : (
          <p>No consumers or active references found.</p>
        )}
      </section>
    );
  }
  return <ConsumersTable data={data} />;
}

function ConsumersTable({ data }: { data: StorageConsumerList }) {
  const view = useRows<StorageConsumer>({
    name: "Claim consumers",
    rows: data.items,
    initialOrder: "kind:asc",
    columns: [
      { key: "name", label: "Consumer", value: (v) => v.name },
      { key: "kind", label: "Kind", value: (v) => v.kind },
      {
        key: "status",
        label: "Status",
        value: (v) => v.phase || undefined,
        render: (v) => (v.phase ? <Status value={v.phase} /> : "—"),
      },
      { key: "node", label: "Node", value: (v) => v.node || undefined },
    ],
  });
  return (
    <section className="panel network-summary storage-grid">
      <h2>Consumers and references</h2>
      <ReadNotice state={data.state} name="Consumers" />
      {(data.state === "available" || data.state === "partial") && (
        <RowTable
          view={view}
          rowKey={(v) => v.kind + "/" + v.namespace + "/" + v.name}
          empty={
            data.state === "partial"
              ? "No consumers in the results read so far."
              : "No consumers or active references found."
          }
        />
      )}
    </section>
  );
}

function attachmentStatus(v: StorageAttachment) {
  return v.deleting ? "Removing" : v.attached ? "Attached" : "Pending";
}

function Attachments({ data }: { data: StorageAttachmentList }) {
  if (data.state === "available" && data.items.length <= 1) {
    const [item] = data.items;
    return (
      <section className="panel">
        <h2>Attachments</h2>
        {item ? (
          <>
            <Pair name="Attachment">{item.name}</Pair>
            <Pair name="Status">
              <Status value={attachmentStatus(item)} />
            </Pair>
            {item.node && <Pair name="Node">{item.node}</Pair>}
            {item.attacher && <Pair name="Driver">{item.attacher}</Pair>}
          </>
        ) : (
          <p>No VolumeAttachment objects for this PV.</p>
        )}
      </section>
    );
  }
  return <AttachmentsTable data={data} />;
}

function AttachmentsTable({ data }: { data: StorageAttachmentList }) {
  const view = useRows<StorageAttachment>({
    name: "Volume attachments",
    rows: data.items,
    initialOrder: "name:asc",
    columns: [
      { key: "name", label: "Attachment", value: (v) => v.name },
      { key: "node", label: "Node", value: (v) => v.node || undefined },
      {
        key: "attacher",
        label: "Driver",
        value: (v) => v.attacher || undefined,
      },
      {
        key: "status",
        label: "Status",
        value: attachmentStatus,
        render: (v) => <Status value={attachmentStatus(v)} />,
      },
    ],
  });
  return (
    <section className="panel network-summary storage-grid">
      <h2>Attachments</h2>
      <ReadNotice state={data.state} name="VolumeAttachments" />
      {(data.state === "available" || data.state === "partial") && (
        <RowTable
          view={view}
          rowKey={(v) => v.name}
          empty={
            data.state === "partial"
              ? "No attachments in the results read so far."
              : "No VolumeAttachment objects for this PV."
          }
        />
      )}
    </section>
  );
}

const bindingMessages: Record<StorageClaimDetail["bindingState"], string> = {
  bound: "Bound",
  unbound: "Unbound",
  stale: "Binding identity could not be verified",
  denied: "Binding lookup denied",
  missing: "Binding target missing",
  unavailable: "Binding lookup unavailable",
};

const eventLabels: Record<string, string> = {
  WaitForFirstConsumer: "The provisioner was waiting for a consumer.",
  WaitForPodScheduled: "The provisioner was waiting for a pod to be scheduled.",
  Provisioning: "The storage provider started provisioning.",
  ExternalProvisioning: "Kubernetes was waiting for the external provisioner.",
  ProvisioningFailed: "The provider reported a provisioning failure.",
  FailedBinding: "Kubernetes reported a binding failure.",
  VolumeMismatch: "Kubernetes reported a volume mismatch.",
  Resizing: "The provider started resizing the volume.",
  FileSystemResizeRequired:
    "The provider reported that the filesystem needed resizing.",
  VolumeResizeFailed: "The provider reported a volume resize failure.",
  FileSystemResizeFailed: "The kubelet reported a filesystem resize failure.",
};

const conditionLabels: Record<string, string> = {
  Resizing: "The volume resize is in progress.",
  FileSystemResizePending:
    "The filesystem resize is pending a mount or kubelet action.",
};

function detailPlaceholder(error: string | undefined, name: string) {
  return (
    <section className="panel empty" role={error ? "alert" : "status"}>
      {error || "Loading " + name + "…"}
    </section>
  );
}

type Edit = (edit: StorageEdit) => void;

function ClaimDetail({
  namespace,
  name,
  revision,
  writable,
  edit,
}: {
  namespace: string;
  name: string;
  revision: number;
  writable: boolean;
  edit: Edit;
}) {
  const result = useData<StorageClaimDetail>(
    scopedStorage(namespace) + "/claims/" + encodeURIComponent(name),
    revision,
  );
  const detail = result.data;
  const replaced = useVisitedResource(detail?.claim.uid);
  if (replaced)
    return detailPlaceholder(
      "This claim has been replaced. Select it again from Volumes and claims.",
      "claim",
    );
  if (!detail) return detailPlaceholder(result.error, "claim");
  const { claim, volume, storageClass } = detail;
  const canGrow =
    claim.managed &&
    volume &&
    storageClass?.allowExpansion &&
    storageClass.provisioner === volume.driver &&
    volume.storageClass === storageClass.name;
  const canDelete =
    claim.managed &&
    ((claim.phase === "Pending" && !claim.volumeName) ||
      detail.bindingState === "bound") &&
    detail.consumers.state === "available" &&
    detail.consumers.items.length === 0 &&
    (!detail.attachments ||
      (detail.attachments.state === "available" &&
        detail.attachments.items.length === 0));
  const change = (action: "grow" | "delete") =>
    edit({
      kind: "claim",
      action,
      namespace: claim.namespace,
      name: claim.name,
      uid: claim.uid,
      requested: claim.requested,
    });
  const activeNodes = new Set(
    detail.consumers.items
      .filter((item) => item.kind === "Pod" && item.node)
      .map((item) => item.node),
  );
  const multipleNodes =
    activeNodes.size > 1 &&
    claim.accessModes.includes("ReadWriteOnce") &&
    !claim.accessModes.includes("ReadWriteMany") &&
    !claim.accessModes.includes("ReadOnlyMany");
  return (
    <div className="network-detail storage-detail" aria-busy={result.busy}>
      <ResourceContext
        icon={<Database size={16} aria-hidden />}
        kind="PersistentVolumeClaim"
        namespace={claim.namespace}
        status={claim.phase}
      />
      {(canGrow || canDelete) && writable && (
        <PageActions>
          {canGrow && (
            <IconButton
              name="Grow claim"
              icon={<Expand />}
              className="primary"
              onClick={() => change("grow")}
            />
          )}
          {canDelete && (
            <IconButton
              name="Delete claim"
              icon={<Trash2 />}
              onClick={() => change("delete")}
              className="destructive"
            />
          )}
        </PageActions>
      )}
      <section className="panel">
        <h2>Capacity and access</h2>
        <Pair name="Requested capacity">
          {displayCapacity(claim.requested)}
        </Pair>
        <Pair name="Reported capacity">{displayCapacity(claim.capacity)}</Pair>
        <Pair name="Access modes">
          {claim.accessModes.join(", ") || "Unknown"}
        </Pair>
        <Pair name="Volume mode">{claim.volumeMode}</Pair>
        <Pair name="Management">
          {claim.managed ? applicationName() : "External"}
        </Pair>
        {writable && claim.managed && !canDelete && (
          <p>
            To remove this claim, resolve all references and attachments and
            complete the dependency checks.
          </p>
        )}
      </section>
      <section className="panel">
        <h2>Binding and class</h2>
        {bindingMessages[detail.bindingState] !== claim.phase && (
          <Pair name="Binding">{bindingMessages[detail.bindingState]}</Pair>
        )}
        <Pair name="Persistent volume">
          {volume ? (
            <a href={volumeLink(volume.name)}>{volume.name}</a>
          ) : (
            claim.volumeName || "—"
          )}
        </Pair>
        <Pair name="StorageClass">
          {storageClass ? (
            <a href={classLink(storageClass.name)}>{storageClass.name}</a>
          ) : (
            claim.storageClass || "No class"
          )}
        </Pair>
        {volume && <Pair name="PV reclaim policy">{volume.reclaimPolicy}</Pair>}
        <ReadNotice state={detail.classState} name="StorageClass" />
        {claim.phase === "Pending" &&
          storageClass?.bindingMode === "WaitForFirstConsumer" && (
            <p>This class binds after Kubernetes schedules a consumer.</p>
          )}
        {detail.conditions.length > 0 && (
          <>
            <h3>Current conditions</h3>
            <ul>
              {detail.conditions.map(
                (code) =>
                  conditionLabels[code] && (
                    <li key={code}>{conditionLabels[code]}</li>
                  ),
              )}
            </ul>
          </>
        )}
        <ReadNotice state={detail.eventsState} name="Claim events" />
        {detail.observations.length > 0 && (
          <>
            <h3>Recorded claim events</h3>
            <ul>
              {detail.observations.map(
                (code) =>
                  eventLabels[code] && <li key={code}>{eventLabels[code]}</li>,
              )}
            </ul>
          </>
        )}
        {(volume?.driver || detail.longhornVolume) && (
          <div className="storage-recovery">
            {volume?.driver === "rancher.io/local-path" ? (
              <p>
                This claim uses node-local storage. CSI snapshots are
                unavailable.
              </p>
            ) : (
              volume?.driver && (
                <div className="storage-links">
                  <a
                    href={relatedLink("snapshots", {
                      scope: claim.namespace,
                      claim: claim.name,
                    })}
                  >
                    Snapshots
                  </a>
                  {writable && (
                    <a
                      href={relatedLink("snapshots", {
                        scope: claim.namespace,
                        create: "1",
                        claim: claim.name,
                      })}
                    >
                      Create snapshot
                    </a>
                  )}
                  {detail.longhornVolume && (
                    <a
                      href={relatedLink("longhorn", {
                        volume: detail.longhornVolume,
                      })}
                    >
                      Longhorn volume
                    </a>
                  )}
                </div>
              )
            )}
          </div>
        )}
      </section>
      {multipleNodes && (
        <p role="status" className="storage-notice network-summary">
          ReadWriteOnce consumers are scheduled on different nodes. Check
          scheduling and attachment before changing the workload.
        </p>
      )}
      <Consumers data={detail.consumers} />
      {detail.attachments && <Attachments data={detail.attachments} />}
    </div>
  );
}

function VolumeDetail({
  name,
  revision,
  writable,
  edit,
}: {
  name: string;
  revision: number;
  writable: boolean;
  edit: Edit;
}) {
  const result = useData<StorageVolumeDetail>(
    storageBase + "/volumes/" + encodeURIComponent(name),
    revision,
  );
  const detail = result.data;
  if (!detail) return detailPlaceholder(result.error, "volume");
  const { volume, claim } = detail;
  return (
    <div className="network-detail storage-detail" aria-busy={result.busy}>
      <ResourceContext
        icon={<HardDrive size={16} aria-hidden />}
        kind="PersistentVolume"
        status={volume.phase}
      />
      {writable && detail.canRetain && (
        <PageActions>
          <IconButton
            name="Set reclaim policy to Retain"
            icon={<ShieldCheck />}
            onClick={() =>
              edit({ kind: "volume", action: "retain", uid: volume.uid, name })
            }
          />
        </PageActions>
      )}
      <section className="panel">
        <h2>Volume</h2>
        <Pair name="Capacity">{displayCapacity(volume.capacity)}</Pair>
        <Pair name="Access modes">
          {volume.accessModes.join(", ") || "Unknown"}
        </Pair>
        <Pair name="Volume mode">{volume.volumeMode}</Pair>
        <Pair name="Reclaim policy">{volume.reclaimPolicy}</Pair>
      </section>
      <section className="panel">
        <h2>Binding and provider</h2>
        {bindingMessages[detail.bindingState] !== volume.phase && (
          <Pair name="Binding">{bindingMessages[detail.bindingState]}</Pair>
        )}
        <Pair name="Claim">
          {claim ? (
            <a href={claimLink(claim)}>
              {claim.namespace}/{claim.name}
            </a>
          ) : (
            "—"
          )}
        </Pair>
        <Pair name="StorageClass">
          {volume.storageClass ? (
            <a href={classLink(volume.storageClass)}>{volume.storageClass}</a>
          ) : (
            "—"
          )}
        </Pair>
        <Pair name="Provisioner or driver">{volume.driver || "Unknown"}</Pair>
        {detail.longhornVolume && (
          <p>
            <a
              href={relatedLink("longhorn", { volume: detail.longhornVolume })}
            >
              Longhorn volume
            </a>
          </p>
        )}
      </section>
      <Attachments data={detail.attachments} />
    </div>
  );
}

function ClassDetail({
  name,
  revision,
  writable,
  edit,
}: {
  name: string;
  revision: number;
  writable: boolean;
  edit: Edit;
}) {
  const result = useData<StorageClassSummary>(
    storageBase + "/classes/" + encodeURIComponent(name),
    revision,
  );
  const detail = result.data;
  if (!detail) return detailPlaceholder(result.error, "StorageClass");
  return (
    <div className="network-detail storage-detail" aria-busy={result.busy}>
      <ResourceContext
        icon={<Layers size={16} aria-hidden />}
        kind="StorageClass"
        status={detail.isDefault ? "Default" : undefined}
      />
      {writable && detail.managed && (
        <PageActions>
          <IconButton
            name="Delete StorageClass"
            icon={<Trash2 />}
            onClick={() =>
              edit({ kind: "class", action: "delete", uid: detail.uid, name })
            }
            className="destructive"
          />
        </PageActions>
      )}
      <section className="panel network-summary">
        <h2>Provisioning</h2>
        <Pair name="Provisioner">{detail.provisioner || "Unknown"}</Pair>
        <Pair name="Binding mode">{detail.bindingMode}</Pair>
        <Pair name="Reclaim policy">{detail.reclaimPolicy}</Pair>
        <Pair name="Expansion">
          {detail.allowExpansion ? "Allowed" : "Disabled"}
        </Pair>
        <Pair name="Management">
          {detail.managed ? applicationName() : "External"}
        </Pair>
      </section>
    </div>
  );
}

export function Storage({
  namespace,
  revision,
  writable,
  clusterWritable,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
  clusterWritable: boolean;
}) {
  const { ns, claim, volume, storageClass } = storageLocation();
  const selected = readQuery().get("view");
  const tab: StorageTab =
    selected === "volumes" || selected === "classes" || selected === "capacity"
      ? selected
      : "claims";
  const detail = ns && claim ? ns + "/" + claim : volume || storageClass;
  const routeKey = JSON.stringify([
    namespace,
    ns,
    claim,
    volume,
    storageClass,
    tab,
  ]);
  return (
    <StorageWorkspace
      key={routeKey}
      {...{
        namespace,
        revision,
        writable,
        clusterWritable,
        ns,
        claim,
        volume,
        storageClass,
        tab,
        detail,
      }}
    />
  );
}

function StorageWorkspace({
  namespace,
  revision,
  writable,
  clusterWritable,
  ns,
  claim,
  volume,
  storageClass,
  tab,
  detail,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
  clusterWritable: boolean;
  ns: string;
  claim: string;
  volume: string;
  storageClass: string;
  tab: StorageTab;
  detail: string;
}) {
  const [change, edit] = useState<StorageEdit>();
  const [notice, setNotice] = useState("");
  const [updated, refresh] = useState(0);
  const current = revision + updated;
  const canEdit = change?.kind === "claim" ? writable : clusterWritable;
  function accepted(result: StorageChangeResult, change: StorageEdit) {
    edit(undefined);
    if (change.action === "create") {
      location.hash =
        change.kind === "claim"
          ? storageLink({ scope: result.namespace, claim: result.name })
          : classLink(result.name);
      return;
    }
    if (change.action === "delete") {
      location.hash = storageBack();
      return;
    }
    setNotice(
      "Kubernetes accepted the change. Watch this resource for reconciliation.",
    );
    refresh((n) => n + 1);
  }
  return (
    <div className="storage-workspace">
      {notice && (
        <p className="storage-notice" role="status">
          {notice}
        </p>
      )}
      {!detail && (
        <nav className="storage-tabs" aria-label="Storage views">
          {(Object.keys(tabs) as StorageTab[]).map((view) => (
            <a
              key={view}
              href={storageLink({}, view)}
              aria-current={tab === view ? "page" : undefined}
            >
              {tabs[view]}
            </a>
          ))}
        </nav>
      )}
      {!detail && tab === "claims" && writable && namespace && (
        <PageActions>
          <IconButton
            name="New claim"
            icon={<Plus />}
            className="primary"
            onClick={() => edit({ kind: "claim", action: "create", namespace })}
          />
        </PageActions>
      )}
      {!detail && tab === "classes" && clusterWritable && (
        <PageActions>
          <IconButton
            name="New StorageClass"
            icon={<Plus />}
            className="primary"
            onClick={() => edit({ kind: "class", action: "create" })}
          />
        </PageActions>
      )}
      {ns && claim ? (
        <ClaimDetail
          namespace={ns}
          name={claim}
          revision={current}
          writable={writable}
          edit={edit}
        />
      ) : volume ? (
        <VolumeDetail
          name={volume}
          revision={current}
          writable={clusterWritable}
          edit={edit}
        />
      ) : storageClass ? (
        <ClassDetail
          name={storageClass}
          revision={current}
          writable={clusterWritable}
          edit={edit}
        />
      ) : tab === "volumes" ? (
        <VolumeDirectory revision={current} />
      ) : tab === "classes" ? (
        <ClassDirectory revision={current} />
      ) : tab === "capacity" ? (
        <CapacityDirectory namespace={namespace} revision={current} />
      ) : (
        <ClaimDirectory namespace={namespace} revision={current} />
      )}
      {change && canEdit && (
        <StorageChangeDrawer
          edit={change}
          revision={current}
          close={() => edit(undefined)}
          accepted={accepted}
        />
      )}
    </div>
  );
}
