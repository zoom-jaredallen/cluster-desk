import type { DNSAnswer, DNSDestination, DNSRecord } from "./api/generated";

export function fullName(input: string, suffix: string) {
  const name = input.trim().toLowerCase(),
    zone = suffix.toLowerCase().replace(/\.$/, "");
  const bare = name.replace(/\.$/, "");
  if (!zone || !name || bare === zone || bare.endsWith("." + zone)) return bare;
  return name.endsWith(".") ? name : name + "." + zone;
}

export const audience = (d: DNSDestination) =>
  ({ pods: "Pods · cluster-wide", private: "Private", public: "Public" })[
    d.audience
  ] ||
  d.audience ||
  "Unknown";
export const mode = (d: DNSDestination) =>
  ({ git: "Git review", direct: "Direct", observe: "Read only" })[d.mode] ||
  "Unavailable";
export const title = (d: DNSDestination) =>
  [d.id, d.zone, audience(d)].filter(Boolean).join(" · ");
export const removal = (d: DNSDestination) =>
  d.kind === "external" ? "Remove source" : "Delete record";
export const recordKey = (r: DNSRecord) =>
  [r.namespace, r.sourceKind, r.sourceName, r.uid, r.name, r.type].join("/");
export const queryKey = (destination: string, name: string, type: string) =>
  [destination, name.toLowerCase().replace(/\.$/, ""), type].join("/");
export function reviewAllowed(
  d: Pick<DNSDestination, "mode" | "canReview">,
  writable: boolean,
) {
  return d.canReview && (d.mode === "git" || (d.mode === "direct" && writable));
}
export const safeGit = (url?: string) =>
  url?.startsWith("https://") ? url : undefined;
export const resultLabel = (status: string) =>
  ({
    answer: "Answer received",
    nxdomain: "Name absent",
    nodata: "No data for type",
    timeout: "Timed out",
    denied: "Denied",
    pending: "Waiting",
    failure: "Query failed",
  })[status] || status;
function normalizeTarget(value: string) {
  if (value.includes(":") && /^[0-9a-f:.]+$/i.test(value)) {
    // The URL host parser serializes IPv6 literals without a network request.
    try {
      return new URL("http://[" + value + "]").hostname;
    } catch {
      return value;
    }
  }
  return value.toLowerCase().replace(/\.$/, "");
}

export function observation(
  values: string[],
  answer:
    Pick<DNSAnswer, "status" | "values" | "ttl" | "observedAt"> | undefined,
  now: number,
) {
  if (!answer) return "Requested";
  if (answer.status !== "answer") return resultLabel(answer.status);
  if (now >= Date.parse(answer.observedAt) + answer.ttl * 1000) return "Stale";
  if (!values.length) return "Answer received";
  const normalized = (xs: string[]) =>
    xs
      .map(normalizeTarget)
      .sort()
      .join("\n");
  return normalized(values) === normalized(answer.values ?? [])
    ? "Observed"
    : "Mismatch";
}
