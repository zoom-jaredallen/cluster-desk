import { guestURL } from "./vm-route";
import { certificateBack, certificateURL } from "./certificate-navigation";
import { dnsLink } from "./dns-navigation";
import { groupURL } from "./group-route";
import { NamespaceScope } from "./namespace-scope";
import { BlankDiskDrawer } from "./guest-packages";
import { ImportDrawer } from "./guest-packages";
import { CreateVM } from "./guest-packages";
import { PoolsDrawer } from "./guest-packages";
import { AttachDrawer, UploadDrawer } from "./guest-packages";
import { lazy } from "react";
import { Drawer } from "./components";
import { WorkspaceBoundary } from "./workspace-host";
import { onDemand } from "./console-routes";
import { canWrite, type ConsoleAccess } from "./console-access";
import { namespaced, type Snapshot } from "./model";
import { pageURL, operationsLink } from "./resource-route";
import { marketURL } from "./market-navigation";
import type { useConsoleNavigation } from "./use-console-navigation";
import type { Identity } from "./api/generated";
import type { KnownDisk } from "./actions";

const ModuleAccess = onDemand<Parameters<typeof import("./module-access").ModuleAccess>[0]>(() =>
  import("./module-access").then((m) => ({ default: m.ModuleAccess })),
);
const CreateWorkload = onDemand<Parameters<typeof import("./workloads").CreateWorkload>[0]>(() =>
  import("./workloads").then((m) => ({ default: m.CreateWorkload })),
);
const ArchivedDeployments = lazy(() =>
  import("./workload-protection").then((m) => ({ default: m.ArchivedDeployments })),
);

type Navigation = Pick<
  ReturnType<typeof useConsoleNavigation>,
  "route" | "sheet" | "setSheet" | "navigate" | "pick" | "go"
>;

type Props = {
  state: Navigation;
  enabled: boolean;
  identity?: Identity;
  access: ConsoleAccess;
  context: string;
  inventory: Snapshot;
  inventoryError?: string;
  refreshInventory: () => void;
  diskDone: (message: string, disk?: KnownDisk, removed?: boolean) => void;
  workloadDone: (message: string, removed?: boolean) => void;
};

export function ConsolePanels(props: Props) {
  const { sheet, setSheet } = props.state;
  if (!sheet) return null;
  return (
    <WorkspaceBoundary
      key={sheet.type}
      fallback={
        <Drawer title="Panel unavailable" onClose={() => setSheet(null)}>
          <p role="alert">Close this panel to keep working or reload to try again.</p>
          <button onClick={() => location.reload()}>Reload</button>
        </Drawer>
      }
    >
      <ActivePanel {...props} />
    </WorkspaceBoundary>
  );
}

function ActivePanel(props: Props) {
  const { state, identity, inventory: s, refreshInventory, enabled, workloadDone, access } = props;
  const {
    route: { page, namespace },
    sheet,
    setSheet,
  } = state;
  const { moduleID, moduleMissing, writable, admin, operationsEnabled } = access;
  const allowed = identity?.writeNamespaces;
  const close = () => setSheet(null);
  if (!sheet) return null;
  if (sheet.type === "scope") return <ScopePanel {...props} />;
  if (!enabled) return null;
  switch (sheet.type) {
    case "pools":
      if (moduleMissing) return null;
      return (
        <PoolsDrawer
          nodes={s.nodes}
          session={identity}
          namespace={namespace}
          choices={s.vms.map((v) => v.namespace)}
          close={close}
          refresh={refreshInventory}
        />
      );
    case "access":
      if (moduleMissing) return null;
      return (
        <ModuleAccess
          managed={page === "workloads" ? allowed : undefined}
          key={moduleID + "/" + namespace}
          module={moduleID}
          namespace={namespace}
          close={close}
        />
      );
    case "workload":
      if (page !== "workloads" || !writable || !admin) return null;
      return <CreateWorkload namespace={namespace} allowed={allowed} close={close} done={workloadDone} />;
    case "archivedDeployments":
      if (!operationsEnabled || page !== "workloads" || !namespace || !writable || !admin) return null;
      return <ArchivedDeployments key={namespace} namespace={namespace} close={close} />;
    default:
      return writable ? <GuestPanel {...props} /> : null;
  }
}

function namespaceTarget({ page, group, tab }: Navigation["route"], ns: string) {
  if (page === "namespaces") {
    return pageURL(page, ns);
  } else if (page === "marketplace") {
    return marketURL({ namespace: ns, release: "", releaseUID: "" });
  } else if (group) {
    return groupURL(ns, group, tab);
  } else if (page === "certificates") {
    const query = new URLSearchParams(certificateBack().split("?")[1]);
    for (const key of ["page", "requests-page", "focusCertificate"]) query.delete(key);
    if (ns) query.set("namespace", ns);
    else query.delete("namespace");
    return certificateURL(query);
  } else if (page === "rollouts") {
    const query = new URLSearchParams(location.hash.split("?")[1]);
    for (const key of ["page", "scope", "kind", "workload", "tab", "uid"]) query.delete(key);
    if (ns) query.set("namespace", ns);
    else query.delete("namespace");
    return "/rollouts" + (query.size ? "?" + query : "");
  } else if (page === "dns") {
    return dnsLink({ namespace: ns, page: "" });
  } else if (page === "limits" && ns) {
    return operationsLink("limits", ns, { scope: ns });
  }
}

function ScopePanel({ state, context, identity, inventory: s, access }: Props) {
  const { route, setSheet, go } = state;
  return (
    <NamespaceScope
      current={context}
      allowed={identity?.writeNamespaces}
      observed={[...s.vms, ...s.disks].map((v) => v.namespace)}
      discover={access.manageApps}
      clusterAdmin={!!identity?.allNamespaceAdmin}
      close={() => setSheet(null)}
      choose={(ns) => {
        const next = namespaceTarget(route, ns);
        if (next === undefined) return go(route.page, ns);
        setSheet(null);
        location.hash = next;
      }}
    />
  );
}

function GuestPanel({
  state,
  identity,
  inventory: s,
  inventoryError,
  access,
  diskDone,
  refreshInventory,
}: Props) {
  const {
    route: { namespace },
    navigate,
    sheet,
    setSheet,
    pick,
  } = state;
  const { admin, showGuestAdministration, disksEnabled, vmsEnabled, canUpload } = access;
  const close = () => setSheet(null);
  const allowed = identity?.writeNamespaces;
  const grantKey = JSON.stringify(allowed);
  switch (sheet?.type) {
    case "create": {
      const sourceDisk = sheet.source;
      if (!vmsEnabled || !disksEnabled || (sourceDisk && !canWrite(identity, sourceDisk.namespace)))
        return null;
      return (
        <CreateVM
          dedicatedArm64={identity?.dedicatedArm64}
          showKeys={showGuestAdministration}
          key={grantKey}
          allowed={allowed}
          namespace={sourceDisk?.namespace ?? namespace}
          sourceDisk={sourceDisk}
          used={new Set(s.vms.flatMap((v) => (v.diskNames ?? []).map((d) => v.namespace + "/" + d)))}
          disks={inventoryError ? [] : s.disks}
          nodes={s.nodes}
          onClose={close}
          onDone={(name, ns, uid) => {
            const destination = uid
              ? guestURL(
                  { name, namespace: ns, uid },
                  "Overview",
                  false,
                  new URLSearchParams({ namespace: ns }),
                )
              : sourceDisk
                ? "#/vms" + namespaced(ns)
                : location.hash;
            navigate(destination, name + " created in " + ns + ".");
            refreshInventory();
          }}
        />
      );
    }
    case "import":
      if (!admin || !disksEnabled) return null;
      return (
        <ImportDrawer
          key={grantKey}
          namespace={namespace}
          allowed={allowed}
          onClose={close}
          done={diskDone}
        />
      );
    case "blank":
      if (!disksEnabled) return null;
      return (
        <BlankDiskDrawer
          key={grantKey}
          allowed={allowed}
          namespace={namespace}
          onClose={close}
          onDone={(d) => diskDone("DataVolume requested. Check its phase before use.", d)}
        />
      );
    case "upload":
      if (!canUpload || (sheet.resume && !canWrite(identity, sheet.resume.namespace))) return null;
      return (
        <UploadDrawer
          nodes={s.nodes}
          key={grantKey}
          allowed={allowed}
          namespace={namespace}
          resume={sheet.resume}
          onClose={() => {
            setSheet(null);
            refreshInventory();
          }}
          onDone={(d, ready) => diskDone(ready ? d.name + " is ready." : "", d)}
        />
      );
    case "attach":
      if (!canWrite(identity, sheet.disk.namespace)) return null;
      return (
        <AttachDrawer
          disk={sheet.disk}
          vms={s.vms}
          onClose={close}
          onDone={(v) => {
            const diskName = sheet.disk.name;
            refreshInventory();
            pick(
              {
                type: "vms",
                item: {
                  ...v,
                  diskNames: [...new Set([...(v.diskNames || []), diskName])],
                },
              },
              diskName + " attached to " + v.name + ".",
            );
          }}
        />
      );
    default:
      return null;
  }
}
