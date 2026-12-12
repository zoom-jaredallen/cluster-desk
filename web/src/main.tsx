import { VirtualNetworks } from "./virtual-networks";
import { ProfileProvider } from "./desk-profile";
import { Settings as SettingsIcon } from "lucide-react";
import { VMPanels } from "./vm-panels";
import { VMWorkspace, VMCrumbs } from "./vm-workspace";
import { VMTasks } from "./vm-tasks";
import { guestURL } from "./vm-route";
import { certificateBack, certificateURL } from "./certificate-navigation";
import { dnsLink } from "./dns-navigation";
import { diagnosticBack } from "./diagnostics-navigation";
import { LoadBalancers, lbLocation, lbBack } from "./load-balancers";
import { routeFor, groupURL, libraryURL } from "./group-route";
import { SecurityGroups } from "./security-groups";
import { KeyLibrary } from "./ssh-keys";
import { NamespaceDiscovery } from "./access";
import { NamespaceScope } from "./namespace-scope";
import { Namespaces } from "./namespaces";
import { Platform, sections, guidance } from "./platform";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { ModuleAccess } from "./module-access";
import { createRoot } from "react-dom/client";
import {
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
  ArrowUpRight,
  LockKeyhole,
  X,
} from "lucide-react";
import {
  HeaderTarget,
  Badge,
  Drawer,
  Pair,
  Status,
  Warnings,
} from "./components";
import { Marketplace } from "./marketplace";
import { useHistory } from "./history-view";
import { snapshotDirectoryLink } from "./storage-navigation";
import { displayCapacity, totalOrUnknown } from "./model";
import { BlankDiskDrawer, BlankDiskInfo, canAttachDisk } from "./disk-actions";
import { ImportDrawer, ManageDisk } from "./disk-management";
import { Dashboard } from "./dashboard";
import { Catalog } from "./catalog";
import { lookupSelection } from "./catalog";
import type { Selection } from "./catalog";
import { BindUpload } from "./placement";
import { CreateVM } from "./create-vm";
import { PoolsDrawer } from "./pools";
import { AttachDrawer, UploadDrawer } from "./actions";
import type { KnownDisk } from "./actions";
import { useInventoryEvents } from "./use-inventory-events";
import { useData } from "./use-data";
import { SignIn, SignInBar, Handover } from "./sign-in";
import type { SignInNotice } from "./sign-in";
import type { TemporaryPassword } from "./api/generated";
import { pages, namespaced, fmt } from "./model";
import type { Snapshot, Page, Disk, ModuleList } from "./model";
import { CreateWorkload, WorkloadActions } from "./workloads";
import { PodLogs } from "./pod-logs";
import "./style.css";
import type {
  Capabilities,
  Identity as Session,
  ActivityReport,
} from "./api/generated";
import { Activity } from "./activity";
import { canWrite, canAdminister } from "./access";
import "./administration.css";
import "./resource-table.css";
import {DeskNavigation,Library,Pin,SearchButton} from "./desk-navigation";
import {groups,type Hit} from "./navigation";
import {pageURL} from "./resource-route";
import {ToolButton} from "./vm-tool-button";
import {Ellipsis} from "lucide-react";
import {clearTab} from "./tab-memory";
import {preferenceKey,setPreferenceScope} from "./preference-key";
import {Appearance} from "./appearance";
import {Boxes as ClusterIcon} from "lucide-react";
const Certificates = lazy(() =>
  import("./certificates").then((m) => ({ default: m.Certificates })),
);
const DNS = lazy(() => import("./dns"));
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
function operationsLink(
  page: Page,
  namespace: string,
  target: Record<string, string>,
) {
  return (
    "#/" +
    page +
    "?" +
    new URLSearchParams({ ...(namespace ? { namespace } : {}), ...target })
  );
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
const Longhorn = lazy(() =>
  import("./longhorn").then((m) => ({ default: m.Longhorn })),
);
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
const empty: Snapshot = { vms: [], nodes: [], disks: [], warnings: [] };
const DeskSettings = lazy(() => import("./desk-settings"));
const descriptions: Partial<Record<Page, string>> = {
  settings: "Personal preferences and application storage",
  dashboard: "Cluster capacity and resource inventory",
  activity:
    "Requests in local time. For accepted requests, check the resource for the final outcome.",
  vms: "Guest configuration and host placement",
  disks: "CDI DataVolumes and attached virtual machines",
  nodes: "Host architecture, capacity and utilization",
  certificates: "Issuance, renewal and trust across the cluster",
  workloads: "Pods, controllers and scheduled jobs",
  gitops: "Trace Flux sources, revisions and release health",
  drift:
    "Check Flux ownership and compare desired settings with live resources",
  logs: "Search container output and inspect recent failures",
  monitoring: "Explore resource usage over time",
  marketplace: "Controller packages and signed resource viewers",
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
  longhorn: "Inspect volume health, replica placement and I/O history",
  dns: "Manage requested names and check resolver answers",
  ingresses: "Route HTTP and HTTPS traffic to Services",
  "security-groups":
    "Shared traffic rules across namespaces. Review and apply changes in Rollout.",
  ...guidance,
};
type NavItem = { page: Page; icon: typeof Boxes };
type Sheet =
  | { type: "item"; value: Selection }
  | { type: "workload" }
  | { type: "access" }
  | { type: "scope" }
  | { type: "pools" }
  | { type: "create"; source?: Disk }
  | { type: "blank" }
  | { type: "import" }
  | { type: "upload"; resume?: KnownDisk }
  | { type: "attach"; disk: Disk };
function App() {
  const intent=useRef<{hash:string;sheet:Sheet}|null>(null);
  const [route, setRoute] = useState(() => ({
      ...routeFor(location.hash),
      navKey: location.hash,
    })),
    [revision, setRev] = useState(0),
    [sheet, setSheet] = useState<Sheet | null>(null),
    [menu, setMenu] = useState(false);
  const [notice, setNotice] = useState(""),
    [focusedDisk, setFocusedDisk] = useState<KnownDisk | null>(null);
  const [headerTarget, setHeaderTarget] = useState<HTMLDivElement | null>(null);
  const top = useRef<HTMLHeadingElement>(null);
  const openNav = useRef<HTMLButtonElement>(null),
    closeNav = useRef<HTMLButtonElement>(null);
  const { page, namespace, group, tab } = route;
  const [isTemplate, setTemplate] = useState(false);
  const [groupTitle, setGroupTitle] = useState("");
  const dirty = useRef<boolean | "saved" | "busy">(false);
  const networkQuery = new URLSearchParams(location.hash.split("?")[1]);
  const networkScope = networkQuery.get("scope") || namespace;
  const operationsPage =
    page === "diagnostics" || page === "limits" || page === "rollouts";
  const operationsDetail =
    page === "diagnostics"
      ? networkQuery.get("node") || networkQuery.get("pod")
      : page === "rollouts"
        ? networkQuery.get("workload")
        : networkQuery.get("policy") || networkQuery.get("scope");
  const storagePage =
    page === "storage" || page === "snapshots" || page === "longhorn";
  const storageDetail =
    page === "storage"
      ? networkQuery.get("claim") ||
        networkQuery.get("volume") ||
        networkQuery.get("class")
      : page === "snapshots"
        ? networkQuery.get("snapshot")
        : networkQuery.get("volume");
  const observePage =
    page === "logs" ||
    page === "monitoring" ||
    page === "drift" ||
    page === "gitops";
  const detail =
    page === "vms"
      ? networkQuery.get("vm") || ""
      : observePage
        ? networkQuery.get("name") ||
          networkQuery.get("pod") ||
          networkQuery.get("node") ||
          networkQuery.get("scope") ||
          ""
        : operationsPage
          ? operationsDetail || ""
          : storagePage
            ? storageDetail || ""
            : page === "ingresses"
              ? networkQuery.get("ingress") || ""
              : page === "certificates"
                ? networkQuery.get("certificate") ||
                  networkQuery.get("request") ||
                  networkQuery.get("issuer") ||
                  (networkQuery.get("create") === "advanced"
                    ? "Request certificate"
                    : networkQuery.get("create") === "csr"
                      ? "Submit signing request"
                      : "")
                : page === "load-balancers"
                  ? lbLocation().name
                  : group
                    ? groupTitle || (group === "new" ? "Create group" : "Group")
                    : page === "namespaces"
                      ? namespace
                      : page === "dns"
                        ? networkQuery.get("record") || ""
                        : "";
  useEffect(() => {
    const change = (event: HashChangeEvent) => {
      const previous = new URL(event.oldURL).hash;
      const old = routeFor(previous),
        next = routeFor(location.hash);
      if (old.group !== next.group || old.namespace !== next.namespace) {
        if (
          dirty.current === "busy" ||
          (dirty.current === true &&
            !window.confirm("Discard unsaved security group changes?"))
        ) {
          window.history.replaceState(window.history.state, "", previous);
          return;
        }
        dirty.current = false;
        setGroupTitle("");
        setTemplate(false);
      }
      setRoute({ ...next, navKey: location.hash });
      setSheet(intent.current?.hash===location.hash?intent.current.sheet:null);
      intent.current=null;
      setMenu(false);
      setNotice("");
      setFocusedDisk(null);
    };
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  useEffect(() => {
    document.title =
      (detail ? detail + " · " : "") +
      (pages[page] ?? page.slice(7)) +
      " · Cluster Desk";
  }, [page, detail]);
  useEffect(() => {
    if (!menu) return;
    const narrow = window.matchMedia("(max-width: 760px)");
    const dismiss = () => setMenu(false);
    const close = (e: KeyboardEvent) => {
      if (e.key === "Escape") dismiss();
    };
    closeNav.current?.focus();
    narrow.addEventListener("change", dismiss);
    window.addEventListener("keydown", close);
    return () => {
      narrow.removeEventListener("change", dismiss);
      window.removeEventListener("keydown", close);
      if (narrow.matches) openNav.current?.focus();
    };
  }, [menu]);
  const [sessionRevision, checkSession] = useState(0);
  useEffect(() => {
    const check = () => checkSession((v) => v + 1);
    const interval = window.setInterval(check, 60_000);
    window.addEventListener("focus", check);
    window.addEventListener("clusterdesk-session-expired", check);
    return () => {
      window.clearInterval(interval);
      window.removeEventListener("focus", check);
      window.removeEventListener("clusterdesk-session-expired", check);
    };
  }, []);
  const session = useData<Session>(
    "/api/v1/session",
    revision + sessionRevision,
  );
  // Built-in accounts sign in inside the shell. Remember how a session ended.
  const [ended, setEnded] = useState<SignInNotice>(() =>
    sessionStorage.getItem("cd-signed-out") ? "signedout" : null,
  );
  const [handover, setHandover] = useState<TemporaryPassword[]>([]);
  const [arrive, setArrive] = useState(false);
  const signedIn = useRef(false);
  useEffect(() => {
    const now = session.data?.authenticated;
    if (now === true) {
      sessionStorage.removeItem("cd-signed-out");
      signedIn.current = true;
    } else if (now === false && signedIn.current) {
      signedIn.current = false;
      if (session.data?.authMethod === "password") setEnded("expired");
    }
  }, [session.data?.authenticated]);
  const enabled =
    !!session.data &&
    session.data.authenticated !== false &&
    handover.length === 0;
  useEffect(() => {
    if (!arrive || !enabled) return;
    const t = window.setTimeout(() => setArrive(false), 1000);
    return () => window.clearTimeout(t);
  }, [arrive, enabled]);
  useEffect(() => {
    if (!enabled) {
      setSheet(null);
      setNotice("");
      setFocusedDisk(null);
    }
  }, [enabled]);
  const cap = useData<Capabilities>(
    enabled ? "/api/v1/capabilities" : "",
    revision,
  );
  const platform = Object.hasOwn(sections, page)
    ? (page as keyof typeof sections)
    : undefined;
  const store = page === "marketplace";
  const activityPage = page === "activity";
  const activity = useData<ActivityReport>(
    enabled && activityPage ? "/api/v1/activity" : "",
    revision + sessionRevision,
  );
  const moduleID = page.startsWith("module/") ? page.slice(7) : page;
  const optional =
    page === "workloads" ||
    page === "certificates" ||
    page === "gitops" ||
    page.startsWith("module/");
  const known = new Set(cap.data?.modules ?? []);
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
  const pageName = pages[page] ?? moduleID;
  const manageApps =
    known.has("workloads") &&
    session.data?.writable &&
    canAdminister(session.data);
  const cluster: NavItem[] = [{ page: "dashboard", icon: LayoutDashboard }];
  if (manageApps) cluster.push({ page: "namespaces", icon: FolderTree });
  cluster.push(
    { page: "nodes", icon: Server },
    ...(operationsEnabled
      ? [
          { page: "monitoring" as const, icon: ChartLine },
          { page: "logs" as const, icon: FileSearch },
          { page: "diagnostics" as const, icon: Pulse },
          { page: "limits" as const, icon: Gauge },
        ]
      : []),
    { page: "activity", icon: History },
    ...(session.data?.preferences
      ? [{ page: "settings" as const, icon: SettingsIcon }]
      : []),
  );
  const guests: NavItem[] = [];
  if (featureEnabled("vms")) guests.push({ page: "vms", icon: Monitor });
  if (featureEnabled("disks")) guests.push({ page: "disks", icon: HardDrive });
  if (showGuestAdministration)
    guests.push({ page: "ssh-keys", icon: KeyRound });
  const apps: NavItem[] = [];
  if (known.has("workloads")) apps.push({ page: "workloads", icon: Boxes });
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
      ...(featureEnabled("vms") && !proxyViewer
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
  const navigation=groups(Object.values(available).flat(),enabled);
  const context=page==="namespaces"&&!namespace?networkQuery.get("context")||"":namespace;
  const personal=page==="favourites"||page==="recent";
  const watchRevision = useInventoryEvents(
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
      !personal && page !== "settings" &&
      !activityPage
      ? "/api/v1/events" + namespaced(namespace)
      : "",
  );
  const inv = useData<Snapshot>(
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
      !personal && page !== "settings" &&
      !activityPage
      ? "/api/v1/inventory" + namespaced(namespace)
      : "",
    revision + watchRevision,
  );
  const mod = useData<ModuleList>(
    enabled &&
      optional &&
      (!observePage || proxyViewer) &&
      !certificateWorkspace &&
      known.has(moduleID)
      ? "/api/v1/modules/" +
          encodeURIComponent(moduleID) +
          namespaced(namespace)
      : "",
    revision,
  );
  useEffect(() => {
    if (!enabled || page !== "workloads" || sheet) return;
    const timer = window.setInterval(() => {
      if (!document.hidden) setRev((v) => v + 1);
    }, 15000);
    return () => window.clearInterval(timer);
  }, [enabled, page, sheet]);
  const result = activityPage ? activity : optional ? mod : inv,
    s = inv.data || empty;
  const history = useHistory(
    enabled && inv.data && !inv.error ? "inventory/" + namespace : "",
    inv.sampled?.getTime() ?? NaN,
    [
      totalOrUnknown(s.nodes.map((n) => n.cpuUsedCores)),
      totalOrUnknown(s.nodes.map((n) => n.memoryUsedGiB)),
      s.boundStorage?.length
        ? totalOrUnknown(s.boundStorage.map((row) => row.requestedGiB))
        : s.boundStorage
          ? 0
          : null,
    ],
  );
  useEffect(() => {
    if (!focusedDisk || !inv.data) return;
    const d = inv.data.disks.find(
      (x) =>
        x.namespace === focusedDisk.namespace &&
        x.name === focusedDisk.name &&
        (!focusedDisk.uid || focusedDisk.uid === x.uid),
    );
    if (d) {
      setFocusedDisk(null);
      setSheet({ type: "item", value: { type: "disks", item: d } });
    }
  }, [focusedDisk, inv.data]);
  const go = (p: Page, ns = namespace) => {
    setMenu(false);
    setSheet(null);
    location.hash = "/" + p + namespaced(ns);
  };
  const pick = (s: Selection) => {
    if (s.type === "vms") {
      setSheet(null);
      location.hash = guestURL(s.item);
      return;
    }
    setSheet({ type: "item", value: s });
  };
  const allowed = session.data?.writeNamespaces;
  const admin = canAdminister(session.data);
  const writable = canWrite(session.data, namespace) && !moduleMissing,
    canUpload =
      writable &&
      featureEnabled("disks") &&
      session.data?.uploadConfigured === true;
  const workloadDone = (message: string) => {
    setSheet(null);
    setNotice(message);
    setRev((v) => v + 1);
  };
  const references = (disk: Disk) =>
    s.vms.filter(
      (v) => v.namespace === disk.namespace && v.diskNames?.includes(disk.name),
    );
  const sourceDisk = sheet?.type === "create" ? sheet.source : undefined;
  const resource = (selected: Selection) => {
    const e = lookupSelection(selected, s, mod.data?.items || []);
    if (!e || !enabled || result.error)
      return (
        <Drawer title="Resource unavailable" onClose={() => setSheet(null)}>
          <p>The resource is no longer visible in this scope.</p>
        </Drawer>
      );
    const d = e.item;
    const users = e.type === "disks" ? references(e.item) : [];
    const bootable =
      e.type === "disks" &&
      e.item.phase === "Succeeded" &&
      !e.item.blank &&
      e.item.format !== "ISO";
    const bootReason =
      e.type === "disks" && !e.item.uid
        ? "Refresh to retrieve the disk identity."
        : users.length
          ? "Another VM references this disk. Use an independent copy for a new VM."
          : "";
    const writable =
      "namespace" in d && canWrite(session.data, d.namespace) && !moduleMissing;
    return (
      <Drawer
        title={d.name}
        onClose={() => setSheet(null)}
        footer={
          e.type === "disks" &&
          writable &&
          featureEnabled("vms") &&
          canAttachDisk(e.item) ? (
            <>
              <button
                className={bootable && !bootReason ? undefined : "primary"}
                disabled={!e.item.uid}
                title={
                  e.item.uid
                    ? undefined
                    : "Disk identity unavailable. Refresh before attaching."
                }
                onClick={() => setSheet({ type: "attach", disk: e.item })}
              >
                Attach to VM
              </button>
              {bootable && (
                <button
                  className="primary"
                  disabled={!!bootReason}
                  title={
                    bootReason ||
                    "Use this disk as the boot volume for a stopped VM"
                  }
                  onClick={() => setSheet({ type: "create", source: e.item })}
                >
                  <Plus size={16} aria-hidden="true" />
                  Create VM from disk
                </button>
              )}
            </>
          ) : e.type === "disks" &&
            writable &&
            canUpload &&
            e.item.phase === "UploadReady" ? (
            <button
              className="primary"
              onClick={() => setSheet({ type: "upload", resume: e.item })}
            >
              Upload file
            </button>
          ) : undefined
        }
      >
        {"namespace" in d && <Pair name="Namespace">{d.namespace}</Pair>}
        {"namespace" in d && session.data?.writable && !writable && (
          <p className="hint">
            Read-only in {d.namespace}. Choose a managed namespace to make
            changes.
          </p>
        )}
        {e.type === "vms" ? (
          <a href={guestURL(e.item)}>Open virtual machine</a>
        ) : e.type === "disks" ? (
          <>
            <BlankDiskInfo disk={e.item} />
            <Pair name="Phase">
              <Status value={e.item.phase} />
            </Pair>
            {e.item.imageSource && (
              <Pair name="Source">{e.item.imageSource}</Pair>
            )}
            {e.item.transferProgress && e.item.phase !== "Succeeded" && (
              <Pair name="Transfer progress">{e.item.transferProgress}</Pair>
            )}
            <Pair name="Original request">
              {e.item.capacity
                ? displayCapacity(e.item.capacity)
                : "Unavailable"}
            </Pair>
            <Pair name="Storage class">
              {e.item.storageClass || "Default / unspecified"}
            </Pair>
            {e.item.format && <Pair name="Image format">{e.item.format}</Pair>}
            {e.item.claimRequest && (
              <Pair name="PVC request">
                {storageEnabled ? (
                  <a
                    href={
                      "#/storage?" +
                      new URLSearchParams({
                        ...(namespace ? { namespace } : {}),
                        scope: e.item.namespace,
                        claim: e.item.name,
                      })
                    }
                  >
                    {displayCapacity(e.item.claimRequest)} · View claim
                  </a>
                ) : (
                  displayCapacity(e.item.claimRequest)
                )}
              </Pair>
            )}
            {writable && (
              <BindUpload
                key={"bind/" + e.item.uid}
                disk={e.item}
                nodes={s.nodes}
                refresh={() => setRev((v) => v + 1)}
              />
            )}
            <ManageDisk
              key={"manage/" + e.item.uid + "/" + e.item.phase}
              disk={e.item}
              writable={writable}
              inventoryRevision={revision}
              admin={admin}
              done={(msg, disk) => {
                setSheet(null);
                setNotice(msg);
                setRev((v) => v + 1);
                if (disk) setFocusedDisk(disk);
              }}
            />
            <h3>Referencing VMs</h3>
            {bootable && writable && featureEnabled("vms") && bootReason && (
              <p className="hint">{bootReason}</p>
            )}
            {users.length ? (
              users.map((v) => (
                <button
                  className="jump"
                  key={v.name}
                  onClick={() => pick({ type: "vms", item: v })}
                >
                  {v.name}
                  <ArrowUpRight size={15} />
                </button>
              ))
            ) : (
              <p className="hint">No visible VM references this disk.</p>
            )}
          </>
        ) : e.type === "nodes" ? (
          <>
            <Pair name="Architecture">
              <Badge value={e.item.arch} />
            </Pair>
            <Pair name="CPU capacity">{fmt(e.item.cpuCores)}</Pair>
            <Pair name="Memory capacity (GiB)">{fmt(e.item.memoryGiB)}</Pair>
            <Pair name="CPU usage (cores)">{fmt(e.item.cpuUsedCores)}</Pair>
            <Pair name="Memory usage (GiB)">{fmt(e.item.memoryUsedGiB)}</Pair>
            {operationsEnabled && (
              <a
                className="ns-jump"
                href={operationsLink("diagnostics", namespace, {
                  node: e.item.name,
                  view: "nodes",
                })}
              >
                Scheduling and maintenance
              </a>
            )}
            {operationsEnabled && (
              <a
                className="ns-jump"
                href={operationsLink("monitoring", namespace, {
                  node: e.item.name,
                })}
              >
                Node resource history
              </a>
            )}
            <h3>Visible VMs on this host</h3>
            {s.vms.some((v) => v.node === e.item.name) &&
              e.item.arch &&
              !s.nodes.some(
                (n) => n.name !== e.item.name && n.arch === e.item.arch,
              ) && (
                <p className="hint">
                  No second {e.item.arch.toUpperCase()} host is visible. Review
                  the guests below before maintenance. Moving them may require
                  downtime.
                </p>
              )}
            {s.vms.some((v) => v.node === e.item.name) ? (
              s.vms
                .filter((v) => v.node === e.item.name)
                .map((v) => (
                  <button
                    className="jump"
                    key={v.namespace + "/" + v.name}
                    onClick={() => pick({ type: "vms", item: v })}
                  >
                    <span>
                      {v.name}
                      <small>{v.namespace}</small>
                    </span>
                    <ArrowUpRight size={14} />
                  </button>
                ))
            ) : (
              <p className="hint">No visible VMs in this scope.</p>
            )}
          </>
        ) : (
          <>
            <Pair name="Kind">{e.item.kind}</Pair>
            {page === "workloads" &&
              operationsEnabled &&
              ["Deployment", "StatefulSet", "DaemonSet"].includes(
                e.item.kind,
              ) && (
                <a
                  className="ns-jump"
                  href={operationsLink("rollouts", namespace, {
                    scope: e.item.namespace,
                    kind: e.item.kind,
                    workload: e.item.name,
                    ...(e.item.uid ? { uid: e.item.uid } : {}),
                  })}
                >
                  Rollout and recovery
                </a>
              )}
            {page === "workloads" &&
              operationsEnabled &&
              e.item.kind === "Pod" &&
              (["logs", "monitoring"] as const).map((destination) => (
                <a
                  className="ns-jump"
                  key={destination}
                  href={operationsLink(destination, namespace, {
                    scope: e.item.namespace,
                    pod: e.item.name,
                    ...(e.item.uid ? { uid: e.item.uid } : {}),
                  })}
                >
                  {destination === "logs"
                    ? "Search pod logs"
                    : "Pod resource history"}
                </a>
              ))}
            {page === "workloads" &&
              operationsEnabled &&
              e.item.kind === "Pod" && (
                <a
                  className="ns-jump"
                  href={operationsLink("diagnostics", namespace, {
                    view: "pods",
                    scope: e.item.namespace,
                    pod: e.item.name,
                    ...(e.item.uid ? { uid: e.item.uid } : {}),
                  })}
                >
                  Scheduling diagnostics
                </a>
              )}
            {page === "workloads" &&
              routingEnabled &&
              admin &&
              writable &&
              ["Deployment", "StatefulSet"].includes(e.item.kind) && (
                <a
                  className="ns-jump"
                  href={
                    "#/load-balancers?" +
                    new URLSearchParams({
                      namespace: e.item.namespace,
                      create: "1",
                      target: e.item.kind + "/" + e.item.name,
                    })
                  }
                >
                  <Network size={16} />
                  Publish service
                </a>
              )}
            {page === "workloads" && admin && writable && (
              <WorkloadActions
                local={session.data?.mode === "local"}
                key={e.item.uid}
                item={e.item}
                done={workloadDone}
              />
            )}
            {page === "workloads" &&
              e.item.kind === "Pod" &&
              (!allowed || (admin && writable)) && (
                <PodLogs
                  key={e.item.namespace + "/" + e.item.name}
                  namespace={e.item.namespace}
                  name={e.item.name}
                  containers={e.item.fields?.Containers ?? ""}
                />
              )}
            <Pair name="Status">
              <Status value={e.item.status} />
            </Pair>
            {e.item.fields && Object.keys(e.item.fields).length ? (
              Object.entries(e.item.fields).map(([label, value]) => (
                <Pair key={label} name={label}>
                  {value || "—"}
                </Pair>
              ))
            ) : (
              <p className="hint">{e.item.detail}</p>
            )}
          </>
        )}
      </Drawer>
    );
  };
  const login = session.data?.authenticated === false,
    passwordLogin =
      session.data?.authMethod === "password" && (login || handover.length > 0),
    error = session.error || (optional ? cap.error : undefined) || result.error;
  const loading =
    (session.busy && !session.data) ||
    (enabled &&
      ((optional && cap.busy && !cap.data) || (result.busy && !result.data)));
  const clusterName=session.data?.clusterName||location.hostname;
  const actor=enabled?JSON.stringify([session.data?.mode,session.data?.profileID,session.data?.username]):"";
  const sessionKey=JSON.stringify([clusterName,actor]);
  setPreferenceScope(clusterName,actor,session.data?.mode!=="local");

  const [fullPath,expandPath]=useState(false);
  useEffect(()=>expandPath(false),[route.navKey]);
  const previous=useRef("");
  useEffect(()=>{
    if(!session.data){if(session.status===401||session.status===403)clearTab();return;}
    try{
      const key="clusterdesk.ui.active";
      if(sessionStorage.getItem(key)!==sessionKey){clearTab();sessionStorage.setItem(key,sessionKey)}
    }catch{}
    if(previous.current&&previous.current!==sessionKey){
      clearTab();
      location.reload();
      return;
    }
    previous.current=sessionKey;
    if(!enabled){clearTab();return}
    try{
      const key=preferenceKey("namespace");
      const saved=sessionStorage.getItem(key);
      if(!location.hash&&saved&&/^[a-z0-9-]{1,63}$/.test(saved)){
        location.replace(pageURL("dashboard",saved));return;
      }
      sessionStorage.setItem(key,context);
    }catch{}
  },[sessionKey,context,enabled,!!session.data,session.status]);
  const [compactNav, collapseNav] = useState(()=>{try{return localStorage.getItem("clusterdesk.collapsed")==="1"}catch{return false}});
  const actions:Hit[]=[];
  function action(name:string,target:Page,sheet:Sheet){
    const hash=pageURL(target,context);
    actions.push({name,page:target,meta:"Open form · "+(context||"All namespaces"),url:hash+"#"+sheet.type,run:()=>{
      if(location.hash===hash)setSheet(sheet);
      else {intent.current={hash,sheet};location.hash=hash;}
    }});
  }
  if(canWrite(session.data,context)){
    if(featureEnabled("vms")&&featureEnabled("disks"))action("Create VM","vms",{type:"create"});
    if(featureEnabled("disks")){
      action("Create blank disk","disks",{type:"blank"});
      if(session.data?.uploadConfigured)action("Upload image","disks",{type:"upload"});
    }
    if(manageApps)action("Create workload","workloads",{type:"workload"});
  }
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
          <svg width="28" height="32" viewBox="0 0 28 32" aria-hidden="true">
            <path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z" />
            <path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z" />
            <path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z" />
          </svg>
          Cluster Desk
          <button
            ref={closeNav}
            className="menu-close"
            aria-label="Close navigation"
            onClick={() => setMenu(false)}
          >
            <X />
          </button>
        </div>
        {enabled&&<div className="desk-cluster" title={clusterName}><ClusterIcon size={20}/><span><small>Cluster</small>{clusterName}</span></div>}
        <nav aria-label="Main navigation">
          {!passwordLogin && Object.entries(navigation).map(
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
                      href={pageURL(p,context)}
                      aria-current={page === p ? "page" : undefined}
                      onClick={() => setMenu(false)}
                    >
                      <Icon />
                      {pages[p] ?? p.slice(7)}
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
                  clearTab();location.reload();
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
          <SignInBar />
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
          <ToolButton styleName="compact-toggle" name={compactNav?"Expand main navigation":"Collapse main navigation"} description="Switch between labelled sections and the icon rail." icon={<PanelLeft size={18}/>} pressed={compactNav}
            run={()=>{collapseNav(!compactNav);try{localStorage.setItem("clusterdesk.collapsed",compactNav?"0":"1")}catch{}}}/>
          <nav
            className={
              "breadcrumbs"+(page==="vms"?" guest-crumbs":"")+(fullPath?" full-path":"")+(detail?" has-detail":"")
            }
            aria-label="Breadcrumb"
          >
            {detail&&<button className="path-toggle" aria-label={fullPath?"Collapse path":"Show full path"} aria-expanded={fullPath} onClick={()=>expandPath(!fullPath)}><Ellipsis size={18}/></button>}
            {page !== "dashboard" && (
              <>
                <a
                  href={pageURL("dashboard",context)}
                  aria-label="Cluster dashboard"
                >
                  <LayoutDashboard size={16} />
                  <span className="crumb-cluster" title={clusterName}>{clusterName}</span>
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
                    group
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
                                      : pageURL("namespaces",context)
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
          {enabled&&<><SearchButton/><Pin/></>}
          {enabled&&<Appearance/>}
          {enabled && (
            <button
              className="scope" title={(["nodes","settings","marketplace","activity","namespaces"].includes(page)?"Cluster-wide page. Namespace for other pages · ":"Namespace · ")+(context||"All namespaces")}
              onClick={() => {
                setSheet({ type: "scope" });
              }}
            >
              <span>{context || "All namespaces"}</span>
              <ChevronDown size={14} />
            </button>
          )}{" "}
          {page !== "diagnostics" &&
            page !== "rollouts" &&
            page !== "monitoring" &&
            !(page === "gitops" && deliveryEnabled) && (
              <ToolButton styleName="refresh" name="Refresh" description="Read the latest state from the cluster." icon={<RefreshCw size={17}/>} blocked={result.busy||session.busy?"Refresh in progress.":""} run={()=>setRev(v=>v+1)}/>
            )}
        </header>
        )}
        <main id="main" tabIndex={-1}>
          {passwordLogin && session.data ? (
            handover.length > 0 ? (
              <Handover
                accounts={handover}
                onDone={() => {
                  setHandover([]);
                  setArrive(true);
                }}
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
                onSetup={(accounts) => {
                  setEnded(null);
                  setHandover(accounts);
                  checkSession((v) => v + 1);
                }}
                onDone={() => {
                  setEnded(null);
                  setArrive(true);
                  checkSession((v) => v + 1);
                }}
                onSignOut={() => {
                  setEnded("signedout");
                  checkSession((v) => v + 1);
                }}
              />
            )
          ) : (
          <HeaderTarget.Provider value={headerTarget}>
            {page !== "namespaces" &&
              !(page === "vms" && detail) &&
              !(group && enabled && showGuestAdministration) && (
                <div className="pagehead">
                  <div>
                    <h1 ref={top} tabIndex={-1}>
                      {pageName}
                    </h1>
                    <p>{page==="recent"?"Resources opened in this tab":page==="favourites"?"Saved pages, views and resources":descriptions[page] ?? "Cluster module inventory"}</p>
                  </div>
                  <div className="page-actions" ref={setHeaderTarget}>
                    {enabled &&
                      !moduleMissing &&
                      (optional || page === "vms" || page === "disks") && (
                        <button onClick={() => setSheet({ type: "access" })}>
                          <ShieldCheck size={16} />
                          API access
                        </button>
                      )}
                    {enabled && page === "workloads" && writable && admin && (
                      <button
                        className="primary"
                        onClick={() => setSheet({ type: "workload" })}
                      >
                        <Plus size={16} />
                        Create workload
                      </button>
                    )}
                    {enabled && page === "vms" && !moduleMissing && (
                      <button
                        className="pool-open"
                        onClick={() => setSheet({ type: "pools" })}
                      >
                        <Layers3 size={16} /> VM pools
                      </button>
                    )}
                    {enabled &&
                      page === "vms" &&
                      featureEnabled("disks") &&
                      !moduleMissing && (
                        <button
                          className="primary"
                          disabled={!writable}
                          title={
                            writable
                              ? "Create a stopped virtual machine"
                              : allowed
                                ? allowed.length
                                  ? "Choose a managed namespace to create a VM"
                                  : "Your account has read-only access."
                                : "Enable server writes (-allow-writes) to create VMs"
                          }
                          onClick={() => setSheet({ type: "create" })}
                        >
                          <Plus size={16} /> Create VM
                        </button>
                      )}
                    {enabled && page === "disks" && writable && (
                      <button onClick={() => setSheet({ type: "blank" })}>
                        <Plus size={16} /> Create blank disk
                      </button>
                    )}
                    {enabled && page === "disks" && writable && admin && (
                      <button onClick={() => setSheet({ type: "import" })}>
                        <Download size={16} /> Import image
                      </button>
                    )}
                    {enabled && page === "disks" && (
                      <button
                        className="primary"
                        disabled={!canUpload}
                        title={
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
                      >
                        <Upload size={16} /> Upload image
                      </button>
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
            ) : enabled && personal ? <Library recent={page==="recent"}/> : enabled && page === "settings" ? (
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
                  DNS administration requires cluster administrator access. For
                  read-only inventory, sign in with an enrolled namespace role.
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
                  {page === "diagnostics" ? (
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
                    <Longhorn namespace={namespace} revision={revision} />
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
                    key={namespace + "/" + networkScope + "/" + detail}
                    namespace={namespace}
                    revision={revision}
                    writable={admin && canWrite(session.data, networkScope)}
                  />
                ) : (
                  <Certificates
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
                revision={revision + watchRevision}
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
                  admin && canWrite(session.data, lbLocation().ns || namespace)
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
            ) : enabled && store ? (
              <Marketplace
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
                <button onClick={() => setRev((v) => v + 1)}>Retry</button>
              </div>
            ) : moduleMissing ? (
              <div className="panel empty">
                This module is unavailable in this installation.
              </div>
            ) : loading ? (
              <div className="panel empty" role="status">
                Loading inventory…
              </div>
            ) : enabled && result.data ? (
              <>
                <Warnings
                  items={
                    "warnings" in result.data ? result.data.warnings || [] : []
                  }
                />
                {activityPage ? (
                  <Activity
                    key={namespace}
                    items={activity.data?.items || []}
                    namespace={namespace}
                  />
                ) : page === "dashboard" ? (
                  <Dashboard
                    monitoring={operationsEnabled}
                    history={history}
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
                    refresh={() => setRev((v) => v + 1)}
                    panel={(vm, pane) => (
                      <VMPanels
                        vm={vm}
                        pane={pane}
                        s={s}
                        pick={pick}
                        writable={
                          canWrite(session.data, vm.namespace) && !moduleMissing
                        }
                        admin={admin}
                        showGuestAdministration={showGuestAdministration}
                        disks={featureEnabled("disks")}
                        notify={workloadDone}
                      />
                    )}
                  />
                ) : (
                  <Catalog
                    key={page + namespace}
                    page={page}
                    s={s}
                    items={mod.data?.items || []}
                    select={pick}
                    canManage={(ns) => canWrite(session.data, ns)}
                    refresh={() => setRev((v) => v + 1)}
                  />
                )}
              </>
            ) : null}
          </HeaderTarget.Provider>
          )}
        </main>
      </div>
      {enabled && !moduleMissing && sheet?.type === "pools" && (
        <PoolsDrawer
          nodes={s.nodes}
          session={session.data}
          namespace={namespace}
          choices={s.vms.map((v) => v.namespace)}
          close={() => setSheet(null)}
          refresh={() => setRev((n) => n + 1)}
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
      {sheet?.type === "scope" && (
        <NamespaceScope
          current={context}
          allowed={allowed}
          observed={[...s.vms, ...s.disks].map((v) => v.namespace)}
          discover={!!session.data?.writable && admin && known.has("workloads")}
          clusterAdmin={!!session.data?.allNamespaceAdmin}
          close={() => setSheet(null)}
          choose={(ns) => {
            if(page==="namespaces"){
              setSheet(null);location.hash=pageURL(page,ns);
            }else if (group) {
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
            onClose={() =>
              sourceDisk
                ? pick({ type: "disks", item: sourceDisk })
                : setSheet(null)
            }
            onDone={(name, ns, uid) => {
              if (uid)
                location.hash = guestURL(
                  { name, namespace: ns, uid },
                  "Overview",
                  false,
                  new URLSearchParams({ namespace: ns }),
                );
              else if (sourceDisk) go("vms", ns);
              setSheet(null);
              setNotice(name + " created in " + ns + ".");
              setRev((v) => v + 1);
            }}
          />
        )}
      {sheet?.type === "item" && resource(sheet.value)}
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
            done={(msg, disk) => {
              setSheet(null);
              setRev((v) => v + 1);
              if (disk) {
                if (namespace && namespace !== disk.namespace)
                  go("disks", disk.namespace);
                setFocusedDisk(disk);
              }
              setNotice(msg);
            }}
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
            onDone={(d) => {
              setSheet(null);
              setRev((v) => v + 1);
              if (namespace && namespace !== d.namespace)
                go("disks", d.namespace);
              setFocusedDisk(d);
              setNotice("DataVolume requested. Check its phase before use.");
            }}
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
              setRev((v) => v + 1);
            }}
            onDone={(d, ready) => {
              setSheet(null);
              setRev((v) => v + 1);
              if (namespace && namespace !== d.namespace) {
                go("disks", d.namespace);
                return;
              }
              setFocusedDisk(d);
              setNotice(ready ? d.name + " is ready." : "");
            }}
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
              setRev((r) => r + 1);
              pick({
                type: "vms",
                item: {
                  ...v,
                  diskNames: [...new Set([...(v.diskNames || []), diskName])],
                },
              });
              setNotice(diskName + " attached to " + v.name + ".");
            }}
          />
        )}
    </div>
  );
  return (
    <NamespaceDiscovery.Provider value={!!session.data?.allNamespaceAdmin}>
      <ProfileProvider
        enabled={enabled && !!session.data?.preferences}
        key={sessionKey}
      >
        <VMTasks
          background={enabled && session.data?.backgroundPower}
          persistent={session.data?.persistentState}
          key={
            enabled
              ? session.data?.username || session.data?.mode || "local"
              : "signed-out"
          }
          actor={
            enabled
              ? session.data?.username || session.data?.mode || "local"
              : ""
          }
          show={page === "vms"}
        >
          <DeskNavigation enabled={enabled} page={page} ns={context} groups={navigation} inventory={inv.data} workloads={page==="workloads"?mod.data:undefined} actions={actions} revision={revision+sessionRevision}>{layout}</DeskNavigation>
        </VMTasks>
      </ProfileProvider>
    </NamespaceDiscovery.Provider>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
