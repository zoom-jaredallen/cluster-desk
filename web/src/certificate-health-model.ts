import type { Certificate, PKIRecord } from "./api/generated";
export function coveredNames(names: string[]) {
  const norm = (s: string) => s.trim().toLowerCase().replace(/\.$/, "");
  const all = new Set(names.map(norm));
  return names.filter((s) => {
    const [head, ...tail] = norm(s).split(".");
    return (
      head && head !== "*" && tail.length > 0 && all.has("*." + tail.join("."))
    );
  });
}
export const zoneFor = (params: URLSearchParams) =>
  params.get("zone") === "local"
    ? Intl.DateTimeFormat().resolvedOptions().timeZone
    : "UTC";
const formatters = new Map<string, Intl.DateTimeFormat>();
export function dayIn(value: string | number, zone: string) {
  let fmt = formatters.get(zone);
  if (!fmt) {
    fmt = new Intl.DateTimeFormat("sv-SE", {
      timeZone: zone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    });
    formatters.set(zone, fmt);
  }
  return fmt.format(new Date(value));
}
export const shiftDay = (day: string, offset: number) =>
  new Date(Date.parse(day + "T00:00:00Z") + offset * 86400000)
    .toISOString()
    .slice(0, 10);
export function deadline(value?: string, now = Date.now()) {
  const diff = Date.parse(value || "") - now;
  if (!Number.isFinite(diff)) return "Unknown";
  const abs = Math.abs(diff),
    [unit, n] =
      abs >= 86400000
        ? (["day", Math.floor(abs / 86400000)] as const)
        : abs >= 3600000
          ? (["hour", Math.floor(abs / 3600000)] as const)
          : (["min", Math.max(1, Math.floor(abs / 60000))] as const);
  const text = n + " " + unit + (unit !== "min" && n !== 1 ? "s" : "");
  return diff > 0 ? "In " + text : text + " ago";
}
export function deliveryResult(items: PKIRecord[]) {
  const endpoints = items.filter((r) => r.kind === "Endpoint");
  if (items.some((r) => r.kind === "Secret" && r.state === "Mismatch"))
    return "Delivery mismatch";
  if (!endpoints.length) return "Unchecked";
  if (endpoints.some((r) => r.state === "Mismatch")) return "Delivery mismatch";
  if (endpoints.some((r) => r.trust === "untrusted")) return "Trust failed";
  return endpoints.every((r) => r.state === "Matches" && r.trust === "trusted")
    ? "Verified match"
    : "Inconclusive";
}
export type Delivery = ReturnType<typeof deliveryResult>;
export type Observation = { state: Delivery; at: number };
const key = (c: Certificate) =>
  [
    c.namespace,
    c.name,
    c.uid,
    c.resourceVersion,
    c.revision,
    c.secretName,
  ].join("/");
export const expiring = (c: Certificate, now: number) => {
  const d = Date.parse(c.notAfter || "") - now;
  return d > 0 && d <= 30 * 86400000;
};
export const metrics = [
  "All certificates",
  "Needs attention",
  "Expires in 30 days",
  "Delivery mismatch",
  "Unchecked",
] as const;

export function certificateHealth(observations = new Map<string, Observation>()) {
  function remember(c: Certificate, items: PKIRecord[], at: number) {
    if (!c.uid || !c.resourceVersion) return;
    observations.delete(key(c));
    if (observations.size >= 500)
      observations.delete(observations.keys().next().value!);
    observations.set(key(c), { state: deliveryResult(items), at });
  }
  function observed(c: Certificate, now = Date.now()) {
    const o = observations.get(key(c));
    return o && now - o.at < 600000 ? o : undefined;
  }
  function forget(c: Certificate) {
    observations.delete(key(c));
  }
  function clearObservations() {
    observations.clear();
  }
  function issue(c: Certificate, now: number) {
    if (c.status === "expired" || Date.parse(c.notAfter || "") <= now)
      return "Expired";
    if (c.renewal === "retrying") return "Renewal failed";
    if (c.status === "failed" || c.status === "notReady")
      return "Issuance needs attention";
    const d = observed(c, now)?.state;
    if (d && d !== "Verified match" && d !== "Unchecked") return d;
    if (c.renewal === "due") return "Renewal overdue";
    if (Date.parse(c.notBefore || "") > now) return "Not yet valid";
    if (c.issuerStatus && ["notReady", "missing"].includes(c.issuerStatus.state))
      return "Check issuer";
    return "";
  }
  function includesRisk(c: Certificate, risk: string, now: number) {
    const d = observed(c, now)?.state || "Unchecked";
    switch (risk) {
      case "":
      case "All certificates":
        return true;
      case "Needs attention":
        return !!issue(c, now);
      case "Expires in 30 days":
        return expiring(c, now);
      default:
        return d === risk;
    }
  }
  return { remember, observed, forget, clearObservations, issue, includesRisk };
}
