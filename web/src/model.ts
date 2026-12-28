export type {
  Node as Host,
  VM,
  Disk,
  Snapshot,
  ModuleItem,
  ModuleResult as ModuleList,
} from "./api/generated";
export type Page =
  | "dashboard"
  | "apps"
  | "recent"
  | "favourites"
  | "settings"
  | "activity"
  | "capacity"
  | "application-trace"
  | "alerts"
  | "diagnostics"
  | "limits"
  | "rollouts"
  | "storage"
  | "snapshots"
  | "longhorn"
  | "dns"
  | "ingresses"
  | "virtual-networks"
  | "load-balancers"
  | "security-groups"
  | "ssh-keys"
  | "vms"
  | "disks"
  | "nodes"
  | "helmreleases"
  | "configmaps"
  | "secrets"
  | "namespaces"
  | "custom-resources"
  | "deploy"
  | "clusters"
  | "stacks"
  | "workloads"
  | "certificates"
  | "logs"
  | "monitoring"
  | "drift"
  | "gitops"
  | "marketplace"
  | `module/${string}`;
export const pages: Partial<Record<Page, string>> = {
  dashboard: "Dashboard",
  apps: "Apps",
  recent: "Recent",
  favourites: "Favourites",
  activity: "Activity",
  settings: "Settings",
  vms: "Virtual machines",
  "ssh-keys": "SSH keys",
  "virtual-networks": "Virtual networks",
  "load-balancers": "Load balancers",
  capacity: "Capacity",
  alerts: "Alerts",
  "application-trace": "Application trace",
  diagnostics: "Scheduling and events",
  limits: "Quotas and limits",
  rollouts: "Rollouts",
  storage: "Volumes and claims",
  snapshots: "Volume snapshots",
  longhorn: "Longhorn",
  dns: "DNS",
  ingresses: "Ingresses",
  "security-groups": "Security groups",
  disks: "Disks",
  nodes: "Host nodes",
  helmreleases: "Helm releases",
  configmaps: "ConfigMaps",
  secrets: "Secrets",
  namespaces: "Namespaces",
  "custom-resources": "Resources",
  workloads: "Workloads",
  deploy: "Deploy workload",
  clusters: "Clusters",
  stacks: "Application stacks",
  certificates: "Certificates",
  gitops: "GitOps",
  logs: "Logs",
  monitoring: "Resource history",
  drift: "Configuration drift",
  marketplace: "Marketplace",
};
export const namespaced = (ns: string) =>
  ns ? "?namespace=" + encodeURIComponent(ns) : "";
export function readLocation(hash: string): { page: Page; namespace: string } {
  const [name, query] = hash.replace(/^#\/?/, "").split("?");
  const raw = new URLSearchParams(query).get("namespace") ?? "";
  const namespace = raw; // Keep invalid deep-link scopes narrow and let the API reject them.
  return {
    page:
      Object.hasOwn(pages, name) || /^module\/[a-z][a-z0-9-]{0,62}$/.test(name)
        ? (name as Page)
        : "dashboard",
    namespace,
  };
}
export function validNamespace(value: string) {
  return (
    value === "" ||
    (value.length <= 63 && /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(value))
  );
}
export function totalOrUnknown(
  values: (number | null | undefined)[],
): number | null {
  if (
    !values.length ||
    values.some((n) => typeof n !== "number" || !Number.isFinite(n))
  )
    return null;
  return (values as number[]).reduce((a, b) => a + b, 0);
}
const units: Record<string, number> = {
  Ki: 1024,
  Mi: 1024 ** 2,
  Gi: 1024 ** 3,
  Ti: 1024 ** 4,
  Pi: 1024 ** 5,
  Ei: 1024 ** 6,
  k: 1e3,
  M: 1e6,
  G: 1e9,
  T: 1e12,
  P: 1e15,
  E: 1e18,
  m: 0.001,
  u: 1e-6,
  n: 1e-9,
  "": 1,
};
export function quantityGiB(value: string): number | null {
  const m =
    /^(\d+(?:\.\d+)?|\.\d+)(Ki|Mi|Gi|Ti|Pi|Ei|k|M|G|T|P|E|m|u|n|[eE][+-]?\d+)?$/.exec(
      value,
    );
  if (!m) return null;
  const suffix = m[2] || "";
  const bytes =
    Number(m[1]) *
    (Object.hasOwn(units, suffix)
      ? units[suffix]
      : 10 ** Number(suffix.slice(1)));
  return Number.isFinite(bytes) ? bytes / 1024 ** 3 : null;
}
export const arch = (name: string) => (name ? name.toUpperCase() : "Unknown");
const metricNumber = new Intl.NumberFormat(undefined, {
  maximumFractionDigits: 1,
});
export const fmt = (n: number | null | undefined) =>
  n == null ? "Unavailable" : metricNumber.format(n);

const sizeNumber = new Intl.NumberFormat(undefined, {
  maximumFractionDigits: 2,
});
export function displayCapacity(raw: string) {
  const gib = quantityGiB(raw);
  if (gib === null) return raw || "—";
  const bytes = gib * 1024 ** 3;
  if (bytes > 0 && bytes < 1) return raw;
  const unit = bytes ? Math.min(6, Math.floor(Math.log2(bytes) / 10)) : 0;
  return (
    sizeNumber.format(bytes / 1024 ** unit) +
    " " +
    ["B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"][unit]
  );
}
