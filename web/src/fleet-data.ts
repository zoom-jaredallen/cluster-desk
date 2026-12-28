import type { FleetApplication, FleetReport, FleetSite } from "./api/generated";
import { useData } from "./use-data";

type Query = { peers?: string[]; namespace?: string; q?: string; cursor?: string };
export const fleetPeerLimit = 10;

export function useFleetReport(
  operation: "peers" | "summary" | "search",
  revision: number,
  enabled: boolean,
  query: Query = {},
) {
  const params = new URLSearchParams();
  if (query.peers?.length) params.set("peers", query.peers.slice(0, fleetPeerLimit).join(","));
  if (query.namespace) params.set("namespace", query.namespace);
  if (query.q) params.set("q", query.q);
  if (query.cursor) params.set("cursor", query.cursor);
  return useData<FleetReport>(
    enabled ? "/api/v1/fleet/" + operation + (params.size ? "?" + params : "") : "",
    0,
    String(revision),
    15_000,
  );
}

export const readableSite = (site: FleetSite) => ["ready", "degraded"].includes(site.state);

export function siteState(site: FleetSite) {
  return {
    ready: "Ready",
    degraded: "Degraded",
    offline: "Offline",
    signin: "Sign-in required",
    denied: "Access denied",
    changed: "Identity or protocol changed",
    unavailable: "Unavailable",
  }[site.state] || "Awaiting observation";
}

export function siteLabel(site: FleetSite) {
  return site.label + " · " + site.id;
}

// Only use the registered HTTPS origin, with no browser state or credentials.
export function peerConsole(site: FleetSite, localId: string) {
  if (site.id === localId || site.state === "changed") return undefined;
  try {
    const origin = new URL(site.origin);
    if (origin.protocol === "https:" && site.origin === origin.origin)
      return origin.origin + "/#/clusters";
  } catch {
    // Unusable registration. Keep the console link unavailable.
  }
}

export type FleetTarget = { site: FleetSite; app: FleetApplication };

export function appKey({ site, app }: FleetTarget) {
  return JSON.stringify([site.id, app.namespaceUid, app.uid, app.container]);
}

export function deploymentLink(app: FleetApplication, section?: string) {
  const params = new URLSearchParams({
    namespace: app.namespace,
    item: app.name,
    target: app.namespace,
    itemKind: "Deployment",
    uid: app.uid,
  });
  if (section) params.set("section", section);
  return "#/workloads?" + params;
}
