import type { Selection } from "./catalog";
import { namespaced, type Page, type Snapshot, type ModuleItem } from "./model";
import { guestURL } from "./vm-route";

export const pageURL = (page: Page, ns: string) =>
  "#/" +
  page +
  (page === "namespaces" && ns
    ? "?context=" + encodeURIComponent(ns)
    : namespaced(ns));
export function inventoryURL(page: Page, q: URLSearchParams) {
  const query = new URLSearchParams(q);
  for (const k of ["item", "target", "uid", "itemKind", "section"]) query.delete(k);
  return "#/" + page + (query.size ? "?" + query : "");
}
export function resourceURL(
  page: Page,
  selection: Selection,
  q: URLSearchParams,
) {
  const query = new URLSearchParams(q);
  if (selection.type === "vms")
    return guestURL(selection.item, "Overview", false, query);
  const d = selection.item;
  query.set("item", d.name);
  for (const [key, value] of [
    ["target", "namespace" in d ? d.namespace : ""],
    ["itemKind", "kind" in d ? d.kind : ""],
    ["uid", "uid" in d ? d.uid || "" : ""],
  ]) {
    if (value) query.set(key, value);
    else query.delete(key);
  }
  return "#/" + page + "?" + query;
}
export function resolveResource(
  page: Page,
  q: URLSearchParams,
  s: Snapshot,
  items: ModuleItem[],
): Selection | undefined {
  const name = q.get("item"),
    uid = q.get("uid") || "",
    ns = q.get("target") || "";
  if (
    !name ||
    (page !== "nodes" && q.get("namespace") && q.get("namespace") !== ns)
  )
    return;
  if (page === "nodes") {
    const item = s.nodes.find((n) => n.name === name);
    if (item && !uid && !ns) return { type: "nodes", item };
  } else if (page === "disks") {
    const item = s.disks.find(
      (d) => d.name === name && d.namespace === ns && (d.uid || "") === uid,
    );
    if (item) return { type: "disks", item };
  } else {
    const item = items.find(
      (m) =>
        m.name === name &&
        m.kind === q.get("itemKind") &&
        m.namespace === ns &&
        (m.uid || "") === uid,
    );
    if (item) return { type: "module", item };
  }
}

export function operationsLink(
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
