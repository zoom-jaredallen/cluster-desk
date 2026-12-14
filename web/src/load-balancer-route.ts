export const query = () => new URLSearchParams(location.hash.split("?")[1]);
export const url = (q: URLSearchParams) =>
  "#/load-balancers" + (q.size ? "?" + q : "");
export function lbLocation() {
  const q = query();
  return {
    name: q.get("service") || "",
    ns: q.get("scope") || q.get("namespace") || "",
    tab: q.get("tab") || "Overview",
  };
}
export function lbBack() {
  const q = query();
  for (const key of ["service", "scope", "tab", "create", "target"])
    q.delete(key);
  return url(q);
}
export function lbLink(ns: string, name: string) {
  const q = query();
  q.set("scope", ns);
  q.set("service", name);
  q.delete("tab");
  return url(q);
}
export const lbPath = (ns: string) =>
  "/api/v1/namespaces/" + encodeURIComponent(ns) + "/load-balancers";
