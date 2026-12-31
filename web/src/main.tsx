import { PermissionScope } from "./permission-scope";
import { permissionReads } from "./permission-reads";
import { useMemo } from "react";
import "./welcome-code";
import { useConsoleSession } from "./use-console-session";
import { useConsoleInventory, useModuleInventory } from "./use-console-inventory";
import type { Observation } from "./certificate-health-model";
import type { LauncherInventory } from "./api/generated";
import { ProfileProvider } from "./desk-profile";
import { VMPanels } from "./guest-packages";
import { VMWorkspace } from "./guest-packages";
import { VMTasks } from "./vm-tasks";
import { NetworkingScreen, networkingAccess } from "./networking-routes";
import { NamespaceDiscovery, canReadInstallations } from "./access";
import { sections } from "./platform-sections";
import "./platform.css";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { HeaderTarget, Warnings } from "./components";
import { Dashboard } from "./dashboard";
import {
  inventoryURL,
  resolveResource,
} from "./resource-route";
import { CustomResources, onDemand } from "./console-routes";
import { useConsoleNavigation, useReturnFocus, type Sheet } from "./use-console-navigation";
import type { KnownDisk } from "./actions";
import { useData } from "./use-data";
import { pages, namespaced } from "./model";
import type { Page } from "./model";
// Tool buttons and their portal tooltips are shared across workspaces.
import "./vm-toolbar.css";
import "./style.css";
import type { Capabilities } from "./api/generated";
import { useMainActivity } from "./activity-history";
import { canWrite, consoleAccess } from "./console-access";
import "./administration.css";
import "./resource-table.css";
import "./adaptive.css";
import "./action-icons.css";
import { DeskNavigation, Library } from "./desk-navigation";
import { type Hit } from "./navigation";
import { pageURL } from "./resource-route";
import { clearTab } from "./tab-memory";
import { preferenceKey, setPreferenceScope } from "./preference-key";
import { AppearanceProvider } from "./appearance";
import { useBrand } from "./brand";
import { useUpdateNotice } from "./update-notice";
import { workspace, WorkspaceBoundary } from "./workspace-host";
import { ConsolePanels } from "./console-panels";
import { ConsoleSidebar } from "./console-sidebar";
import { ConsoleHeading } from "./console-heading";
import { ConsoleToolbar } from "./console-toolbar";
import { useDestinations } from "./use-destinations";
import { ObservationScreen } from "./observation-screen";
import { StorageScreen } from "./storage-screen";

const SignIn = onDemand<Parameters<typeof import("./sign-in").SignIn>[0]>(
  () => import("./sign-in").then((m) => ({ default: m.SignIn })),
);
const Handover = onDemand<Parameters<typeof import("./sign-in").Handover>[0]>(
  () => import("./sign-in").then((m) => ({ default: m.Handover })),
);
const Catalog = onDemand<Parameters<typeof import("./catalog").Catalog>[0]>(
  () => import("./catalog").then((m) => ({ default: m.Catalog })),
);
const Platform = onDemand<Parameters<typeof import("./platform").Platform>[0]>(
  () => import("./platform").then((m) => ({ default: m.Platform })),
);
const Activity = onDemand<Parameters<typeof import("./activity").Activity>[0]>(
  () => import("./activity").then((m) => ({ default: m.Activity })),
);
const VirtualNetworks = onDemand<
  Parameters<typeof import("./virtual-networks").VirtualNetworks>[0]
>(() =>
  import("./virtual-networks").then((m) => ({ default: m.VirtualNetworks })),
);
const SecurityGroups = onDemand<
  Parameters<typeof import("./security-groups").SecurityGroups>[0]
>(() =>
  import("./security-groups").then((m) => ({ default: m.SecurityGroups })),
);
const Namespaces = onDemand<
  Parameters<typeof import("./namespaces").Namespaces>[0]
>(() => import("./namespaces").then((m) => ({ default: m.Namespaces })));
const KeyLibrary = onDemand<
  Parameters<typeof import("./ssh-keys").KeyLibrary>[0]
>(() => import("./ssh-keys").then((m) => ({ default: m.KeyLibrary })));
const Launcher = onDemand<Parameters<typeof import("./launcher").default>[0]>(() => import("./launcher"));
const Marketplace = onDemand<
  Parameters<typeof import("./marketplace").Marketplace>[0]
>(() => import("./marketplace").then((m) => ({ default: m.Marketplace })));
const ResourceWorkspace = onDemand<
  Parameters<typeof import("./resource-workspace").ResourceWorkspace>[0]
>(() =>
  import("./resource-workspace").then((m) => ({
    default: m.ResourceWorkspace,
  })),
);
const Certificates = import.meta.env.DEV
  ? lazy(() =>
      import("./certificates").then((m) => ({ default: m.Certificates })),
    )
  : workspace<Parameters<typeof import("./certificates").Certificates>[0]>(
      "cert-manager",
      "Certificate",
      "Certificates",
    );
const DeskSettings = lazy(() => import("./desk-settings"));
function App() {
  const [revision, setRev] = useState(0);
  const login = useConsoleSession(revision);
  const [activeSession, setActiveSession] = useState("");
  const switching = login.enabled && !!activeSession && activeSession !== login.sessionKey;
  useEffect(() => {
    if (switching) {
      clearTab();
      location.reload();
      return;
    }
    if (login.session.data) setActiveSession(login.enabled ? login.sessionKey : "");
  }, [switching, login.enabled, login.sessionKey, login.session.data]);

  // Child effects run before the reload effect. Keep the new account's
  // readers out of this document until its predecessor has been cleared.
  if (switching) return null;

  // A changed grant invalidates every mounted view, including ABI 2 packages
  // whose own reads know only a URL. Keep session polling outside this boundary.
  return <Console key={login.readScope} loginState={login} revision={revision} setRev={setRev} />;
}

function Console({ loginState, revision, setRev }: {
  loginState: ReturnType<typeof useConsoleSession>;
  revision: number;
  setRev: React.Dispatch<React.SetStateAction<number>>;
}) {
  const brand = useBrand();
  const navigationState = useConsoleNavigation(brand.name);
  const {
    route, sheet, setSheet, menu, notice, setNotice,
    setTemplate, setGroupTitle, dirty,
    networkQuery, networkScope, operations, networking, storagePage,
    observePage, itemPage, parentURL, detail, navigate, go, pick, intent, returnRow,
  } = navigationState;
  const { page, namespace, group, tab } = route;
  const [appSearch, setAppSearch] = useState<HTMLDivElement | null>(null);
  const [headerTarget, setHeaderTarget] = useState<HTMLDivElement | null>(null);
  const top = useRef<HTMLHeadingElement>(null);
  const {
    session, sessionRevision, enabled, arrive, handover, ended, signIn, finishHandover,
    sessionKey, readScope, clusterID, actor,
  } = loginState;
  const permissions = useMemo(permissionReads, [readScope]);
  // Console remounts on a grant change. Late probes can only write to the
  // retired map, even when the user regains their original permissions.
  const [certificateObservations] = useState(() => new Map<string, Observation>());
  useEffect(() => {
    const clear = () => certificateObservations.clear();
    window.addEventListener("clusterdesk-session-expired", clear);
    return () => window.removeEventListener("clusterdesk-session-expired", clear);
  }, [certificateObservations]);
  useEffect(() => {
    if (!enabled) {
      setSheet(null);
      setNotice("");
    }
  }, [enabled]);
  const cap = useData<Capabilities>(
    enabled ? "/api/v1/capabilities" : "",
    revision, readScope,
  );
  const platform = Object.hasOwn(sections, page)
    ? (page as keyof typeof sections)
    : undefined;
  const store = page === "marketplace" || page === "apps";
  const activityPage = page === "activity";
  // A 401 rechecks the session. Only a changed grant or a deliberate
  // refresh should restart Activity, never the session check itself.
  const activity = useMainActivity(
    enabled && activityPage, namespace, revision, readScope,
  );
  const access = consoleAccess(session.data, cap.data, page, namespace);
  const {
    moduleID, optional, moduleMissing, proxyViewer, vmsEnabled, disksEnabled, admin,
    deliveryEnabled, operationsEnabled, storageEnabled, showGuestAdministration,
    manageApps, writable, canPropose,
  } = access;
  const known = useMemo(() => new Set(cap.data?.modules), [cap.data?.modules]);
  const networkAccess = networkingAccess(session.data, vmsEnabled, known.has("workloads"));
  const { dns: dnsEnabled, routing: routingEnabled } = networkAccess;
  const certificateWorkspace = page === "certificates" && !proxyViewer;
  const pageName = pages[page] ?? moduleID;
  const preferences = session.data?.preferences;
  const navigation = useDestinations({
    enabled, known, vmsEnabled, disksEnabled, preferences, manageApps, operationsEnabled,
    showGuestAdministration, deliveryEnabled, storageEnabled, proxyViewer, routingEnabled, dnsEnabled,
  });
  const context =
    page === "namespaces" && !namespace
      ? networkQuery.get("context") || ""
      : namespace;
  const personal = page === "favourites" || page === "recent";
  const needsInventory =
    enabled &&
    !observePage &&
    (operations?.inventory ?? true) &&
    !storagePage &&
    (networking?.inventory ?? true) &&
    page !== "security-groups" &&
    page !== "namespaces" &&
    !platform &&
    !optional &&
    !store &&
    !personal &&
    page !== "settings" &&
    !activityPage;
  const { inv, snapshot: s, history, totals, refreshInventory, inventoryRevision } =
    useConsoleInventory(needsInventory, namespace, readScope, revision);
  const { mod, singleKind, tokens, token, pagedViewer, moveBatch, retryBatch, refreshModule, moduleRevision } =
    useModuleInventory({
      page, namespace, readScope, revision,
      moduleID: enabled && optional && (!observePage || proxyViewer) &&
        !certificateWorkspace && known.has(moduleID) ? moduleID : "",
      itemKind: itemPage ? networkQuery.get("itemKind") : null,
      watch: !sheet,
      pollOnly: session.data?.mode === "managed" && !session.data.allNamespaceAdmin && !namespace,
    });
  const result = activityPage ? activity : optional ? mod : inv;
  const activeItem = itemPage
    ? resolveResource(page, networkQuery, s, mod.data?.items || [])
    : undefined;
  useReturnFocus(returnRow, route.navKey, result.data);
  const diskRoute = location.hash;
  function diskDone(message: string, disk?: KnownDisk, removed = false) {
    refreshInventory();
    if (location.hash !== diskRoute) {
      if (message) setNotice(message);
      return;
    }
    let q =
      page === "disks"
        ? new URLSearchParams(location.hash.split("?")[1])
        : new URLSearchParams(namespaced(namespace));
    if (!disk) {
      navigate(removed ? inventoryURL("disks", q) : location.hash, message);
      return;
    }
    if (!disk.uid) {
      navigate(
        inventoryURL("disks", q),
        message + " Check the disk identity in inventory.",
      );
      return;
    }
    if (namespace && namespace !== disk.namespace)
      q = new URLSearchParams({ namespace: disk.namespace });
    q.set("item", disk.name);
    q.set("target", disk.namespace);
    q.set("uid", disk.uid);
    navigate("#/disks?" + q, message);
  }
  const allowed = session.data?.writeNamespaces;
  const workloadDone = (message: string, removed = false) => {
    refreshModule();
    navigate(removed ? parentURL : location.hash, message);
  };
  const vmDone = (message: string) => {
    setSheet(null);
    setNotice(message);
    refreshInventory();
  };
  const login = session.data?.authenticated === false,
    passwordLogin =
      session.data?.authMethod === "password" && (login || handover.length > 0),
    error = session.error || (optional ? cap.error : undefined) || (!activityPage && result.error);
  const loading =
    (session.busy && !session.data) ||
    (enabled &&
      ((optional && cap.busy && !cap.data) || (result.busy && !result.data)));
  const launcherURL =
    enabled && page === "apps" && operationsEnabled &&
    (session.data?.mode !== "managed" || manageApps)
      ? "/api/v1/launcher" + namespaced(namespace) +
        (canReadInstallations(session.data)
          ? (namespace ? "&" : "?") + "includeInstallations=true"
          : "")
      : "";
  const launcher = useData<LauncherInventory>(launcherURL, revision, readScope);
  // Keep the display name when navigating away from the launcher. Never use
  // a changing node label to identify the account or its saved preferences.
  const [nodeHint, setNodeHint] = useState({ key: "", name: "" });
  const checkedNodes = launcherURL && launcher.url === launcherURL && !launcher.error
    ? launcher.data
    : undefined;
  useEffect(() => {
    if (checkedNodes) setNodeHint({ key: sessionKey, name: checkedNodes.nodeName ?? "" });
  }, [checkedNodes, sessionKey]);
  const clusterName =
    session.data?.clusterName ||
    (nodeHint.key === sessionKey && nodeHint.name) ||
    (inv.data?.nodes?.length === 1 && inv.data.nodes[0].name) ||
    (/^(localhost|[0-9.]+|\[.*\])$/.test(location.hostname)
      ? "K3s cluster"
      : location.hostname);
  setPreferenceScope(
    clusterID,
    actor,
    session.data?.mode !== "local" && session.data?.authMethod !== "password",
  );

  const updateVersion = useUpdateNotice(
    session.data?.applicationAdmin && session.data.consoleUpdates
      ? session.data.profileID
      : undefined,
  );
  useEffect(() => {
    if (!session.data) {
      if (session.status === 401 || session.status === 403) clearTab();
      return;
    }
    try {
      const key = "clusterdesk.ui.active";
      if (sessionStorage.getItem(key) !== sessionKey) {
        clearTab();
        sessionStorage.setItem(key, sessionKey);
      }
    } catch {}
    if (!enabled) {
      clearTab();
      return;
    }
    try {
      const key = preferenceKey("namespace");
      const saved = sessionStorage.getItem(key);
      if (!location.hash && localStorage.getItem(preferenceKey("landing")) === "apps") {
        location.replace(pageURL("apps", saved && /^[a-z0-9-]{1,63}$/.test(saved) ? saved : ""));
        return;
      }
      if (!location.hash && saved && /^[a-z0-9-]{1,63}$/.test(saved)) {
        location.replace(pageURL("dashboard", saved));
        return;
      }
      sessionStorage.setItem(key, context);
    } catch {}
  }, [sessionKey, context, enabled, !!session.data, session.status]);
  const [compactNav, collapseNav] = useState(() => {
    try {
      return localStorage.getItem("clusterdesk.collapsed") === "1";
    } catch {
      return false;
    }
  });
  const canCreate = canWrite(session.data, context);
  const uploadConfigured = session.data?.uploadConfigured;
  const actions = useMemo(() => {
    const actions: Hit[] = [];
    function action(name: string, target: Page, sheet: Sheet) {
      const hash = pageURL(target, context);
      actions.push({
        name,
        page: target,
        meta: "Open form · " + (context || "All namespaces"),
        url: hash + "#" + sheet.type,
        run: () => {
          if (location.hash === hash) setSheet(sheet);
          else {
            intent.current = { hash, sheet };
            location.hash = hash;
          }
        },
      });
    }
    if (canCreate) {
      if (vmsEnabled && disksEnabled)
        action("Create VM", "vms", { type: "create" });
      if (disksEnabled) {
        action("Create blank disk", "disks", { type: "blank" });
        if (uploadConfigured)
          action("Upload image", "disks", { type: "upload" });
      }
      if (manageApps)
        action("Create workload", "workloads", { type: "workload" });
    }
    return actions;
  }, [context, intent, setSheet, canCreate, vmsEnabled, disksEnabled, uploadConfigured, manageApps]);
  const layout = (
    <div
      className={
        (compactNav ? "layout compact-nav" : "layout") +
        (arrive ? " arrive" : "")
      }
    >
      <a
        inert={menu}
        className="skip"
        href="#main"
        onClick={(e) => {
          e.preventDefault();
          if (top.current) top.current.focus();
          else document.getElementById("main")?.focus();
        }}
      >
        Skip to main content
      </a>
      <ConsoleSidebar
        brandName={brand.name} clusterName={clusterName} enabled={enabled}
        passwordLogin={passwordLogin} identity={session.data} writable={writable}
        navigation={navigation} state={navigationState} page={page}
        context={context} updateVersion={updateVersion}
      />
      <div className="workspace" inert={menu}>
        <ConsoleToolbar
          state={navigationState} identity={session.data} enabled={enabled} passwordLogin={passwordLogin}
          brandName={brand.name} compactNav={compactNav} collapseNav={collapseNav}
          context={context} pageName={pageName} clusterName={clusterName} store={store}
          setAppSearch={setAppSearch} deliveryEnabled={deliveryEnabled}
          busy={result.busy || session.busy || (page === "apps" && launcher.busy)}
          refresh={() => setRev(v => v + 1)}
        />
        <main data-page={page} id="main" tabIndex={-1}>
          <WorkspaceBoundary key={page}>
          {passwordLogin && session.data ? (
            handover.length > 0 ? (
              <Handover
                accounts={handover}
                onDone={finishHandover}
              />
            ) : (
              <SignIn
                key={ended ?? "none"}
                identity={session.data}
                notice={ended}
                returnTo={
                  ended === "expired"
                    ? [pageName, namespace].filter(Boolean).join(" in ")
                    : undefined
                }
                {...signIn}
              />
            )
          ) : (
            <HeaderTarget.Provider value={headerTarget}>
              <ConsoleHeading
                state={navigationState} access={access} enabled={enabled} pageName={pageName}
                allowed={allowed} top={top} setHeaderTarget={setHeaderTarget}
              />
              {notice && (
                <div className="notice" role="status">
                  {notice}
                </div>
              )}
              {login ? (
                <section className="panel empty">
                  <h2>Sign in to your cluster</h2>
                  {session.data?.loginURL === "/auth/login" ? (
                    <a className="primary" href="/auth/login">
                      Sign in
                    </a>
                  ) : (
                    <p>
                      Configure browser sign-in for this deployment, or use the
                      authenticated local server.
                    </p>
                  )}
                </section>
              ) : enabled && personal ? (
                <Library recent={page === "recent"} />
              ) : enabled && page === "settings" ? (
                <Suspense fallback={<p>Opening settings…</p>}>
                  <DeskSettings identity={session.data!} revision={revision} />
                </Suspense>
              ) : enabled && networking ? (
                <NetworkingScreen
                  route={networking}
                  access={networkAccess}
                  checking={cap.busy}
                  namespace={namespace}
                  scope={networkScope}
                  name={detail}
                  revision={revision}
                  session={session.data}
                  admin={admin}
                  writable={writable}
                  vms={vmsEnabled}
                  workloads={known.has("workloads")}
                />
              ) : enabled && observePage && !proxyViewer ? (
                <ObservationScreen
                  page={observePage} delivery={deliveryEnabled} operations={operationsEnabled}
                  checking={cap.busy} namespace={namespace} scope={networkScope} revision={revision}
                  session={session.data} admin={admin} canPropose={canPropose}
                />
              ) : enabled && operations ? (
                operationsEnabled ? (
                  <Suspense
                    fallback={<p role="status">Loading cluster operations…</p>}
                  >
                    <operations.Screen
                      key={operations.scope({ namespace, readScope, sessionKey, navKey: route.navKey })}
                      namespace={namespace}
                      sessionKey={sessionKey}
                      revision={revision}
                      query={networkQuery}
                      allowed={allowed}
                      admin={admin}
                      sessionWritable={!!session.data?.writable}
                      namespaceWritable={admin && writable}
                      writable={admin && canWrite(session.data, networkScope)}
                      nodeMaintenance={session.data?.nodeMaintenance}
                      dirty={dirty}
                      chooseNamespace={() => setSheet({ type: "scope" })}
                    />
                  </Suspense>
                ) : (
                  <p role="status">
                    {cap.busy
                      ? "Checking access…"
                      : "Enable Workloads in a full console session to use cluster operations."}
                  </p>
                )
              ) : enabled && storagePage ? (
                <StorageScreen
                  page={storagePage} enabled={storageEnabled} checking={cap.busy}
                  namespace={namespace} scope={networkScope} revision={revision}
                  session={session.data} sessionKey={sessionKey} admin={admin}
                />
              ) : enabled && certificateWorkspace && known.has("certificates") ? (
                <Suspense fallback={<p role="status">Loading workspace…</p>}>
                  <Certificates
                    observations={certificateObservations}
                    ingressesEnabled={routingEnabled}
                    key={namespace}
                    namespace={namespace}
                    revision={revision}
                    writable={
                      admin &&
                      canWrite(
                        session.data,
                        networkQuery.get("issuerNamespace") || networkScope,
                      )
                    }
                    canWrite={(ns) => admin && canWrite(session.data, ns)}
                    logAccess={
                      admin &&
                      !!session.data?.writable &&
                      (session.data.mode !== "managed" ||
                        !!session.data.allNamespaceAdmin)
                    }
                  />
                </Suspense>
              ) : page === "virtual-networks" &&
                enabled &&
                vmsEnabled &&
                !proxyViewer ? (
                <VirtualNetworks
                  key={namespace}
                  namespace={namespace}
                  revision={inventoryRevision}
                  vms={inv.data?.vms}
                  partial={
                    !!inv.error ||
                    !!inv.data?.warnings?.some((w) =>
                      w.startsWith("Virtual machines:"),
                    )
                  }
                  allowed={allowed}
                  admin={admin && writable}
                  writable={(ns) => admin && canWrite(session.data, ns)}
                />
              ) : page === "security-groups" && enabled ? (
                showGuestAdministration ? (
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
                    writable={!!session.data?.writable}
                    revision={revision}
                  />
                ) : (
                  <p>
                    Security groups require administrator access and the VM
                    module.
                  </p>
                )
              ) : page === "ssh-keys" && enabled ? (
                showGuestAdministration ? (
                  <>
                    {inv.error && (
                      <p role="alert">VM inventory unavailable. {inv.error}</p>
                    )}
                    <KeyLibrary
                      key={namespace}
                      namespace={namespace}
                      allowed={allowed}
                      writable={writable}
                      vms={s.vms}
                      revision={revision}
                    />
                  </>
                ) : (
                  <p>
                    SSH management requires VM support and administrator access.
                  </p>
                )
              ) : page === "namespaces" && enabled ? (
                admin && session.data?.writable && known.has("workloads") ? (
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
                ) : (
                  <p role="status">
                    {cap.busy
                      ? "Checking access…"
                      : "Namespace administration requires administrator access and the Workloads module."}
                  </p>
                )
              ) : platform && enabled ? (
                admin && session.data?.writable && known.has("workloads") ? (
                  <Platform
                    deliveryEnabled={deliveryEnabled}
                    key={platform + "/" + namespace}
                    kind={platform}
                    ns={namespace}
                    choose={() => setSheet({ type: "scope" })}
                    allowed={allowed}
                    revision={revision}
                  />
                ) : (
                  <p role="status">
                    {cap.busy
                      ? "Checking access…"
                      : "Enable Workloads and sign in with administrator access."}
                  </p>
                )
              ) : enabled && page === "apps" ? (
                <Launcher
                  canPublish={(ns) => admin && canWrite(session.data, ns)}
                  dnsEnabled={dnsEnabled}
                  guided={operationsEnabled && canReadInstallations(session.data)}
                  revision={revision}
                  key={JSON.stringify([sessionKey, namespace, session.data?.role,
                    session.data?.allNamespaceAdmin, session.data?.writeNamespaces])}
                  searchTarget={appSearch}
                  namespace={namespace}
                  apps={launcher}
                  url={launcherURL}
                  retry={() => setRev((v) => v + 1)}
                />
              ) : enabled && store ? (
                <Marketplace
                  identity={session.data}
                  searchTarget={appSearch}
                  namespace={namespace}
                  key={JSON.stringify([
                    session.data?.mode,
                    session.data?.username,
                    session.data?.role,
                    session.data?.writable,
                    session.data?.allNamespaceAdmin,
                    session.data?.writeNamespaces,
                  ])}
                  revision={revision}
                  refreshViewers={() => setRev((current) => current + 1)}
                  installed={known}
                  openModule={(id) =>
                    go(
                      id === "workloads" ||
                        id === "certificates" ||
                        id === "gitops"
                        ? id
                        : (("module/" + id) as Page),
                    )
                  }
                />
              ) : error ? (
                <div className="error" role="alert">
                  <b>
                    Unable to load{" "}
                    {session.error ? "session" : pageName.toLowerCase()}
                  </b>
                  <p>{error}</p>
                  {pagedViewer && tokens.length > 0 && !session.error && (
                    <button onClick={() => moveBatch([])}>First batch</button>
                  )}
                  <button onClick={pagedViewer && mod.error && !session.error
                    ? retryBatch
                    : () => setRev((v) => v + 1)}>Retry</button>
                </div>
              ) : moduleMissing ? (
                <div className="panel empty">
                  This module is unavailable in this installation.
                </div>
              ) : enabled && activityPage ? (
                <Activity
                  key={JSON.stringify([readScope, namespace])}
                  error={activity.error}
                  retry={() => setRev((v) => v + 1)}
                  cancelExpansion={activity.cancelExpansion}
                  items={activity.data?.items}
                  namespace={namespace}
                  loadAll={activity.loadAll}
                  loadMore={activity.loadMore}
                />
              ) : loading ? (
                <div className="panel empty" role="status">
                  Loading inventory…
                </div>
              ) : enabled && result.data ? (
                <>
                  <Warnings
                    items={
                      "warnings" in result.data
                        ? result.data.warnings || []
                        : []
                    }
                  />
                  {itemPage ? (
                    activeItem ? (
                      <ResourceWorkspace
                        key={JSON.stringify([
                          page,
                          namespace,
                          networkQuery.get("target"),
                          networkQuery.get("itemKind"),
                          page === "workloads" && canPropose,
                          detail,
                          networkQuery.get("uid"),
                          session.data?.role,
                          session.data?.username,
                          session.data?.mode,
                          writable,
                        ])}
                        selection={activeItem}
                        canPropose={canPropose}
                        page={page}
                        namespace={namespace}
                        s={s}
                        local={session.data?.mode === "local"}
                        allowed={allowed}
                        admin={admin}
                        writable={
                          "namespace" in activeItem.item &&
                          canWrite(session.data, activeItem.item.namespace) &&
                          !moduleMissing
                        }
                        operationsEnabled={operationsEnabled}
                        routingEnabled={routingEnabled}
                        storageEnabled={storageEnabled}
                        guestsEnabled={vmsEnabled}
                        canUpload={session.data?.uploadConfigured === true}
                        revision={optional ? moduleRevision : inventoryRevision}
                        refresh={optional ? refreshModule : refreshInventory}
                        edit={setSheet}
                        diskDone={diskDone}
                        workloadDone={workloadDone}
                      />
                    ) : pagedViewer && mod.data?.next && !mod.data.items.some((row) =>
                      row.name === networkQuery.get("item") &&
                      row.namespace === (networkQuery.get("target") || "") &&
                      row.kind === networkQuery.get("itemKind")
                    ) ? (
                      <section className="panel empty">
                        <h1>Resource outside this batch</h1>
                        <p role="status">Batch {tokens.length + 1} does not contain this resource. More results are available.</p>
                        <button disabled={mod.busy} onClick={() => {
                          if (mod.data?.next) moveBatch([...tokens, mod.data.next]);
                        }}>Check next batch</button>
                        <a href={parentURL}>Return to {pageName}</a>
                      </section>
                    ) : (
                      <section className="panel empty">
                        <h1>Resource unavailable</h1>
                        <p>
                          This resource was replaced, removed or is outside your
                          access. Return to the inventory to select a current
                          resource.
                        </p>
                        <a href={parentURL}>Return to {pageName}</a>
                      </section>
                    )
                  ) : page === "dashboard" ? (
                    <Dashboard
                      monitoring={operationsEnabled}
                      history={history}
                      totals={totals}
                      vmDetail={(vm) => pick({ type: "vms", item: vm })}
                      featureEnabled={access.featureEnabled}
                      snapshot={s}
                      namespace={namespace}
                      go={go}
                      nodeDetail={(h) => pick({ type: "nodes", item: h })}
                    />
                  ) : page === "vms" ? (
                    <VMWorkspace
                      admin={admin}
                      listKey={route.navKey}
                      key={namespace}
                      actor={
                        session.data?.username || session.data?.mode || "local"
                      }
                      s={s}
                      pick={pick}
                      canManage={(ns) =>
                        canWrite(session.data, ns) && !moduleMissing
                      }
                      refresh={refreshInventory}
                      panel={(vm, pane) => (
                        <VMPanels
                          revision={revision}
                          vm={vm}
                          pane={pane}
                          s={s}
                          pick={pick}
                          writable={
                            canWrite(session.data, vm.namespace) &&
                            !moduleMissing
                          }
                          admin={admin}
                          showGuestAdministration={showGuestAdministration}
                          disks={disksEnabled}
                          notify={vmDone}
                        />
                      )}
                    />
                  ) : (
                    <>
                      {pagedViewer && (tokens.length > 0 || mod.data?.next) && (
                        <nav
                          className="viewer-pages"
                          aria-label="Kubernetes result pages"
                        >
                          <span role="status" aria-atomic="true">
                            Batch {tokens.length + 1} · Search, filters and sorting
                            apply to this batch
                          </span>
                          <button
                            disabled={!tokens.length}
                            onClick={() => moveBatch([])}
                          >
                            First batch
                          </button>
                          <button
                            disabled={!tokens.length}
                            onClick={() => moveBatch(tokens.slice(0, -1))}
                          >
                            Previous batch
                          </button>
                          <button
                            disabled={!mod.data?.next || mod.busy}
                            onClick={() => {
                              if (mod.data?.next)
                                moveBatch([...tokens, mod.data.next]);
                            }}
                          >
                            Next batch
                          </button>
                        </nav>
                      )}
                      <Catalog
                        key={page + namespace + token}
                        page={page}
                        s={s}
                        items={mod.data?.items || []}
                        select={pick}
                        canManage={(ns) => canWrite(session.data, ns)}
                        refresh={optional ? refreshModule : refreshInventory}
                      />
                    </>
                  )}
                </>
              ) : null}
            </HeaderTarget.Provider>
          )}
          </WorkspaceBoundary>
        </main>
      </div>
      <ConsolePanels
        state={navigationState} identity={session.data} access={access} enabled={enabled}
        context={context} inventory={s} inventoryError={inv.error} refreshInventory={refreshInventory}
        workloadDone={workloadDone} diskDone={diskDone}
      />
    </div>
  );
  return (
    <NamespaceDiscovery.Provider value={!!session.data?.allNamespaceAdmin}>
      <ProfileProvider
        enabled={enabled && !!session.data?.preferences}
      >
        <AppearanceProvider enabled={enabled} revision={session.data?.appearanceRevision}>
        <VMTasks
          inventory={inv}
          refreshInventory={refreshInventory}
          readScope={readScope}
          background={enabled && vmsEnabled && session.data?.backgroundPower}
          persistent={session.data?.persistentState}
          actor={
            enabled
              ? session.data?.username || session.data?.mode || "local"
              : ""
          }
          show={page === "vms"}
          longhorn={enabled && page === "longhorn" && (session.data?.mode === "local" || !!session.data?.allNamespaceAdmin)}
        >
          <DeskNavigation
            readScope={readScope}
            enabled={enabled}
            page={page}
            ns={context}
            groups={navigation}
            inventory={inv.data}
            workloads={page === "workloads" && !singleKind ? mod.data : undefined}
            workloadDetail={singleKind ? mod.data : undefined}
            actions={actions}
            revision={revision + sessionRevision}
          >
            <PermissionScope.Provider value={permissions}>{layout}</PermissionScope.Provider>
          </DeskNavigation>
        </VMTasks>
        </AppearanceProvider>
      </ProfileProvider>
    </NamespaceDiscovery.Provider>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
