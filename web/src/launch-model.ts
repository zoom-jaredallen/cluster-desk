import type { ApplicationOperation, LauncherApp } from "./api/generated";

export function launchAddress(raw: string) {
  try {
    if (!/^https?:\/\/[^/]/i.test(raw) || /[\\\s?#]/.test(raw)) return "";
    const u = new URL(raw);
    if (
      !u.hostname ||
      u.username ||
      u.password ||
      /\.svc(\.cluster\.local)?\.?$/i.test(u.hostname)
    )
      return "";
    return u.href;
  } catch {
    return "";
  }
}
export const releaseKey = (app: Pick<LauncherApp, "namespace" | "uid">) =>
  "app:" + app.namespace + ":" + app.uid;
export const releasePage = (app: LauncherApp) =>
  "#/marketplace?" +
  new URLSearchParams({
    namespace: app.namespace,
    view: "applications",
    release: app.name,
    releaseUID: app.uid,
  });
const simple = (s: string) => s.toLowerCase().replace(/[-_.]/g, "");
export const matchesApp = (fields: string[], query: string) => {
  const values = simple(fields.join(" "));
  return simple(query)
    .trim()
    .split(/\s+/)
    .every((word) => values.includes(word));
};
export type Tile = {
  key: string;
  name: string;
  icon: string;
  iconDigest?: string;
  space: string;
  subtitle: string;
  url: string;
  manage?: string;
  status?: string;
  release?: string;
};
export type LinkRecord = {
  namespace?: string;
  key: string;
  name: string;
  url: string;
};

// Keep collisions distinct from absent keys. A second current owner must
// never turn into a first/last-wins match or a standalone legacy tile.
export function uniqueIndex<T>(rows: T[], key: (row: T) => string) {
  const index = new Map<string, T | null>();
  for (const row of rows) {
    const id = key(row);
    index.set(id, index.has(id) ? null : row);
  }
  return index;
}

const releaseName = (row: Pick<LauncherApp, "namespace" | "name">) =>
  row.namespace + "/" + row.name;

export function launchOwners(operations: ApplicationOperation[]) {
  const byName = uniqueIndex(operations, releaseName);
  const byUID = uniqueIndex(
    operations.filter(
      (op): op is ApplicationOperation & { uid: string } => !!op.uid,
    ),
    releaseKey,
  );
  return (app: LauncherApp) => {
    const owner = byName.get(releaseName(app));
    if (
      owner !== byUID.get(releaseKey(app)) ||
      (owner &&
        (owner.package.id !== app.chart || owner.state !== "endpointsReady"))
    )
      return null;
    return owner;
  };
}
export type Group = { id: string; name: string; keys: string[] };
export type Recent = { key: string; at: number };

const validTileKey = (key: unknown): key is string =>
  typeof key === "string" &&
  /^(?:app:[a-z0-9.-]+:[a-zA-Z0-9_.-]+|shortcut:[0-9-]+)$/.test(key);

export function storedGroups(raw: unknown): Group[] {
  if (!Array.isArray(raw)) return [];
  const seen = new Set<string>();
  const groups: Group[] = [];
  for (const g of raw) {
    if (
      typeof g?.id !== "string" ||
      !g.id ||
      seen.has(g.id) ||
      typeof g.name !== "string" ||
      !g.name.trim() ||
      g.name.length > 48 ||
      !Array.isArray(g.keys)
    )
      continue;
    seen.add(g.id);
    groups.push({
      id: g.id,
      name: g.name,
      keys: [...new Set<string>(g.keys.filter(validTileKey))],
    });
  }
  return groups;
}
export function recentLaunches(raw: unknown): Recent[] {
  if (!Array.isArray(raw)) return [];
  const seen = new Set<string>();
  return raw
    .filter((r) => {
      if (
        !validTileKey(r?.key) ||
        !Number.isSafeInteger(r.at) ||
        r.at <= 0 ||
        seen.has(r.key)
      )
        return false;
      seen.add(r.key);
      return true;
    })
    .slice(0, 50)
    .map(({ key, at }) => ({ key, at }));
}
