import { CustomResources, onDemand } from "./console-routes";
import { canWrite, type ConsoleAccess } from "./console-access";
import type { Identity } from "./api/generated";
import type { Snapshot, Page } from "./model";
import type { sections } from "./platform-sections";
import type { useConsoleNavigation } from "./use-console-navigation";
import type { useConsoleInventory } from "./use-console-inventory";

const Platform = onDemand<Parameters<typeof import("./platform").Platform>[0]>(() =>
  import("./platform").then((m) => ({ default: m.Platform })),
);
const VirtualNetworks = onDemand<Parameters<typeof import("./virtual-networks").VirtualNetworks>[0]>(() =>
  import("./virtual-networks").then((m) => ({ default: m.VirtualNetworks })),
);
const SecurityGroups = onDemand<Parameters<typeof import("./security-groups").SecurityGroups>[0]>(() =>
  import("./security-groups").then((m) => ({ default: m.SecurityGroups })),
);
const Namespaces = onDemand<Parameters<typeof import("./namespaces").Namespaces>[0]>(() =>
  import("./namespaces").then((m) => ({ default: m.Namespaces })),
);
const KeyLibrary = onDemand<Parameters<typeof import("./ssh-keys").KeyLibrary>[0]>(() =>
  import("./ssh-keys").then((m) => ({ default: m.KeyLibrary })),
);

export function guestAdministrationPage(page: Page, { vmsEnabled, proxyViewer }: ConsoleAccess) {
  if (page === "virtual-networks" && vmsEnabled && !proxyViewer) return page;
  if (page === "security-groups" || page === "ssh-keys") return page;
}

export function GuestAdministration({
  page,
  state,
  access,
  identity,
  inventory: inv,
  snapshot: s,
  revision,
  inventoryRevision,
}: {
  page: NonNullable<ReturnType<typeof guestAdministrationPage>>;
  state: Pick<ReturnType<typeof useConsoleNavigation>, "route" | "setTemplate" | "setGroupTitle" | "dirty">;
  access: ConsoleAccess;
  identity?: Identity;
  inventory: ReturnType<typeof useConsoleInventory>["inv"];
  snapshot: Snapshot;
  revision: number;
  inventoryRevision: number;
}) {
  const { route, setTemplate, setGroupTitle, dirty } = state;
  const { group, tab, namespace } = route;
  const { admin, writable, showGuestAdministration } = access;
  const allowed = identity?.writeNamespaces;
  if (page === "virtual-networks")
    return (
      <VirtualNetworks
        key={namespace}
        namespace={namespace}
        revision={inventoryRevision}
        vms={inv.data?.vms}
        partial={!!inv.error || !!inv.data?.warnings?.some((w) => w.startsWith("Virtual machines:"))}
        allowed={allowed}
        admin={admin && writable}
        writable={(ns) => admin && canWrite(identity, ns)}
      />
    );
  if (!showGuestAdministration)
    return (
      <p>
        {page === "security-groups"
          ? "Security groups require administrator access and the VM module."
          : "SSH management requires VM support and administrator access."}
      </p>
    );
  if (page === "security-groups")
    return (
      <SecurityGroups
        route={{
          id: group,
          tab,
          view: route.view,
          template: setTemplate,
          title: setGroupTitle,
          dirty,
        }}
        namespace={namespace}
        writable={!!identity?.writable}
        revision={revision}
      />
    );
  return (
    <>
      {inv.error && <p role="alert">VM inventory unavailable. {inv.error}</p>}
      <KeyLibrary
        key={namespace}
        namespace={namespace}
        allowed={allowed}
        writable={writable}
        vms={s.vms}
        revision={revision}
      />
    </>
  );
}

export function ClusterAdministration({
  platform,
  sessionKey,
  namespace,
  checking,
  access,
  allowed,
  revision,
  choose,
}: {
  platform?: keyof typeof sections;
  sessionKey: string;
  namespace: string;
  checking: boolean;
  access: ConsoleAccess;
  allowed?: string[];
  revision: number;
  choose: () => void;
}) {
  const { manageApps, deliveryEnabled } = access;
  if (!manageApps)
    return (
      <p role="status">
        {checking
          ? "Checking access…"
          : platform
            ? "Enable Workloads and sign in with administrator access."
            : "Namespace administration requires administrator access and the Workloads module."}
      </p>
    );
  if (!platform)
    return (
      <Namespaces
        key={sessionKey}
        receiptScope={sessionKey}
        renderResources={(ns) => (
          <CustomResources key={sessionKey + ":" + ns} namespace={ns} revision={revision} embedded />
        )}
        name={namespace}
        allowed={allowed}
        revision={revision}
      />
    );
  return (
    <Platform
      deliveryEnabled={deliveryEnabled}
      key={platform + "/" + namespace}
      kind={platform}
      ns={namespace}
      choose={choose}
      allowed={allowed}
      revision={revision}
    />
  );
}
