import { namespaced, readLocation } from "./model";
export const groupTabs = [
  "inbound",
  "outbound",
  "interfaces",
  "settings",
] as const;
export type GroupTab = (typeof groupTabs)[number];
export function routeFor(hash: string) {
  const route = readLocation(hash);
  const query = new URLSearchParams(hash.split("?")[1]);
  const group =
    route.page === "security-groups" ? query.get("group") || "" : "";
  const tab = groupTabs.find((t) => t === query.get("tab")) ?? "inbound";
  return {
    ...route,
    group,
    tab: group === "new" && tab === "settings" ? ("inbound" as const) : tab,
  };
}
export function groupURL(
  namespace: string,
  id = "",
  tab: GroupTab = "inbound",
) {
  const query = new URLSearchParams(namespaced(namespace));
  if (id) query.set("group", id);
  if (id && tab !== "inbound") query.set("tab", tab);
  return "#/security-groups" + (query.size ? "?" + query : "");
}
export type GroupRoute = {
  id: string;
  tab: GroupTab;
  title: (name: string) => void;
  dirty: { current: boolean | "saved" | "busy" };
};
