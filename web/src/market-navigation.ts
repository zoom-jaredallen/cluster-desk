export type MarketTab =
  "infrastructure" | "applications" | "directory" | "sources" | "updates" | "repositories" | "history";
export const marketParams = () =>
  new URLSearchParams(location.hash.split("?")[1]);
export function marketTab(): MarketTab | null {
  const name = marketParams().get("view");
  switch (name) {
    case "infrastructure":
    case "applications":
    case "directory":
    case "sources":
    case "updates":
    case "repositories":
    case "history":
      return name;
    default:
      return null;
  }
}
export function marketURL(changes: Record<string, string>) {
  const p = marketParams();
  for (const [key, value] of Object.entries(changes)) {
    if (value) p.set(key, value);
    else p.delete(key);
  }
  return "#/marketplace" + (p.size ? "?" + p : "");
}
export function openPackage(kind: string, id: string, digest = "") {
  history.replaceState({ ...history.state, marketScroll: window.scrollY }, "");
  const parent = location.hash;
  location.hash = marketURL({ kind, package: id, digest });
  history.replaceState({ ...history.state, marketParent: parent }, "");
}
export function closePackage() {
  const list = marketURL({ kind: "", package: "", digest: "" });
  if (history.state?.marketParent === list) history.back();
  else location.replace(list);
}
