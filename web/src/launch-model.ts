import type { LauncherApp } from "./api/generated";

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
