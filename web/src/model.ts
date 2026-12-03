export type Host = {
  name: string;
  arch: string;
  cpuCores: number | null;
  memoryGiB: number | null;
  cpuUsedCores?: number | null;
  memoryUsedGiB?: number | null;
};
export type VM = {
  uid: string;
  name: string;
  namespace: string;
  guestArch: string;
  node: string;
  hostArch: string;
  status: string;
  diskNames?: string[];
};
export type Disk = {
  uid: string;
  name: string;
  namespace: string;
  phase: string;
  capacity: string;
  storageClass: string;
  format?: "QCOW2" | "ISO";
};
export type Snapshot = {
  nodes: Host[];
  vms: VM[];
  disks: Disk[];
  warnings: string[];
};
export type ModuleItem = {
  name: string;
  namespace: string;
  kind: string;
  status: string;
  detail: string;
  fields?: Record<string, string>;
};
export type ModuleList = { items: ModuleItem[]; warnings: string[] };
export type Page =
  | "dashboard"
  | "vms"
  | "disks"
  | "nodes"
  | "workloads"
  | "certificates"
  | "gitops"
  | "marketplace"
  | `module/${string}`;
export const pages: Partial<Record<Page, string>> = {
  dashboard: "Dashboard",
  vms: "Virtual machines",
  disks: "Disks",
  nodes: "Host nodes",
  workloads: "Workloads",
  certificates: "Certificates",
  gitops: "GitOps",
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
  "": 1,
};
export function quantityGiB(value: string): number | null {
  const m =
    /^(\d+(?:\.\d+)?|\.\d+)(Ki|Mi|Gi|Ti|Pi|Ei|k|M|G|T|P|E|m|[eE][+-]?\d+)?$/.exec(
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
export const fmt = (n: number | null | undefined) =>
  n == null
    ? "Unavailable"
    : Intl.NumberFormat(undefined, { maximumFractionDigits: 1 }).format(n);
