import { capacityLink, traceLink } from "./operation-links";
import { HostUsage } from "./host-usage";
import { lazy, Suspense, useLayoutEffect, useRef, useState } from "react";
import type { DeploymentSection } from "./deployment-workspace";
import {
  ArrowRight,
  GitPullRequest,
  Globe,
  SlidersHorizontal,
  Wrench,
  Activity,
  ScrollText,
  Workflow,
  ListRestart,
  Network,
  Plus,
  Link2,
  HardDrive,
  Server,
  Boxes,
} from "lucide-react";
import type { Selection } from "./catalog";
import type { Snapshot, Disk, Page, VM, Host, ModuleItem } from "./model";
import type { KnownDisk } from "./actions";
import { namespaced, displayCapacity } from "./model";
import { guestURL } from "./vm-route";
import { resourceURL, operationsLink } from "./resource-route";
import { Badge, Pair, ResourceContext, Status } from "./components";
import { BlankDiskInfo, canAttachDisk } from "./disk-actions";
import { ManageDisk } from "./guest-packages";
import { BindUpload } from "./placement";
import { WorkloadActions } from "./workloads";
import { PodLogs } from "./pod-logs";
import { FluxMark } from "./git-vm";
import "./resource-workspace.css";

const DeploymentWorkspace = lazy(() => import("./deployment-workspace"));

function Guests({ rows, namespace }: { rows: VM[]; namespace: string }) {
  return rows.length ? (
    <ul className="resource-guests">
      {rows.map((v) => (
        <li key={v.namespace + "/" + v.name}>
          <a href={guestURL(v, "Overview", false, new URLSearchParams(namespaced(namespace)))}>
            <span>
              {v.name}
              <small>{v.namespace}</small>
            </span>
            <Status value={v.status} />
            <ArrowRight size={15} aria-hidden="true" />
          </a>
        </li>
      ))}
    </ul>
  ) : null;
}
type Edit =
  | { type: "attach"; disk: Disk }
  | { type: "create"; source: Disk }
  | { type: "upload"; resume: Disk };
type Props = {
  selection: Selection;
  page: Page;
  namespace: string;
  s: Snapshot;
  local: boolean;
  allowed?: string[];
  admin: boolean;
  writable: boolean;
  canPropose: boolean;
  operationsEnabled: boolean;
  routingEnabled: boolean;
  storageEnabled: boolean;
  guestsEnabled: boolean;
  canUpload: boolean;
  revision: number;
  refresh: () => void;
  edit: (task: Edit) => void;
  diskDone: (message: string, disk?: KnownDisk, removed?: boolean) => void;
  workloadDone: (message: string, removed?: boolean) => void;
};
export function ResourceWorkspace({
  selection: e,
  page,
  namespace,
  s,
  local,
  allowed,
  admin,
  writable,
  canPropose,
  operationsEnabled,
  routingEnabled,
  storageEnabled,
  guestsEnabled,
  canUpload,
  revision,
  refresh,
  edit,
  diskDone,
  workloadDone,
}: Props) {
  const [section, open] = useState<DeploymentSection | undefined>(() => {
    const requested = new URLSearchParams(location.hash.split("?")[1]).get("section");
    return requested === "Recovery" || requested === "Resources" || requested === "Network"
      ? requested
      : "Health";
  });
  const title = useRef<HTMLHeadingElement>(null);
  useLayoutEffect(() => {
    title.current?.focus({ preventScroll: true });
    window.scrollTo(0, 0);
  }, [section]);
  if (e.type === "vms") return null;
  const deployment =
    page === "workloads" &&
    operationsEnabled &&
    e.type === "module" &&
    e.item.kind === "Deployment" &&
    e.item.uid
      ? { ...e.item, uid: e.item.uid }
      : undefined;
  if (deployment && section)
    return (
      <Suspense fallback={<p role="status">Opening Deployment…</p>}>
        <DeploymentWorkspace
          key={deployment.uid}
          item={deployment}
          initial={section}
          inventoryRevision={revision}
          writable={admin && writable}
          actions={
            admin &&
            writable && (
              <section className="resource-section panel deployment-panel">
                <WorkloadActions local={local} item={deployment} done={workloadDone} />
              </section>
            )
          }
          canPropose={canPropose && writable}
          close={() => open(undefined)}
        />
      </Suspense>
    );
  const d = e.item;
  const users =
    e.type === "disks"
      ? s.vms.filter((v) => v.namespace === e.item.namespace && v.diskNames?.includes(e.item.name))
      : e.type === "nodes"
        ? s.vms.filter((v) => v.node === e.item.name)
        : [];
  const bootable =
    e.type === "disks" && e.item.phase === "Succeeded" && !e.item.blank && e.item.format !== "ISO";
  const bootReason =
    e.type === "disks" && !e.item.uid
      ? "Refresh to retrieve the disk identity."
      : users.length
        ? "Another VM references this disk. Use an independent copy for a new VM."
        : "";
  const Icon = e.type === "disks" ? HardDrive : e.type === "nodes" ? Server : Boxes;
  const kind = e.type === "disks" ? "Disk" : e.type === "nodes" ? "Host node" : e.item.kind;
  const host = e.type === "disks" && s.nodes.find((n) => n.name === e.item.provisioningNode);
  return (
    <article className="resource-workspace" aria-labelledby="resource-title">
      <header className="pagehead">
        <div>
          <h1 id="resource-title" tabIndex={-1} ref={title}>
            {d.name}
          </h1>
          <ResourceContext
            icon={<Icon size={16} aria-hidden="true" />}
            kind={kind}
            namespace={"namespace" in d ? d.namespace : undefined}
            status={e.type === "disks" ? e.item.phase : e.type === "module" ? e.item.status : undefined}
          >
            {e.type === "nodes" && <Badge value={e.item.arch} />}
            {e.type === "disks" && <FluxMark owner={e.item.fluxOwner} />}
          </ResourceContext>
        </div>
        <div className="page-actions">
          {deployment && (
            <>
              <button onClick={() => open("Health")}>Application health</button>
              {canPropose && writable && (
                <button onClick={() => open("Image")}>
                  <GitPullRequest size={16} aria-hidden="true" /> Propose change in Git
                </button>
              )}
              <button onClick={() => open("Scaling")}>
                <SlidersHorizontal size={16} aria-hidden="true" /> Autoscaling
              </button>
              <button onClick={() => open("Network")}>
                <Globe size={16} aria-hidden="true" /> Network
              </button>
            </>
          )}
          {e.type === "disks" && (
            <DiskActions
              disk={e.item}
              writable={writable}
              guestsEnabled={guestsEnabled}
              canUpload={canUpload}
              bootable={bootable}
              bootReason={bootReason}
              edit={edit}
            />
          )}
        </div>
      </header>
      {"namespace" in d && d.namespace && !writable && <p className="hint">Read-only in {d.namespace}.</p>}
      <div className="resource-columns">
        {e.type === "disks" ? (
          <DiskDetails
            disk={e.item}
            host={host || undefined}
            nodes={s.nodes}
            namespace={namespace}
            storageEnabled={storageEnabled}
            writable={writable}
            admin={admin}
            refresh={refresh}
            revision={revision}
            diskDone={diskDone}
            guestsEnabled={guestsEnabled}
            users={users}
            bootReason={bootReason}
            bootable={bootable}
          />
        ) : e.type === "nodes" ? (
          <HostDetails
            host={e.item}
            nodes={s.nodes}
            namespace={namespace}
            operationsEnabled={operationsEnabled}
            guestsEnabled={guestsEnabled}
            users={users}
          />
        ) : (
          <ModuleDetails
            item={e.item}
            page={page}
            namespace={namespace}
            operationsEnabled={operationsEnabled}
            routingEnabled={routingEnabled}
            admin={admin}
            writable={writable}
            allowed={allowed}
            local={local}
            workloadDone={workloadDone}
          />
        )}
      </div>
    </article>
  );
}

function DiskDetails({
  disk,
  host,
  nodes,
  namespace,
  storageEnabled,
  writable,
  admin,
  refresh,
  revision,
  diskDone,
  guestsEnabled,
  users,
  bootReason,
  bootable,
}: Pick<
  Props,
  | "namespace"
  | "storageEnabled"
  | "writable"
  | "admin"
  | "refresh"
  | "revision"
  | "diskDone"
  | "guestsEnabled"
> & {
  disk: Disk;
  nodes: Snapshot["nodes"];
  host?: Host;
  users: VM[];
  bootReason: string;
  bootable: boolean;
}) {
  return (
    <>
      <section className="resource-section panel">
        <h2>Disk details</h2>
        <BlankDiskInfo disk={disk} />

        {disk.imageSource && <Pair name="Source">{disk.imageSource}</Pair>}
        {disk.transferProgress && disk.phase !== "Succeeded" && (
          <Pair name="Transfer progress">{disk.transferProgress}</Pair>
        )}
        <Pair name="Original request">{disk.capacity ? displayCapacity(disk.capacity) : "Unavailable"}</Pair>
        <Pair name="Storage class">
          {storageEnabled && disk.storageClass ? (
            <a
              href={operationsLink("storage", namespace, {
                view: "classes",
                class: disk.storageClass,
              })}
            >
              {disk.storageClass}
            </a>
          ) : (
            disk.storageClass || "Default / unspecified"
          )}
        </Pair>
        {disk.format && <Pair name="Image format">{disk.format}</Pair>}
        {disk.claimRequest && (
          <Pair name="PVC request">
            {storageEnabled ? (
              <a
                href={operationsLink("storage", namespace, {
                  scope: disk.namespace,
                  claim: disk.name,
                })}
              >
                {displayCapacity(disk.claimRequest)} · View claim
              </a>
            ) : (
              displayCapacity(disk.claimRequest)
            )}
          </Pair>
        )}

        {disk.provisioningNode && (
          <Pair name="Provisioning node">
            {host ? (
              <a
                href={resourceURL(
                  "nodes",
                  { type: "nodes", item: host },
                  new URLSearchParams(namespaced(namespace)),
                )}
              >
                {host.name}
              </a>
            ) : (
              disk.provisioningNode
            )}
          </Pair>
        )}
        {disk.volumeMode && <Pair name="Volume mode">{disk.volumeMode}</Pair>}
        {disk.fluxOwner && <Pair name="Flux owner">{disk.fluxOwner}</Pair>}
        {writable && disk.uid && (
          <BindUpload key={"bind/" + disk.uid} disk={disk} nodes={nodes} refresh={refresh} />
        )}
      </section>
      <div className="resource-side">
        {(writable || disk.phase !== "Succeeded") && (
          <ManageDisk
            key={"manage/" + disk.uid + "/" + disk.phase}
            disk={disk}
            writable={writable}
            inventoryRevision={revision}
            admin={admin}
            done={diskDone}
          />
        )}
        {guestsEnabled && (
          <section className="resource-section panel">
            <h2>Referencing VMs</h2>
            {bootable && writable && bootReason && <p className="hint">{bootReason}</p>}
            {users.length ? (
              <Guests rows={users} namespace={namespace} />
            ) : (
              <p className="hint">No visible VM references this disk.</p>
            )}
          </section>
        )}
      </div>
    </>
  );
}

function HostDetails({
  host,
  nodes,
  namespace,
  operationsEnabled,
  guestsEnabled,
  users,
}: Pick<Props, "namespace" | "operationsEnabled" | "guestsEnabled"> & {
  host: Host;
  nodes: Snapshot["nodes"];
  users: VM[];
}) {
  return (
    <>
      <section className="resource-section panel">
        <h2>Resource usage</h2>
        <HostUsage host={host} cpu detail />
        <HostUsage host={host} cpu={false} detail />
        <p className="hint">
          {host.capacityBasis === "allocatable"
            ? "Usage includes system processes. The totals are allocatable to pods."
            : "Totals show reported node capacity."}
        </p>
        {operationsEnabled && (
          <nav className="host-links" aria-label="Host tools">
            <a
              className="ns-jump"
              href={operationsLink("diagnostics", namespace, {
                node: host.name,
                view: "nodes",
                maintenance: "1",
              })}
            >
              <Server size={16} aria-hidden="true" /> Plan maintenance
            </a>
            <a
              className="ns-jump"
              href={operationsLink("diagnostics", namespace, {
                node: host.name,
                view: "nodes",
              })}
            >
              <Wrench size={16} aria-hidden="true" /> Scheduling and maintenance
            </a>
            <a
              className="ns-jump"
              href={operationsLink("monitoring", namespace, {
                node: host.name,
              })}
            >
              <Activity size={16} aria-hidden="true" /> Node resource history
            </a>
          </nav>
        )}
      </section>
      {guestsEnabled && (
        <section className="resource-section panel">
          <h2>Visible VMs on this host</h2>
          {users.length > 0 &&
            host.arch &&
            !nodes.some((n) => n.name !== host.name && n.arch === host.arch) && (
              <p className="hint">
                No second {host.arch.toUpperCase()} host is visible. Review the guests below before
                maintenance. Moving them may require downtime.
              </p>
            )}

          {users.length ? (
            <Guests rows={users} namespace={namespace} />
          ) : (
            <p className="hint">No visible VMs in this scope.</p>
          )}
        </section>
      )}
    </>
  );
}

function ModuleDetails({
  item,
  page,
  operationsEnabled,
  namespace,
  routingEnabled,
  admin,
  writable,
  allowed,
  local,
  workloadDone,
}: Pick<
  Props,
  | "page"
  | "operationsEnabled"
  | "namespace"
  | "routingEnabled"
  | "admin"
  | "writable"
  | "allowed"
  | "local"
  | "workloadDone"
> & { item: ModuleItem }) {
  const workloadLinks =
    page === "workloads" &&
    operationsEnabled &&
    ["Deployment", "StatefulSet", "DaemonSet", "Pod"].includes(item.kind);
  return (
    <>
      <section className="resource-section panel">
        <h2>{item.kind} details</h2>
        {item.fields && Object.keys(item.fields).length ? (
          Object.entries(item.fields).map(([label, value]) =>
            page === "workloads" && label === "Phase" && value === item.status ? null : (
              <Pair key={label} name={label}>
                {value || "—"}
              </Pair>
            ),
          )
        ) : (
          <p className="hint">{item.detail}</p>
        )}
        {operationsEnabled && traceLink(item) && (
          <nav className="resource-links" aria-label="Workload diagnostics">
            <a className="ns-jump" href={traceLink(item)}>
              Trace application
            </a>
            {capacityLink(item) && (
              <a className="ns-jump" href={capacityLink(item)}>
                Estimate placement
              </a>
            )}
          </nav>
        )}
        {workloadLinks && (
          <nav className="resource-links" aria-label="Related tools">
            {item.kind !== "Pod" && (
              <a
                className="ns-jump"
                href={operationsLink("rollouts", namespace, {
                  scope: item.namespace,
                  kind: item.kind,
                  workload: item.name,
                  ...(item.uid ? { uid: item.uid } : {}),
                })}
              >
                <ListRestart size={16} /> Rollout and recovery
              </a>
            )}
            {item.kind === "Pod" &&
              (["logs", "monitoring"] as const).map((destination) => (
                <a
                  className="ns-jump"
                  key={destination}
                  href={operationsLink(destination, namespace, {
                    scope: item.namespace,
                    pod: item.name,
                    ...(item.uid ? { uid: item.uid } : {}),
                  })}
                >
                  {destination === "logs" ? <ScrollText size={16} /> : <Activity size={16} />}
                  {destination === "logs" ? "Search pod logs" : "Pod resource history"}
                </a>
              ))}
            {item.kind === "Pod" && (
              <a
                className="ns-jump"
                href={operationsLink("diagnostics", namespace, {
                  view: "pods",
                  scope: item.namespace,
                  pod: item.name,
                  ...(item.uid ? { uid: item.uid } : {}),
                })}
              >
                <Workflow size={16} /> Scheduling diagnostics
              </a>
            )}
            {routingEnabled && admin && writable && ["Deployment", "StatefulSet"].includes(item.kind) && (
              <a
                className="ns-jump"
                href={
                  "#/load-balancers?" +
                  new URLSearchParams({
                    namespace: item.namespace,
                    create: "1",
                    target: item.kind + "/" + item.name,
                  })
                }
              >
                <Network size={16} />
                Publish service
              </a>
            )}
          </nav>
        )}
        {page === "workloads" && item.kind === "Pod" && ((admin && writable) || !allowed) && (
          <PodLogs
            key={item.namespace + "/" + item.name}
            namespace={item.namespace}
            name={item.name}
            containers={item.fields?.Containers ?? ""}
          />
        )}
      </section>
      {page === "workloads" && admin && writable && (
        <section className="resource-section panel">
          <WorkloadActions local={local} key={item.uid} item={item} done={workloadDone} />
        </section>
      )}
    </>
  );
}

function DiskActions({
  disk,
  writable,
  guestsEnabled,
  canUpload,
  bootable,
  bootReason,
  edit,
}: Pick<Props, "writable" | "guestsEnabled" | "canUpload" | "edit"> & {
  disk: Disk;
  bootable: boolean;
  bootReason: string;
}) {
  return writable && guestsEnabled && canAttachDisk(disk) ? (
    <>
      <button
        className={bootable && !bootReason ? undefined : "primary"}
        disabled={!disk.uid}
        title={disk.uid ? undefined : "Disk identity unavailable. Refresh before attaching."}
        onClick={() => edit({ type: "attach", disk: disk })}
      >
        <Link2 size={16} aria-hidden="true" />
        Attach to VM
      </button>
      {bootable && (
        <button
          className={bootReason ? undefined : "primary"}
          disabled={!!bootReason}
          title={bootReason || "Use this disk as the boot volume for a stopped VM"}
          onClick={() => edit({ type: "create", source: disk })}
        >
          <Plus size={16} aria-hidden="true" />
          Create VM from disk
        </button>
      )}
    </>
  ) : writable && canUpload && disk.uid && disk.phase === "UploadReady" ? (
    <button className="primary" onClick={() => edit({ type: "upload", resume: disk })}>
      Upload file
    </button>
  ) : undefined;
}
