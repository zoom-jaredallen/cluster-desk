import { useEffect, useState, type Ref } from "react";
import {
  ArchiveRestore,
  Download,
  Ellipsis,
  FileSliders,
  Layers3,
  Plus,
  ShieldCheck,
  Upload,
} from "lucide-react";
import { IconButton, ToolButton } from "./vm-tool-button";
import { guidance } from "./platform-sections";
import type { ConsoleAccess } from "./console-access";
import type { useConsoleNavigation } from "./use-console-navigation";
import type { Page } from "./model";

const descriptions: Partial<Record<Page, string>> = {
  "custom-resources": "Inspect approved custom resources in one namespace.",
  settings: "Personal preferences and application storage",
  dashboard: "Cluster capacity and resource inventory",
  activity: "Requests in local time. For accepted requests, check the resource for the final outcome.",
  vms: "Guest configuration and host placement",
  disks: "CDI DataVolumes and attached virtual machines",
  nodes: "Host architecture, capacity and utilization",
  certificates: "Issuance, renewal and trust across the cluster",
  deploy: "Configure a private workload from a container image",
  workloads: "Pods, controllers and scheduled jobs",
  gitops: "Trace Flux sources, revisions and release health",
  drift: "Check Flux ownership and compare desired settings with live resources",
  logs: "Search container output and inspect recent failures",
  capacity: "Compare node requests and usage, then estimate placement",
  alerts: "Investigate failures, silences and preventive checks",
  "application-trace": "Follow connections to the responsible workload",
  monitoring: "Explore resource usage over time",
  marketplace: "Discover apps and check what your cluster needs.",
  apps: "",
  "ssh-keys": "Public keys for first boot and existing guests",
  "virtual-networks": "Connect guests to Kubernetes and physical networks",
  "load-balancers": "Publish workloads and virtual machines through Kubernetes Services",
  diagnostics: "Inspect node conditions, pending pods and recent cluster events",
  limits: "Review namespace quotas, usage and container defaults",
  rollouts: "Track workload progress and recover a failed rollout",
  storage: "Inspect capacity, claims, persistent volumes and storage classes",
  snapshots: "Protect a claim and restore its data to a new volume",
  longhorn: "Monitor storage, inspect replicas and manage recovery",
  dns: "Manage requested names and check resolver answers",
  ingresses: "Route HTTP and HTTPS traffic to Services",
  "security-groups": "Shared traffic rules across namespaces. Review and apply changes in Rollout.",
  ...guidance,
};

type HeadingProps = {
  state: Pick<
    ReturnType<typeof useConsoleNavigation>,
    | "route"
    | "setSheet"
    | "navigate"
    | "detail"
    | "networkQuery"
    | "itemPage"
    | "networking"
    | "storageDetail"
  >;
  access: ConsoleAccess;
  allowed?: string[];
  enabled: boolean;
  pageName: string;
  top: Ref<HTMLHeadingElement>;
  setHeaderTarget: Ref<HTMLDivElement>;
};

export function ConsoleHeading({
  state,
  access,
  allowed,
  enabled,
  pageName,
  top,
  setHeaderTarget,
}: HeadingProps) {
  const {
    route: { page, namespace, group },
    networkQuery,
    detail,
    itemPage,
    setSheet,
  } = state;
  const { showGuestAdministration, writable } = access;
  const resourceName = resourceTitle(state);
  const guestPage = enabled && (page === "vms" || page === "disks");

  return (
    <>
      {!itemPage &&
        !(page === "diagnostics" && networkQuery.get("node") && networkQuery.get("maintenance") === "1") &&
        page !== "clusters" &&
        page !== "stacks" &&
        page !== "namespaces" &&
        !(page === "vms" && detail) &&
        !(group && enabled && showGuestAdministration) && (
          <div className={resourceName ? "pagehead resource-heading" : "pagehead"}>
            <div>
              <h1 ref={top} tabIndex={-1}>
                {resourceName || pageName}
              </h1>
              {!resourceName && (
                <p>
                  {page === "recent"
                    ? "Resources opened in this tab"
                    : page === "favourites"
                      ? "Saved pages, views and resources"
                      : (descriptions[page] ?? "Cluster module inventory")}
                </p>
              )}
            </div>
            <div className="page-actions" ref={setHeaderTarget}>
              {enabled && <HeadingActions state={state} access={access} allowed={allowed} />}
            </div>{" "}
          </div>
        )}
      {guestPage && allowed && !allowed.length && (
        <p className="write-scope">Your account has read-only access.</p>
      )}
      {guestPage && namespace && !!allowed?.length && !writable && (
        <div className="write-scope">
          Read-only in {namespace}.{" "}
          <button className="text" onClick={() => setSheet({ type: "scope" })}>
            Switch namespace
          </button>
        </div>
      )}
    </>
  );
}

function HeadingActions({ state, access, allowed }: Pick<HeadingProps, "state" | "access" | "allowed">) {
  const {
    route: { page, namespace },
    setSheet,
    navigate,
  } = state;
  const { moduleMissing, optional, operationsEnabled, admin, writable, disksEnabled, canUpload } = access;
  const guestTools = page === "vms" && !moduleMissing;
  const workloadTools = page === "workloads" && writable && admin;
  const [moreTools, setMoreTools] = useState(false);
  useEffect(() => setMoreTools(false), [page, namespace]);
  return (
    <>
      {guestTools && (
        <IconButton
          icon={<Ellipsis />}
          className="vm-tools-toggle"
          name={moreTools ? "Fewer VM tools" : "More VM tools"}
          aria-expanded={moreTools}
          onClick={() => setMoreTools(!moreTools)}
        />
      )}
      {!moduleMissing && (optional || page === "vms" || page === "disks") && (
        <IconButton name="API access" icon={<ShieldCheck />} onClick={() => setSheet({ type: "access" })} />
      )}
      {workloadTools && operationsEnabled && namespace && (
        <IconButton
          name="Archived Deployments"
          icon={<ArchiveRestore />}
          onClick={() => setSheet({ type: "archivedDeployments" })}
        />
      )}
      {workloadTools && (
        <>
          <ToolButton
            name="Deploy workload"
            description="Configure a container image or private template"
            icon={<FileSliders />}
            run={() => navigate("#/deploy?namespace=" + encodeURIComponent(namespace))}
          />
          <IconButton
            name="Create workload"
            icon={<Plus />}
            className="primary"
            onClick={() => setSheet({ type: "workload" })}
          />
        </>
      )}
      {guestTools && (
        <IconButton
          name="VM pools"
          icon={<Layers3 />}
          className="pool-open"
          onClick={() => setSheet({ type: "pools" })}
        />
      )}
      {guestTools && disksEnabled && (
        <IconButton
          name="Create VM"
          icon={<Plus />}
          className="primary vm-create-action"
          disabled={!writable}
          description={creationHint(writable, allowed)}
          onClick={() => setSheet({ type: "create" })}
        />
      )}
      {page === "disks" && writable && (
        <IconButton name="Create blank disk" icon={<Plus />} onClick={() => setSheet({ type: "blank" })} />
      )}
      {page === "disks" && writable && admin && (
        <IconButton name="Import image" icon={<Download />} onClick={() => setSheet({ type: "import" })} />
      )}
      {page === "disks" && (
        <IconButton
          name="Upload image"
          icon={<Upload />}
          className="primary"
          disabled={!canUpload}
          description={
            canUpload
              ? "Upload a local image"
              : writable
                ? "Configure the CDI upload proxy to enable uploads"
                : allowed
                  ? allowed.length
                    ? "Choose a managed namespace to upload"
                    : "Your account has read-only access."
                  : "Enable server writes (-allow-writes) to upload"
          }
          onClick={() => setSheet({ type: "upload" })}
        />
      )}
    </>
  );
}

function resourceTitle({
  route: { page },
  networkQuery,
  networking,
  detail,
  storageDetail,
}: HeadingProps["state"]) {
  if (page === "storage") return storageDetail;
  if (page === "certificates" && networkQuery.get("scope")) return networkQuery.get("certificate");
  if (networking) return detail;
  if (page === "rollouts") return networkQuery.get("workload");
  if (page === "monitoring") return networkQuery.get("pod") || networkQuery.get("node");
  return null;
}

function creationHint(writable: boolean, allowed?: string[]) {
  if (writable) return "Create a stopped virtual machine";
  if (!allowed) return "Enable server writes (-allow-writes) to create VMs";
  return allowed.length ? "Choose a managed namespace to create a VM" : "Your account has read-only access.";
}
