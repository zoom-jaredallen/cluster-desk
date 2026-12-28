import { Clock3, Star, type LucideIcon } from "lucide-react";
import {
  pages,
  namespaced,
  type Page,
  type Snapshot,
  type ModuleList,
} from "./model";
import type {
  CertificateList,
  ManagedList,
  StorageClaimList,
} from "./api/generated";
import { pageURL, resourceURL } from "./resource-route";

export type Destination = { page: Page; icon: LucideIcon };
export const label = (p: Page) => pages[p] ?? p.slice(7);
const sections: Record<string, Page[]> = {
  Workspace: ["dashboard", "apps", "clusters", "favourites", "recent", "activity"],
  Compute: ["vms", "workloads", "deploy", "stacks", "rollouts", "nodes", "ssh-keys"],
  Storage: ["disks", "storage", "snapshots", "longhorn"],
  Networking: [
    "virtual-networks",
    "load-balancers",
    "ingresses",
    "dns",
    "security-groups",
    "certificates",
  ],
  Applications: ["helmreleases", "configmaps", "secrets", "gitops", "drift"],
  Operations: ["capacity", "alerts"],
  Observability: ["monitoring", "logs", "diagnostics"],
  Administration: ["namespaces", "custom-resources", "limits", "marketplace", "settings"],
};
// Discovery happens once in App. Unknown installed extensions stay reachable.
export function groups(available: Destination[], enabled: boolean) {
  const byPage = new Map(available.map((d) => [d.page, d]));
  if (enabled) {
    byPage.set("recent", { page: "recent", icon: Clock3 });
    byPage.set("favourites", { page: "favourites", icon: Star });
  }
  const result: Record<string, Destination[]> = {};
  for (const [name, keys] of Object.entries(sections)) {
    result[name] = keys.flatMap((key) => {
      const d = byPage.get(key);
      byPage.delete(key);
      return d ? [d] : [];
    });
  }
  if (byPage.size) result.Extensions = [...byPage.values()];
  return result;
}
export type Hit = {
  page: Page;
  name: string;
  meta: string;
  url: string;
  resource?: boolean;
  run?: () => void;
};
export const split = (url: string) => ({
  page: url.split("?")[0].slice(2) as Page,
  q: new URLSearchParams(url.split("?")[1]),
});
export function identity(url: string) {
  const { page, q } = split(url);
  if (!(
    (page === "vms" && q.has("vm")) ||
    (["nodes", "disks", "workloads"].includes(page) && q.has("item")) ||
    (page === "storage" && q.has("claim")) ||
    (page === "certificates" && q.has("certificate")) ||
    (page === "namespaces" && q.has("namespace"))
  ))
    return url;
  const keys = q.has("vm")
    ? ["target", "vm", "uid"]
    : q.has("item")
      ? ["target", "item", "itemKind", "uid"]
      : ["scope", "claim", "certificate", "uid"];
  const key = keys.map((k) => q.get(k));
  if (page === "namespaces" && q.get("namespace"))
    return JSON.stringify([page, q.get("namespace"), q.get("uid")]);
  return key.some(Boolean) ? JSON.stringify([page, ...key]) : url;
}
export function directory(
  ns: string,
  allowed: Set<Page>,
  s?: Snapshot,
  w?: ModuleList,
  claims?: StorageClaimList,
  certs?: CertificateList,
  namespaces?: ManagedList,
) {
  const hits: Hit[] = [];
  const q = new URLSearchParams(namespaced(ns));
  function add(
    page: Page,
    name: string,
    scope: string,
    kind: string,
    state: string,
    url: string,
  ) {
    if (!allowed.has(page) || (ns && scope && scope !== ns)) return;
    hits.push({
      page,
      name,
      meta: [kind, scope, state].filter(Boolean).join(" · "),
      url,
      resource: true,
    });
  }
  for (const item of s?.vms ?? [])
    if (item.uid)
      add(
        "vms",
        item.name,
        item.namespace,
        "Virtual machine",
        item.status,
        resourceURL("vms", { type: "vms", item }, q),
      );
  for (const item of s?.disks ?? [])
    if (item.uid)
      add(
        "disks",
        item.name,
        item.namespace,
        "Disk",
        item.phase,
        resourceURL("disks", { type: "disks", item }, q),
      );
  for (const item of s?.nodes ?? [])
    add(
      "nodes",
      item.name,
      "",
      "Host node",
      item.arch.toUpperCase(),
      resourceURL("nodes", { type: "nodes", item }, q),
    );
  for (const item of w?.items ?? [])
    if (item.uid)
      add(
        "workloads",
        item.name,
        item.namespace,
        item.kind,
        item.status,
        resourceURL("workloads", { type: "module", item }, q),
      );
  for (const item of claims?.items ?? []) {
    const p = new URLSearchParams(q);
    p.set("scope", item.namespace);
    p.set("claim", item.name);
    p.set("uid", item.uid);
    add(
      "storage",
      item.name,
      item.namespace,
      "Volume claim",
      item.phase,
      "#/storage?" + p,
    );
  }
  for (const item of certs?.items ?? []) {
    const p = new URLSearchParams(q);
    p.set("scope", item.namespace);
    p.set("certificate", item.name);
    if (item.uid) p.set("uid", item.uid);
    add(
      "certificates",
      item.name,
      item.namespace,
      "Certificate",
      item.status,
      "#/certificates?" + p,
    );
  }
  for (const item of namespaces?.items ?? []) {
    const p = new URLSearchParams({ namespace: item.name });
    if (item.uid) p.set("uid", item.uid);
    add(
      "namespaces",
      item.name,
      "",
      "Namespace",
      item.status,
      "#/namespaces?" + p,
    );
  }
  return hits;
}
export function pagesIn(
  groups: Record<string, Destination[]>,
  ns: string,
): Hit[] {
  return Object.entries(groups).flatMap(([meta, items]) =>
    items.map(({ page }) => ({
      name: label(page),
      meta,
      page,
      url: pageURL(page, ns),
    })),
  );
}
export function searchIndex(hits: Hit[]) {
  return hits.map((hit) => ({
    hit,
    key: identity(hit.url),
    name: hit.name.toLowerCase(),
    text: (hit.name + " " + hit.meta + " " + hit.page).toLowerCase(),
  }));
}

// Preserve favourite and recent precedence among matching identities, then
// rank exact, prefix and substring matches in their original directory order.
export function matches(index: ReturnType<typeof searchIndex>, query: string, kind = "") {
  const needle = query.trim().toLowerCase();
  const words = needle.split(/\s+/);
  const seen = new Set<string>();
  const exact: Hit[] = [], prefix: Hit[] = [], rest: Hit[] = [];
  for (const { hit, key, name, text } of index) {
    if (kind && hit.page !== kind) continue;
    if (seen.has(key) || !words.every((word) => text.includes(word))) continue;
    seen.add(key);
    const bucket = name === needle ? exact : name.startsWith(words[0]) ? prefix : rest;
    if (bucket.length < 60) bucket.push(hit);
    if (exact.length === 60) break;
  }
  return exact.concat(prefix, rest).slice(0, 60);
}
