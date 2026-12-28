import type { FleetSite } from "./api/generated";
import { siteLabel } from "./fleet-data";

export default function ClusterSwitcher({
  sites, localId, value, onChange,
}: {
  sites: FleetSite[];
  localId: string;
  value: string;
  onChange: (id: string) => void;
}) {
  return (
    <label className="fleet-field fleet-scope">
      <span>Installation view</span>
      <select value={value} onChange={event => onChange(event.target.value)} disabled={!sites.length}>
        <option value="">All installations</option>
        {sites.map(site => (
          <option key={site.id} value={site.id}>
            {siteLabel(site)}{site.id === localId ? " (current)" : ""}
          </option>
        ))}
      </select>
    </label>
  );
}
