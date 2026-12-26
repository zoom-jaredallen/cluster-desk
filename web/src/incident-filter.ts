import type { Incident } from "./api/generated";

export const incidentTabs = {
  active: "Active",
  silenced: "Silenced",
  resolved: "Resolved",
  recommendation: "Recommendations",
};
export type IncidentTab = keyof typeof incidentTabs;

export function filterIncidents(
  rows: Incident[],
  tab: IncidentTab,
  filters: { severity?: string; source?: string; namespace?: string } = {},
) {
  return rows.filter((row) =>
    (row.state === tab || (tab === "active" && row.state === "unknown")) &&
    (!filters.severity || filters.severity === row.severity) &&
    (!filters.source || filters.source === row.source) &&
    (!filters.namespace || filters.namespace === row.affected.namespace),
  );
}

export function incidentLink(link?: string) {
  return link && /^#\/[a-z][a-z0-9-]*(?:\?|$)/.test(link) ? link : undefined;
}
