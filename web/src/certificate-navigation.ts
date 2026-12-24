import type {
  Certificate,
  CertificateIssuer,
  PKIRecord,
} from "./api/generated";

export const certificateParams = () =>
  new URLSearchParams(location.hash.split("?")[1]);

export function certificateURL(p: URLSearchParams) {
  return "#/certificates" + (p.size ? "?" + p : "");
}

export function certificateBack(p = certificateParams()) {
  const name = p.get("certificate");
  const scope = p.get("scope");
  if (name && scope && (p.get("tab") || "inventory") === "inventory")
    p.set("focusCertificate", scope + "/" + name);
  for (const key of [
    "uid",
    "scope",
    "certificate",
    "view",
    "request",
    "requestNamespace",
    "issuer",
    "issuerNamespace",
    "issuerAction",
    "create",
    "duplicate",
    "testIssuer",
    "testIssuerKind",
  ])
    p.delete(key);
  return certificateURL(p);
}

export function certificateTab(tab: string) {
  const p = certificateParams();
  p.set("tab", tab);
  if (tab === "inventory") p.delete("tab");
  return certificateBack(p);
}

export function certificateLink(ns: string, name: string, view = "") {
  const p = certificateParams();
  if(p.get("scope")!==ns||p.get("certificate")!==name)p.delete("uid");
  p.delete("focusCertificate");
  p.set("scope", ns);
  p.set("certificate", name);
  if (view) p.set("view", view);
  else p.delete("view");
  for (const key of [
    "create",
    "duplicate",
    "request",
    "requestNamespace",
    "issuer",
    "issuerNamespace",
    "issuerAction",
    "testIssuer",
    "testIssuerKind",
  ])
    p.delete(key);
  return certificateURL(p);
}

export function certificateIssuerLink(issuer: CertificateIssuer, ns: string) {
  const p = new URLSearchParams(certificateTab("issuers").split("?")[1]);
  p.set("issuer", issuer.name);
  if (issuer.kind !== "ClusterIssuer")
    p.set("issuerNamespace", issuer.namespace || ns);
  return certificateURL(p);
}

export function certificateRequestLink(request: PKIRecord) {
  const p = new URLSearchParams(certificateTab("requests").split("?")[1]);
  p.set("request", request.name);
  p.set("requestNamespace", request.namespace);
  return certificateURL(p);
}

export const certificatePath = (ns: string) =>
  "/api/v1/namespaces/" + encodeURIComponent(ns) + "/certificates";

export const namespacePKIPath = (ns: string) =>
  "/api/v1/namespaces/" + encodeURIComponent(ns) + "/pki";

export const certificateTracePath = (c: Certificate, material = false, issuanceOnly = false) => {
  if (!c.uid) return "";
  const p = new URLSearchParams({ uid: c.uid });
  if (material) p.set("material", "1");
  else if (issuanceOnly) p.set("view", "issuance");
  return (
    namespacePKIPath(c.namespace) +
    "/certificates/" +
    encodeURIComponent(c.name) +
    "/trace?" +
    p
  );
};

export const certificateListPath = (namespace: string) =>
  "/api/v1/certificates" +
  (namespace ? "?" + new URLSearchParams({ namespace }) : "");

export const certificateStatus = {
  ready: "Ready",
  pending: "Issuance pending",
  failed: "Issuance failed",
  expired: "Expired",
  notReady: "Not ready",
  unknown: "Readiness unknown",
  deleting: "Deleting",
} satisfies Record<Certificate["status"], string>;

export const renewalStatus = {
  scheduled: "Scheduled",
  due: "Overdue",
  renewing: "In progress",
  retrying: "Retrying after failure",
  unknown: "Unscheduled",
} satisfies Record<Certificate["renewal"], string>;

export const ownerLabel = (c: Certificate) =>
  c.owner || (c.source === "clusterDesk" ? "Direct" : "External");

export const timestamp = (value?: string) => (value ? Date.parse(value) : NaN);

export function downloadCertificateFile(
  name: string,
  type: string,
  data: string,
) {
  const url = URL.createObjectURL(new Blob([data], { type }));
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function safeSourceURL(url?: string) {
  if (!url) return undefined;
  try {
    const parsed = new URL(url);
    return parsed.origin === "https://github.com" &&
      !parsed.username &&
      !parsed.password &&
      !parsed.search &&
      !parsed.hash
      ? parsed.href
      : undefined;
  } catch {
    return undefined;
  }
}
