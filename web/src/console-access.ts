import type { Capabilities, Identity } from "./api/generated";
import type { Page } from "./model";

export function canWrite(user: Identity | undefined, namespace: string) {
  return (
    !!user?.writable &&
    user.role !== "viewer" &&
    (!user.writeNamespaces ||
      (namespace
        ? user.writeNamespaces.includes(namespace)
        : user.writeNamespaces.length > 0))
  );
}

export function canAdminister(user: Identity | undefined) {
  return user?.role === undefined || user.role === "administrator";
}

// A journal survives a catalog outage. The API checks the actor and
// live namespace identity independently of permission to make changes.
export function canReadInstallations(user?: Identity) {
  return !!(
    (user?.applicationCatalog || (user?.persistentState && user.clusterName)) &&
    (user.mode === "local" ||
      (user.mode === "managed" && user.role === "administrator"))
  );
}

// Controls which screens can open and which actions to offer. The API
// independently checks every request against the live principal and scope.
export function consoleAccess(
  session: Identity | undefined, capabilities: Capabilities | undefined,
  page: Page, namespace: string,
) {
  const moduleID = page.startsWith("module/") ? page.slice(7) : page;
  const optional = page === "workloads" || page === "certificates" ||
    page === "gitops" || page.startsWith("module/");
  const modules = capabilities?.modules;
  const enabled = (id: string) => !capabilities?.features || capabilities.features.includes(id);
  const vmsEnabled = enabled("vms");
  const disksEnabled = enabled("disks");
  const moduleMissing =
    (optional && !!capabilities && !modules?.includes(moduleID)) ||
    ((page === "vms" || page === "disks") && !enabled(page));
  const proxyViewer = session?.mode === "proxy-viewer";
  const workloads = !!modules?.includes("workloads");
  const admin = canAdminister(session);
  const manageApps = workloads && !!session?.writable && admin;
  const deliveryEnabled = !proxyViewer && !!modules?.includes("gitops");
  const operationsEnabled = !proxyViewer && workloads;
  const storageEnabled = !!capabilities && !proxyViewer && (disksEnabled || workloads);
  const showGuestAdministration = vmsEnabled && admin && !proxyViewer;
  const writable = canWrite(session, namespace) && !moduleMissing;
  const canUpload = writable && disksEnabled && session?.uploadConfigured === true;
  // Git proposals require both modules and a cluster administrator.
  // Manual reconciliation and namespace writes use separate grants.
  const canPropose = deliveryEnabled && manageApps &&
    (session.mode === "local" || !!session.allNamespaceAdmin);
  return {
    featureEnabled: enabled, moduleID, optional, moduleMissing, proxyViewer, vmsEnabled, disksEnabled, admin,
    deliveryEnabled, operationsEnabled, storageEnabled, showGuestAdministration,
    manageApps, writable, canUpload, canPropose,
  };
}

export type ConsoleAccess = ReturnType<typeof consoleAccess>;

export function certificateAccess(session: Identity | undefined, query: URLSearchParams, scope: string) {
  const admin = canAdminister(session);
  const allowed = (namespace: string) => admin && canWrite(session, namespace);
  return {
    writable: allowed(query.get("issuerNamespace") || scope),
    canWrite: allowed,
    logAccess: admin && !!session?.writable &&
      (session.mode !== "managed" || !!session.allNamespaceAdmin),
  };
}
