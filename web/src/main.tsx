import { PermissionScope } from "./permission-scope";
import { permissionReads } from "./permission-reads";
import { useMemo } from "react";
import "./welcome-code";
import { useConsoleSession } from "./use-console-session";
import { useConsoleInventory, useModuleInventory } from "./use-console-inventory";
import { marketTab, marketURL } from "./market-navigation";
import type { Observation } from "./certificate-health-model";
import type { LauncherInventory } from "./api/generated";
import { DeskMark } from "./desk-mark";
import { ProfileProvider } from "./desk-profile";
import { Settings as SettingsIcon } from "lucide-react";
import { VMPanels } from "./guest-packages";
import { VMWorkspace, VMCrumbs } from "./guest-packages";
import { VMTasks } from "./vm-tasks";
import { guestURL } from "./vm-route";
import { certificateBack, certificateURL } from "./certificate-navigation";
import { dnsLink } from "./dns-navigation";
import { diagnosticBack } from "./diagnostics-navigation";
import { lbLocation, lbBack } from "./load-balancer-route";
import { groupURL, libraryURL } from "./group-route";
import { NamespaceDiscovery, canReadInstallations } from "./access";
import { NamespaceScope } from "./namespace-scope";
import { sections, guidance } from "./platform-sections";
import "./platform.css";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  ArchiveRestore,
  Bell,
  Box,
  LayoutGrid,
  Network,
  Waypoints,
  Globe,
  Database,
  Camera,
  ChartNoAxesCombined,
  FileSearch,
  GitCompare,
  ChartLine,
  Activity as Pulse,
  Gauge,
  ListRestart,
  LayoutDashboard,
  FolderTree,
  FileSliders,
  Package,
  History,
  Monitor,
  HardDrive,
  Server,
  Boxes,
  ShieldCheck,
  GitFork,
  Store,
  Layers3,
  PanelLeft,
  Plus,
  RefreshCw,
  Shield,
  KeyRound,
  ChevronRight,
  ChevronDown,
  Download,
  Upload,
  LockKeyhole,
  X,
} from "lucide-react";
import { Drawer, HeaderTarget, Warnings } from "./components";
import { snapshotDirectoryLink } from "./storage-navigation";
import { BlankDiskDrawer } from "./guest-packages";
import { ImportDrawer } from "./guest-packages";
import { Dashboard } from "./dashboard";
import {
  inventoryURL,
  resolveResource,
  operationsLink,
} from "./resource-route";
import { useConsoleNavigation, useReturnFocus, type Sheet } from "./use-console-navigation";
import { CreateVM } from "./guest-packages";
import { PoolsDrawer } from "./guest-packages";
import { AttachDrawer, UploadDrawer } from "./guest-packages";
import type { KnownDisk } from "./actions";
import { useData } from "./use-data";
import { pages, namespaced } from "./model";
import type { Page } from "./model";
// Tool buttons and their portal tooltips are shared across workspaces.
import "./vm-toolbar.css";
import "./style.css";
import type { Capabilities } from "./api/generated";
import { useMainActivity } from "./activity-history";
import { canWrite, canAdminister } from "./access";
import "./administration.css";
import "./resource-table.css";
import "./adaptive.css";
import "./action-icons.css";
import { DeskNavigation, Library, Pin, SearchButton } from "./desk-navigation";
import { groups, type Hit } from "./navigation";
import { pageURL } from "./resource-route";
import { ToolButton, IconButton } from "./vm-tool-button";
import { Ellipsis } from "lucide-react";
import { clearTab } from "./tab-memory";
import { preferenceKey, setPreferenceScope } from "./preference-key";
import { Appearance, AppearanceProvider } from "./appearance";
import { useBrand } from "./brand";
import { Boxes as ClusterIcon } from "lucide-react";
import { useUpdateNotice } from "./update-notice";
import { workspace, WorkspaceBoundary } from "./workspace-host";
function onDemand<T extends object>(
  load: () => Promise<{ default: import("react").ComponentType<T> }>,
) {
  const Page = lazy(load);
  return function Section(props: T) {
    return (
      <Suspense fallback={<p role="status">Loading workspace…</p>}>
        <Page {...props} />
      </Suspense>
    );
  };
}
const SignIn = onDemand<Parameters<typeof import("./sign-in").SignIn>[0]>(
  () => import("./sign-in").then((m) => ({ default: m.SignIn })),
);
const Handover = onDemand<Parameters<typeof import("./sign-in").Handover>[0]>(
  () => import("./sign-in").then((m) => ({ default: m.Handover })),
);
const Catalog = onDemand<Parameters<typeof import("./catalog").Catalog>[0]>(
  () => import("./catalog").then((m) => ({ default: m.Catalog })),
);
const ModuleAccess = onDemand<Parameters<typeof import("./module-access").ModuleAccess>[0]>(
  () => import("./module-access").then((m) => ({ default: m.ModuleAccess })),
);
const Platform = onDemand<Parameters<typeof import("./platform").Platform>[0]>(
  () => import("./platform").then((m) => ({ default: m.Platform })),
);
const CreateWorkload = onDemand<
  Parameters<typeof import("./workloads").CreateWorkload>[0]
>(() => import("./workloads").then((m) => ({ default: m.CreateWorkload })));
const Activity = onDemand<Parameters<typeof import("./activity").Activity>[0]>(
  () => import("./activity").then((m) => ({ default: m.Activity })),
);
const LoadBalancers = onDemand<
  Parameters<typeof import("./load-balancers").LoadBalancers>[0]
>(() => import("./load-balancers").then((m) => ({ default: m.LoadBalancers })));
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
const CustomResources = onDemand<
  Parameters<typeof import("./custom-resources").CustomResources>[0]
>(() => import("./custom-resources").then((m) => ({ default: m.CustomResources })));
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
const DNS = lazy(() => import("./dns"));
const ArchivedDeployments = lazy(() => import("./workload-protection").then(m => ({ default: m.ArchivedDeployments })));
const FleetWorkspace = lazy(() => import("./fleet-overview"));
const ApplicationLifecycle = lazy(() =>
  import("./application-lifecycle").then((m) => ({ default: m.ApplicationLifecycle })),
);
const ImageDeployment = lazy(() => import("./image-deployment-view"));
const Intelligence = lazy(() => import("./operational-intelligence"));
const Ingresses = lazy(() =>
  import("./ingresses").then((m) => ({ default: m.Ingresses })),
);
const OperationsDiagnostics = lazy(() =>
  import("./diagnostics-operations").then((m) => ({ default: m.Diagnostics })),
);
const NodeMaintenance = lazy(() =>
  import("./node-maintenance").then((m) => ({ default: m.NodeMaintenance })),
);
const Limits = lazy(() =>
  import("./limits").then((m) => ({ default: m.Limits })),
);
const Rollouts = lazy(() =>
  import("./rollouts").then((m) => ({ default: m.Rollouts })),
);
function operationsBack(page: Page) {
  if (page === "diagnostics") return diagnosticBack(location.hash);
  const q = new URLSearchParams(location.hash.split("?")[1]);
  if (page === "gitops") q.delete("name");
  for (const key of [
    "scope",
    "uid",
    "node",
    "pod",
    "workload",
    "kind",
    "tab",
    "policy",
  ])
    q.delete(key);
  return "#/" + page + (q.size ? "?" + q : "");
}
const Delivery = lazy(() =>
  import("./delivery").then((m) => ({ default: m.Delivery })),
);
const Drift = lazy(() => import("./drift").then((m) => ({ default: m.Drift })));
const Logbook = lazy(() =>
  import("./logbook").then((m) => ({ default: m.Logbook })),
);
const ResourceHistory = lazy(() =>
  import("./resource-history").then((m) => ({ default: m.ResourceHistory })),
);
const Storage = lazy(() =>
  import("./storage").then((m) => ({ default: m.Storage })),
);
const Snapshots = lazy(() =>
  import("./snapshots").then((m) => ({ default: m.Snapshots })),
);
const Longhorn = import.meta.env.DEV ? lazy(() =>
  import("./longhorn").then((m) => ({ default: m.Longhorn })),
) : workspace<Parameters<typeof import("./longhorn").Longhorn>[0]>("longhorn","Longhorn","Longhorn");
function storageBack(page: Page) {
  if (page === "snapshots") return snapshotDirectoryLink();
  const q = new URLSearchParams(location.hash.split("?")[1]);
  for (const key of ["scope", "claim", "volume", "class", "snapshot", "create"])
    q.delete(key);
  return "#/" + page + (q.size ? "?" + q : "");
}
function networkBack(page: "ingresses") {
  const q = new URLSearchParams(location.hash.split("?")[1]);
  for (const k of [
    "scope",
    "certificate",
    "ingress",
    "tab",
    "create",
    "service",
  ])
    q.delete(k);
  return "#/" + page + (q.size ? "?" + q : "");
}
const DeskSettings = lazy(() => import("./desk-settings"));
const descriptions: Partial<Record<Page, string>> = {
  "custom-resources": "Inspect approved custom resources in one namespace.",
  settings: "Personal preferences and application storage",
  dashboard: "Cluster capacity and resource inventory",
  activity:
    "Requests in local time. For accepted requests, check the resource for the final outcome.",
  vms: "Guest configuration and host placement",
  disks: "CDI DataVolumes and attached virtual machines",
  nodes: "Host architecture, capacity and utilization",
  certificates: "Issuance, renewal and trust across the cluster",
  clusters: "Compare installations and recover a deployment",
  stacks: "Manage application components, image updates and Compose imports",
  deploy: "Configure a private workload from a container image",
  workloads: "Pods, controllers and scheduled jobs",
  gitops: "Trace Flux sources, revisions and release health",
  drift:
    "Check Flux ownership and compare desired settings with live resources",
  logs: "Search container output and inspect recent failures",
  capacity: "Compare node requests and usage, then estimate placement",
  alerts: "Investigate failures, silences and preventive checks",
  "application-trace": "Follow connections to the responsible workload",
  monitoring: "Explore resource usage over time",
  marketplace: "Discover apps and check what your cluster needs.",
  apps: "",
  "ssh-keys": "Public keys for first boot and existing guests",
  "virtual-networks": "Connect guests to Kubernetes and physical networks",
  "load-balancers":
    "Publish workloads and virtual machines through Kubernetes Services",
  diagnostics:
    "Inspect node conditions, pending pods and recent cluster events",
  limits: "Review namespace quotas, usage and container defaults",
  rollouts: "Track workload progress and recover a failed rollout",
  storage: "Inspect capacity, claims, persistent volumes and storage classes",
  snapshots: "Protect a claim and restore its data to a new volume",
  longhorn: "Monitor storage, inspect replicas and manage recovery",
  dns: "Manage requested names and check resolver answers",
  ingresses: "Route HTTP and HTTPS traffic to Services",
  "security-groups":
    "Shared traffic rules across namespaces. Review and apply changes in Rollout.",
  ...guidance,
};
type NavItem = { page: Page; icon: typeof Boxes };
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
  const {
    route, sheet, setSheet, menu, setMenu, notice, setNotice,
    openNav, closeNav, isTemplate, setTemplate, setGroupTitle, dirty,
    networkQuery, networkScope, operationsPage, storagePage, storageDetail,
    observePage, itemPage, parentURL, detail, navigate, go, pick, intent, returnRow,
  } = useConsoleNavigation(brand.name);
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
  const moduleID = page.startsWith("module/") ? page.slice(7) : page;
  const optional =
    page === "workloads" ||
    page === "certificates" ||
    page === "gitops" ||
    page.startsWith("module/");
  const known = useMemo(() => new Set(cap.data?.modules), [cap.data?.modules]);
  const featureEnabled = (id: string) =>
    !cap.data?.features || cap.data.features.includes(id);
  const moduleMissing =
    (optional && !!cap.data && !known.has(moduleID)) ||
    ((page === "vms" || page === "disks") && !featureEnabled(page));
  const proxyViewer = session.data?.mode === "proxy-viewer";
  const dnsEnabled =
    !!session.data &&
    (("dnsAdmin" in session.data && session.data.dnsAdmin === true) ||
      ("dnsReader" in session.data && session.data.dnsReader === true));
  const deliveryEnabled = !proxyViewer && known.has("gitops");
  const operationsEnabled = !proxyViewer && known.has("workloads");
  const storageEnabled =
    !proxyViewer && (featureEnabled("disks") || known.has("workloads"));
  const routingEnabled =
    !proxyViewer && (featureEnabled("vms") || known.has("workloads"));
  const certificateWorkspace = page === "certificates" && !proxyViewer;
  const showGuestAdministration =
    featureEnabled("vms") &&
    canAdminister(session.data) &&
    session.data?.mode !== "proxy-viewer";
  const [moreTools, setMoreTools] = useState(false);
  useEffect(() => setMoreTools(false), [page, namespace]);
  const pageName = pages[page] ?? moduleID;
  const resourceName =
    page === "storage"
      ? storageDetail
      : page === "certificates" && networkQuery.get("scope")
        ? networkQuery.get("certificate")
        : page === "dns" || page === "ingresses" || page === "load-balancers"
          ? detail
          : page === "rollouts"
            ? networkQuery.get("workload")
            : page === "monitoring"
              ? networkQuery.get("pod") || networkQuery.get("node")
              : null;
  const manageApps =
    known.has("workloads") &&
    session.data?.writable &&
    canAdminister(session.data);
  // The open search palette depends on the ordered destinations and actions.
  // An unchanged session recheck should not invalidate the inventory index.
  const vmsEnabled = featureEnabled("vms");
  const disksEnabled = featureEnabled("disks");
  const preferences = session.data?.preferences;
  const navigation = useMemo(() => {
    const cluster: NavItem[] = [{ page: "dashboard", icon: LayoutDashboard }];
    cluster.push({ page: "apps", icon: LayoutGrid });
    if (manageApps) cluster.push({ page: "namespaces", icon: FolderTree });
    cluster.push(
      { page: "nodes", icon: Server },
      ...(operationsEnabled
        ? [
            { page: "clusters" as const, icon: Server },
            { page: "capacity" as const, icon: ChartNoAxesCombined },
            { page: "alerts" as const, icon: Bell },
            { page: "monitoring" as const, icon: ChartLine },
            { page: "logs" as const, icon: FileSearch },
            { page: "diagnostics" as const, icon: Pulse },
            { page: "custom-resources" as const, icon: Box },
            { page: "limits" as const, icon: Gauge },
          ]
        : []),
      { page: "activity", icon: History },
      ...(preferences
        ? [{ page: "settings" as const, icon: SettingsIcon }]
        : []),
    );
    const guests: NavItem[] = [];
    if (vmsEnabled) guests.push({ page: "vms", icon: Monitor });
    if (disksEnabled) guests.push({ page: "disks", icon: HardDrive });
    if (showGuestAdministration)
      guests.push({ page: "ssh-keys", icon: KeyRound });
    const apps: NavItem[] = [];
    if (known.has("workloads")) apps.push({ page: "workloads", icon: Boxes });
    if (manageApps && !proxyViewer) apps.push({ page: "deploy", icon: FileSliders });
    if (operationsEnabled) apps.push({ page: "stacks", icon: Layers3 });
    if (operationsEnabled) apps.push({ page: "rollouts", icon: ListRestart });
    if (manageApps)
      apps.push(
        { page: "helmreleases", icon: Package },
        { page: "configmaps", icon: FileSliders },
        { page: "secrets", icon: LockKeyhole },
      );
    const services: NavItem[] = [];

    if (known.has("gitops")) services.push({ page: "gitops", icon: GitFork });
    if (deliveryEnabled) services.push({ page: "drift", icon: GitCompare });
    for (const id of [...known].sort()) {
      if (
        !["workloads", "certificates", "gitops"].includes(id) &&
        /^[a-z][a-z0-9-]{0,62}$/.test(id)
      )
        services.push({ page: ("module/" + id) as Page, icon: Layers3 });
    }
    services.push({ page: "marketplace", icon: Store });
    const available = {
      Cluster: cluster,
      Virtualization: guests,
      Storage: storageEnabled
        ? [
            { page: "storage" as const, icon: Database },
            { page: "snapshots" as const, icon: Camera },
            { page: "longhorn" as const, icon: ChartNoAxesCombined },
          ]
        : [],
      Networking: [
        ...(vmsEnabled && !proxyViewer
          ? [{ page: "virtual-networks" as const, icon: Waypoints }]
          : []),
        ...(routingEnabled
          ? [
              { page: "load-balancers" as const, icon: Network },
              { page: "ingresses" as const, icon: Globe },
            ]
          : []),
        ...(dnsEnabled ? [{ page: "dns" as const, icon: Waypoints }] : []),
        ...(known.has("certificates")
          ? [{ page: "certificates" as const, icon: ShieldCheck }]
          : []),
        ...(showGuestAdministration
          ? [{ page: "security-groups" as const, icon: Shield }]
          : []),
      ],
      Applications: apps,
      Services: services,
    };
    return groups(Object.values(available).flat(), enabled);
  }, [
    enabled, known, vmsEnabled, disksEnabled, preferences, manageApps, operationsEnabled,
    showGuestAdministration, deliveryEnabled, storageEnabled, proxyViewer, routingEnabled, dnsEnabled,
  ]);
  const context =
    page === "namespaces" && !namespace
      ? networkQuery.get("context") || ""
      : namespace;
  const personal = page === "favourites" || page === "recent";
  const needsInventory =
    enabled &&
    !observePage &&
    !operationsPage &&
    !storagePage &&
    page !== "load-balancers" &&
    page !== "dns" &&
    page !== "ingresses" &&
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
  const admin = canAdminister(session.data);
  // Git proposals require both modules and a cluster-wide Git administrator.
  // Manual Flux reconciliation and scoped Deployment writes have separate grants.
  const canPropose = deliveryEnabled && operationsEnabled && admin &&
    !!session.data?.writable && (session.data.mode === "local" || !!session.data.allNamespaceAdmin);
  const writable = canWrite(session.data, namespace) && !moduleMissing,
    canUpload =
      writable &&
      featureEnabled("disks") &&
      session.data?.uploadConfigured === true;
  const workloadDone = (message: string, removed = false) => {
    refreshModule();
    navigate(removed ? parentURL : location.hash, message);
  };
  const vmDone = (message: string) => {
    setSheet(null);
    setNotice(message);
    refreshInventory();
  };
  const sourceDisk = sheet?.type === "create" ? sheet.source : undefined;
  const login = session.data?.authenticated === false,
    passwordLogin =
      session.data?.authMethod === "password" && (login || handover.length > 0),
    error = session.error || (optional ? cap.error : undefined) || (!activityPage && result.error);
  const loading =
    (session.busy && !session.data) ||
    (enabled &&
      ((optional && cap.busy && !cap.data) || (result.busy && !result.data)));
  const localSearch = page === "apps" || (page === "marketplace" && !marketTab());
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
  const [fullPath, expandPath] = useState(false);
  useEffect(() => expandPath(false), [route.navKey]);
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
      {menu && (
        <button
          className="scrim"
          aria-hidden="true"
          tabIndex={-1}
          onClick={() => setMenu(false)}
        />
      )}
      <aside id="main-sidebar" className={"sidebar " + (menu ? "open" : "")}>
        <div className="brand">
          <DeskMark />
          <span className="desk-name" title={brand.name}>{brand.name}</span>
          <button
            ref={closeNav}
            className="menu-close"
            aria-label="Close navigation"
            onClick={() => setMenu(false)}
          >
            <X />
          </button>
        </div>
        {enabled && (
          <div className="desk-cluster" title={clusterName}>
            <ClusterIcon size={20} />
            <span>
              <small>Cluster</small>
              {clusterName}
            </span>
          </div>
        )}
        <nav aria-label="Main navigation">
          {!passwordLogin &&
            Object.entries(navigation).map(
              ([label, items]) =>
                items.length > 0 && (
                  <div key={label} role="group" aria-label={label}>
                    <p className="nav-group">{label}</p>
                    {items.map(({ page: p, icon: Icon }) => (
                      <a
                        key={p}
                        aria-label={pages[p] ?? p.slice(7)}
                        title={pages[p] ?? p.slice(7)}
                        className={page === p ? "current" : ""}
                        href={p === "settings" && updateVersion ? "#/settings?section=updates" : pageURL(p, context)}
                        aria-current={page === p ? "page" : undefined}
                        onClick={() => setMenu(false)}
                      >
                        <Icon />
                        {pages[p] ?? p.slice(7)}
                        {p === "settings" && updateVersion && (
                          <small style={{ color: "var(--nav-accent)" }} title={"Cluster Desk " + updateVersion + " available"}>Update</small>
                        )}
                      </a>
                    ))}
                  </div>
                ),
            )}
        </nav>
        <div className="sidebar-foot">
          <LockKeyhole size={16} />
          {passwordLogin ? (
            <span>
              Not signed in
              <small className="sign-in-where">{location.host}</small>
            </span>
          ) : (
            <span>
              {session.data?.username ||
                (session.data?.mode === "local"
                  ? "Local session"
                  : "Cluster session")}
              <small>
                {session.data?.role ||
                  (writable ? "Write access enabled" : "Read-only inventory")}
              </small>
            </span>
          )}
          {enabled &&
            (!!session.data?.loginURL ||
              session.data?.authMethod === "password") && (
              <button
                aria-label="Sign out"
                className="logout"
                onClick={async () => {
                  try {
                    const r = await fetch("/auth/logout", {
                      method: "POST",
                      credentials: "same-origin",
                      headers: { "X-ClusterDesk-Request": "1" },
                    });
                    if (!r.ok) throw Error();
                    sessionStorage.setItem("cd-signed-out", "1");
                    clearTab();
                    location.reload();
                  } catch {
                    setNotice(
                      "Sign out failed. Retry before leaving this device.",
                    );
                  }
                }}
              >
                Sign out
              </button>
            )}
        </div>
      </aside>
      <div className="workspace" inert={menu}>
        {passwordLogin ? (
          <header className="topbar sign-in-bar">
            <span className="sign-in-brand">
              <DeskMark />
              <span className="desk-name" title={brand.name}>{brand.name}</span>
            </span>
            <span className="sign-in-host">
              <LockKeyhole size={14} aria-hidden="true" />
              <span>{location.host}</span>
            </span>
          </header>
        ) : (
          <header className="topbar">
            <button
              ref={openNav}
              aria-controls="main-sidebar"
              aria-expanded={menu}
              className="mobile-menu icon-button"
              aria-label="Open navigation"
              onClick={() => setMenu(true)}
            >
              <PanelLeft />
            </button>
            <ToolButton
              styleName="compact-toggle"
              name={
                compactNav
                  ? "Expand main navigation"
                  : "Collapse main navigation"
              }
              description="Switch between labelled sections and the icon rail."
              icon={<PanelLeft size={18} />}
              pressed={compactNav}
              run={() => {
                collapseNav(!compactNav);
                try {
                  localStorage.setItem(
                    "clusterdesk.collapsed",
                    compactNav ? "0" : "1",
                  );
                } catch {}
              }}
            />
            <nav
              className={
                "breadcrumbs" +
                (page === "vms" ? " guest-crumbs" : "") +
                (fullPath ? " full-path" : "") +
                (detail ? " has-detail" : "")
              }
              aria-label="Breadcrumb"
            >
              {detail && (
                <button
                  className="path-toggle"
                  aria-label={fullPath ? "Collapse path" : "Show full path"}
                  aria-expanded={fullPath}
                  onClick={() => expandPath(!fullPath)}
                >
                  <Ellipsis size={18} />
                </button>
              )}
              {page !== "dashboard" && (
                <>
                  <a
                    href={pageURL("dashboard", context)}
                    aria-label="Cluster dashboard"
                  >
                    <LayoutDashboard size={16} />
                    <span className="crumb-cluster" title={clusterName}>
                      {clusterName}
                    </span>
                  </a>
                  <ChevronRight size={14} />
                </>
              )}
              {page === "vms" ? (
                <VMCrumbs />
              ) : detail ? (
                <>
                  <a
                    aria-label={"Back to " + pageName}
                    href={
                      itemPage
                        ? parentURL
                        : group
                          ? libraryURL(
                              namespace,
                              isTemplate ? "Templates" : "Groups",
                            )
                          : page === "gitops"
                            ? operationsBack(page)
                            : observePage
                              ? operationsLink(page, namespace, {})
                              : operationsPage
                                ? operationsBack(page)
                                : storagePage
                                  ? storageBack(page)
                                  : page === "load-balancers"
                                    ? lbBack()
                                    : page === "certificates"
                                      ? certificateBack()
                                      : page === "ingresses"
                                        ? networkBack(page)
                                        : page === "dns"
                                          ? dnsLink()
                                          : pageURL("namespaces", context)
                    }
                  >
                    {pageName}
                  </a>
                  <ChevronRight size={14} />
                  {page === "limits" &&
                    networkQuery.get("policy") &&
                    networkScope && (
                      <>
                        <a
                          href={operationsLink("limits", namespace, {
                            scope: networkScope,
                          })}
                        >
                          {networkScope}
                        </a>
                        <ChevronRight size={14} />
                      </>
                    )}
                  {group ? (
                    <a
                      className="group-crumb"
                      href={groupURL(namespace, group)}
                      title={detail}
                    >
                      {detail}
                    </a>
                  ) : (
                    <span aria-current="page">{detail}</span>
                  )}
                  {group && (
                    <>
                      <ChevronRight size={14} />
                      <span aria-current="page">
                        {tab[0].toUpperCase() + tab.slice(1)}
                      </span>
                    </>
                  )}
                </>
              ) : (
                <span aria-current="page">{pageName}</span>
              )}
            </nav>
            {enabled && (
              <>
                {localSearch ? <div className="app-search-slot" ref={setAppSearch}/> : <SearchButton />}
                {!store && <Pin />}
              </>
            )}
            {enabled && (
              <Appearance
                showPicker={
                  !store ||
                  (!session.data?.preferences && !!session.data?.appearanceRevision)
                }
                quickPalette={!session.data?.preferences}
              />
            )}
            {enabled && (
              <button
                className="scope"
                aria-label={context || "All namespaces"}
                title={
                  ([
                    "nodes",
                    "settings",
                    ...(page === "marketplace" && marketTab() !== "applications" ? ["marketplace"] : []),
                    "namespaces",
                  ].includes(page)
                    ? "Cluster-wide page. Namespace for other pages · "
                    : "Namespace · ") + (context || "All namespaces")
                }
                onClick={() => {
                  setSheet({ type: "scope" });
                }}
              >
                {context && context.length > 8 ? (
                  <span className="scope-name">
                    <span>{context.slice(0, -6)}</span>
                    <span>{context.slice(-6)}</span>
                  </span>
                ) : (
                  <span>{context || "All namespaces"}</span>
                )}
                <ChevronDown size={14} />
              </button>
            )}{" "}
            {page !== "diagnostics" &&
              page !== "deploy" && page !== "capacity" && page !== "alerts" && page !== "application-trace" &&
              page !== "rollouts" &&
              page !== "monitoring" &&
              !(page === "gitops" && deliveryEnabled) && (
                <ToolButton
                  styleName="refresh"
                  name="Refresh"
                  description="Read the latest state from the cluster."
                  icon={<RefreshCw size={17} />}
                  blocked={
                    result.busy || session.busy || (page === "apps" && launcher.busy) ? "Refresh in progress." : ""
                  }
                  run={() => setRev((v) => v + 1)}
                />
              )}
          </header>
        )}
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
                      {!resourceName && <p>
                        {page === "recent"
                          ? "Resources opened in this tab"
                          : page === "favourites"
                            ? "Saved pages, views and resources"
                            : (descriptions[page] ??
                              "Cluster module inventory")}
                      </p>}
                    </div>
                    <div className="page-actions" ref={setHeaderTarget}>
                      {page === "vms" && enabled && !moduleMissing && (
                        <IconButton
                          icon={<Ellipsis />}
                          className="vm-tools-toggle"
                          name={moreTools ? "Fewer VM tools" : "More VM tools"}
                          aria-expanded={moreTools}
                          onClick={() => setMoreTools(!moreTools)}
                        />
                      )}
                      {enabled &&
                        !moduleMissing &&
                        (optional || page === "vms" || page === "disks") && (
                          <IconButton
                            name="API access"
                            icon={<ShieldCheck />}
                            onClick={() => setSheet({ type: "access" })}
                          />
                        )}
                      {enabled && operationsEnabled && page === "workloads" && namespace && writable && admin && (
                        <IconButton name="Archived Deployments" icon={<ArchiveRestore />} onClick={() => setSheet({ type: "archivedDeployments" })} />
                      )}
                      {enabled && page === "workloads" && writable && admin && (
                        <ToolButton name="Deploy workload" description="Configure a container image or private template" icon={<FileSliders />} run={() => navigate("#/deploy?namespace=" + encodeURIComponent(namespace))} />
                      )}
                      {enabled && page === "workloads" && writable && admin && (
                        <IconButton
                          name="Create workload"
                          icon={<Plus />}
                          className="primary"
                          onClick={() => setSheet({ type: "workload" })}
                        />
                      )}
                      {enabled && page === "vms" && !moduleMissing && (
                        <IconButton
                          name="VM pools"
                          icon={<Layers3 />}
                          className="pool-open"
                          onClick={() => setSheet({ type: "pools" })}
                        />
                      )}
                      {enabled &&
                        page === "vms" &&
                        featureEnabled("disks") &&
                        !moduleMissing && (
                          <IconButton
                            name="Create VM"
                            icon={<Plus />}
                            className="primary vm-create-action"

                            disabled={!writable}
                            description={
                              writable
                                ? "Create a stopped virtual machine"
                                : allowed
                                  ? allowed.length
                                    ? "Choose a managed namespace to create a VM"
                                    : "Your account has read-only access."
                                  : "Enable server writes (-allow-writes) to create VMs"
                            }
                            onClick={() => setSheet({ type: "create" })}
                          />
                        )}
                      {enabled && page === "disks" && writable && (
                        <IconButton
                          name="Create blank disk"
                          icon={<Plus />}
                          onClick={() => setSheet({ type: "blank" })}
                        />
                      )}
                      {enabled && page === "disks" && writable && admin && (
                        <IconButton
                          name="Import image"
                          icon={<Download />}
                          onClick={() => setSheet({ type: "import" })}
                        />
                      )}
                      {enabled && page === "disks" && (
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
                    </div>{" "}
                  </div>
                )}
              {enabled &&
                allowed &&
                !allowed.length &&
                (page === "vms" || page === "disks") && (
                  <p className="write-scope">
                    Your account has read-only access.
                  </p>
                )}
              {enabled &&
                namespace &&
                !!allowed?.length &&
                !writable &&
                (page === "vms" || page === "disks") && (
                  <div className="write-scope">
                    Read-only in {namespace}.{" "}
                    <button
                      className="text"
                      onClick={() => setSheet({ type: "scope" })}
                    >
                      Switch namespace
                    </button>
                  </div>
                )}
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
              ) : enabled && page === "dns" ? (
                dnsEnabled ? (
                  <Suspense fallback={<p role="status">Loading DNS…</p>}>
                    <DNS
                      admin={session.data?.dnsAdmin === true}
                      key={JSON.stringify([
                        session.data?.mode,
                        session.data?.username,
                        namespace,
                      ])}
                      namespace={namespace}
                      revision={revision}
                      writable={writable}
                      vms={featureEnabled("vms")}
                    />
                  </Suspense>
                ) : (
                  <p role="status">
                    DNS administration requires cluster administrator access.
                    For read-only inventory, sign in with an enrolled namespace
                    role.
                  </p>
                )
              ) : enabled && observePage && !proxyViewer ? (
                (
                  page === "gitops" || page === "drift"
                    ? deliveryEnabled
                    : operationsEnabled
                ) ? (
                  <Suspense fallback={<p role="status">Loading workspace…</p>}>
                    {page === "gitops" ? (
                      <Delivery
                        canPropose={canPropose}
                        namespace={namespace}
                        revision={revision}
                        writable={
                          !!session.data?.fluxReconcile &&
                          admin &&
                          canWrite(session.data, networkScope)
                        }
                      />
                    ) : page === "drift" ? (
                      <Drift revision={revision} />
                    ) : page === "logs" ? (
                      <Logbook
                        namespace={namespace}
                        revision={revision}
                        writable={!!session.data?.writable}
                      />
                    ) : (
                      <ResourceHistory
                        namespace={namespace}
                        revision={revision}
                        writable={false}
                      />
                    )}
                  </Suspense>
                ) : (
                  <p role="status">
                    {cap.busy
                      ? "Checking access…"
                      : "This workspace requires the corresponding module in a full console session."}
                  </p>
                )
              ) : enabled && operationsPage ? (
                operationsEnabled ? (
                  <Suspense
                    fallback={<p role="status">Loading cluster operations…</p>}
                  >
                    {page === "custom-resources" ? (
                      <CustomResources key={sessionKey + ":" + namespace} namespace={namespace} revision={revision} />
                    ) : page === "clusters" ? (
                      <FleetWorkspace key={JSON.stringify([namespace, readScope])} namespace={namespace} revision={revision} sessionKey={sessionKey} />
                    ) : page === "stacks" ? (
                      <ApplicationLifecycle
                        key={sessionKey + ":" + namespace}
                        namespace={namespace}
                        revision={revision}
                        writable={admin && writable}
                        onDirty={(value) => { dirty.current = value; }}
                      />
                    ) : page === "deploy" ? (
                      <ImageDeployment key={sessionKey + route.navKey} dirty={dirty} namespace={namespace} allowed={allowed} admin={admin} writable={!!session.data?.writable} query={networkQuery} />
                    ) : page === "capacity" || page === "alerts" || page === "application-trace" ? (
                      <Intelligence
                        key={sessionKey + (page === "alerts" ? namespace : route.navKey)}
                        page={page}
                        namespace={namespace}
                        query={networkQuery}
                        revision={revision}
                      />
                    ) : page === "diagnostics" ? (
                      <OperationsDiagnostics
                        namespace={namespace}
                        revision={revision}
                        writable={admin && canWrite(session.data, networkScope)}
                        nodeActions={
                          session.data?.nodeMaintenance
                            ? (node, refresh) => (
                                <NodeMaintenance
                                  key={node.uid}
                                  node={node}
                                  refresh={refresh}
                                />
                              )
                            : undefined
                        }
                      />
                    ) : page === "limits" ? (
                      <Limits
                        chooseNamespace={() => setSheet({ type: "scope" })}
                        namespace={namespace}
                        revision={revision}
                        writable={admin && canWrite(session.data, networkScope)}
                      />
                    ) : (
                      <Rollouts
                        namespace={namespace}
                        revision={revision}
                        writable={admin && canWrite(session.data, networkScope)}
                      />
                    )}
                  </Suspense>
                ) : (
                  <p role="status">
                    {cap.busy
                      ? "Checking access…"
                      : "Enable Workloads in a full console session to use cluster operations."}
                  </p>
                )
              ) : enabled && storagePage ? (
                storageEnabled ? (
                  <Suspense fallback={<p role="status">Loading storage…</p>}>
                    {page === "storage" ? (
                      <Storage
                        namespace={namespace}
                        revision={revision}
                        writable={admin && canWrite(session.data, networkScope)}
                        clusterWritable={!!session.data?.storageClusterAdmin}
                      />
                    ) : page === "snapshots" ? (
                      <Snapshots
                        namespace={namespace}
                        revision={revision}
                        writable={admin && canWrite(session.data, networkScope)}
                      />
                    ) : (
                      <Longhorn key={sessionKey} namespace={namespace} revision={revision} viewScope={sessionKey} />
                    )}
                  </Suspense>
                ) : (
                  <p role="status">
                    {cap.busy
                      ? "Checking access…"
                      : "Enable Workloads or Disks in a full console session to use storage management."}
                  </p>
                )
              ) : enabled &&
                (page === "ingresses" || page === "load-balancers") &&
                !routingEnabled ? (
                <p role="status">
                  {cap.busy
                    ? "Checking access…"
                    : "Enable Workloads or Virtual machines in a full console session to use networking."}
                </p>
              ) : enabled &&
                (page === "ingresses" ||
                  (certificateWorkspace && known.has("certificates"))) ? (
                <Suspense fallback={<p role="status">Loading workspace…</p>}>
                  {page === "ingresses" ? (
                    <Ingresses
                      operationsEnabled={operationsEnabled}
                      key={namespace + "/" + networkScope + "/" + detail}
                      namespace={namespace}
                      revision={revision}
                      writable={admin && canWrite(session.data, networkScope)}
                    />
                  ) : (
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
                  )}
                </Suspense>
              ) : page === "virtual-networks" &&
                enabled &&
                featureEnabled("vms") &&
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
              ) : page === "load-balancers" && enabled ? (
                <LoadBalancers
                  key={
                    namespace + "/" + lbLocation().name + "/" + lbLocation().ns
                  }
                  namespace={namespace}
                  revision={revision}
                  ingressesEnabled={routingEnabled}
                  workloadsEnabled={known.has("workloads")}
                  writable={
                    admin &&
                    canWrite(session.data, lbLocation().ns || namespace)
                  }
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
                        guestsEnabled={featureEnabled("vms")}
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
                      featureEnabled={featureEnabled}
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
                          disks={featureEnabled("disks")}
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
      <WorkspaceBoundary key={sheet?.type} fallback={
        <Drawer title="Panel unavailable" onClose={() => setSheet(null)}>
          <p role="alert">Close this panel to keep working or reload to try again.</p>
          <button onClick={() => location.reload()}>Reload</button>
        </Drawer>
      }>
      {enabled && !moduleMissing && sheet?.type === "pools" && (
        <PoolsDrawer
          nodes={s.nodes}
          session={session.data}
          namespace={namespace}
          choices={s.vms.map((v) => v.namespace)}
          close={() => setSheet(null)}
          refresh={refreshInventory}
        />
      )}
      {enabled && !moduleMissing && sheet?.type === "access" && (
        <ModuleAccess
          managed={page === "workloads" ? allowed : undefined}
          key={moduleID + "/" + namespace}
          module={moduleID}
          namespace={namespace}
          close={() => setSheet(null)}
        />
      )}
      {enabled &&
        page === "workloads" &&
        writable &&
        admin &&
        sheet?.type === "workload" && (
          <CreateWorkload
            namespace={namespace}
            allowed={allowed}
            close={() => setSheet(null)}
            done={workloadDone}
          />
        )}
      {enabled && operationsEnabled && page === "workloads" && namespace && writable && admin &&
        sheet?.type === "archivedDeployments" && (
          <ArchivedDeployments key={namespace} namespace={namespace} close={() => setSheet(null)} />
        )}
      {sheet?.type === "scope" && (
        <NamespaceScope
          current={context}
          allowed={allowed}
          observed={[...s.vms, ...s.disks].map((v) => v.namespace)}
          discover={!!session.data?.writable && admin && known.has("workloads")}
          clusterAdmin={!!session.data?.allNamespaceAdmin}
          close={() => setSheet(null)}
          choose={(ns) => {
            if (page === "namespaces") {
              setSheet(null);
              location.hash = pageURL(page, ns);
            } else if (page === "marketplace") {
              setSheet(null);
              location.hash = marketURL({ namespace: ns, release: "", releaseUID: "" });
            } else if (group) {
              setSheet(null);
              location.hash = groupURL(ns, group, tab);
            } else if (page === "certificates") {
              setSheet(null);
              const query = new URLSearchParams(
                certificateBack().split("?")[1],
              );
              for (const key of ["page", "requests-page", "focusCertificate"])
                query.delete(key);
              if (ns) query.set("namespace", ns);
              else query.delete("namespace");
              location.hash = certificateURL(query);
            } else if (page === "rollouts") {
              setSheet(null);
              const query = new URLSearchParams(location.hash.split("?")[1]);
              for (const key of ["page", "scope", "kind", "workload", "tab", "uid"])
                query.delete(key);
              if (ns) query.set("namespace", ns);
              else query.delete("namespace");
              location.hash = "/rollouts" + (query.size ? "?" + query : "");
            } else if (page === "dns") {
              setSheet(null);
              location.hash = dnsLink({ namespace: ns, page: "" });
            } else if (page === "limits" && ns) {
              setSheet(null);
              location.hash = operationsLink("limits", ns, { scope: ns });
            } else go(page, ns);
          }}
        />
      )}
      {enabled &&
        writable &&
        featureEnabled("vms") &&
        featureEnabled("disks") &&
        sheet?.type === "create" &&
        (!sourceDisk || canWrite(session.data, sourceDisk.namespace)) && (
          <CreateVM
            dedicatedArm64={session.data?.dedicatedArm64}
            showKeys={showGuestAdministration}
            key={JSON.stringify(allowed)}
            allowed={allowed}
            namespace={sourceDisk?.namespace ?? namespace}
            sourceDisk={sourceDisk}
            used={
              new Set(
                s.vms.flatMap((v) =>
                  (v.diskNames ?? []).map((d) => v.namespace + "/" + d),
                ),
              )
            }
            disks={inv.error ? [] : s.disks}
            nodes={s.nodes}
            onClose={() => setSheet(null)}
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
        )}
      {enabled &&
        writable &&
        admin &&
        featureEnabled("disks") &&
        sheet?.type === "import" && (
          <ImportDrawer
            key={JSON.stringify(allowed)}
            namespace={namespace}
            allowed={allowed}
            onClose={() => setSheet(null)}
            done={diskDone}
          />
        )}
      {enabled &&
        writable &&
        featureEnabled("disks") &&
        sheet?.type === "blank" && (
          <BlankDiskDrawer
            key={JSON.stringify(allowed)}
            allowed={allowed}
            namespace={namespace}
            onClose={() => setSheet(null)}
            onDone={(d) =>
              diskDone("DataVolume requested. Check its phase before use.", d)
            }
          />
        )}
      {enabled &&
        canUpload &&
        sheet?.type === "upload" &&
        (!sheet.resume || canWrite(session.data, sheet.resume.namespace)) && (
          <UploadDrawer
            nodes={s.nodes}
            key={JSON.stringify(allowed)}
            allowed={allowed}
            namespace={namespace}
            resume={sheet.resume}
            onClose={() => {
              setSheet(null);
              refreshInventory();
            }}
            onDone={(d, ready) =>
              diskDone(ready ? d.name + " is ready." : "", d)
            }
          />
        )}
      {enabled &&
        writable &&
        sheet?.type === "attach" &&
        canWrite(session.data, sheet.disk.namespace) && (
          <AttachDrawer
            disk={sheet.disk}
            vms={s.vms}
            onClose={() => setSheet(null)}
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
        )}
      </WorkspaceBoundary>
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
          background={enabled && featureEnabled("vms") && session.data?.backgroundPower}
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
