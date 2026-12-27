import { ChevronRight, Cpu, HardDrive, Network, Server, TriangleAlert } from "lucide-react";
import type { ReactNode } from "react";
import type { NamespaceSetupRow as Row } from "./api/generated";
import { displayCapacity, quantityGiB } from "./model";
import { quotaEffect } from "./namespace-profile-model";

const fields: Record<string, [string, string, typeof Cpu]> = {
  "requests.cpu": ["CPU requests", "CPU limit", Cpu],
  "requests.memory": ["Memory requests", "memory limit", Server],
  "requests.storage": ["Storage requests", "storage limit", HardDrive],
  "services.loadbalancers": ["Load balancers", "load balancer limit", Network],
};
function display(key: string, value?: string) {
  if (!value) return "Unknown";
  if (key === "services.loadbalancers" || key.endsWith(".cpu")) return value;
  return displayCapacity(value);
}
export function invalidQuota({ key, proposed }: Row) {
  if (key === "services.loadbalancers") return !/^\d+$/.test(proposed);
  return quantityGiB(proposed) === null;
}
export function blockedBalancer(rows: Row[]) {
  return rows.some(row => row.key === "services.loadbalancers" && Number(row.proposed) === 0 && !invalidQuota(row));
}
function isDefault(row: Row) {
  return /^(defaultRequest|defaultLimit)\./.test(row.key);
}
function QuotaRow({ row, edit, observed, creating, checked }: { row: Row; edit?: Edit; observed: boolean; creating: boolean; checked: boolean }) {
  const { key, enforced, configured, used, proposed } = row;
  const storageClass = key.split(".storageclass.storage.k8s.io/")[0];
  const [name, label, Icon] = fields[key] ?? ["Storage · " + storageClass, storageClass + " storage limit", HardDrive];
  const usage = quantityGiB(used ?? ""), limit = quantityGiB(enforced ?? "");
  const effect = quotaEffect(observed ? { ...row, proposed: enforced ?? "" } : row, quantityGiB);
  const warn = effect === "Blocked" || effect.endsWith(" over");
  return <tr>
    <th scope="row"><Icon size={17} aria-hidden />{name}</th>
    {!creating && <><td className="np-used"><span>{display(key, used)}</span>
      {usage !== null && !!limit && <meter aria-label={name + " as a percentage of the enforced limit"}
        max={100} value={Math.min(100, usage / limit * 100)} />}
    </td>
    <td>{configured || !checked ? display(key, configured) : "Not set"}
      {enforced !== configured && <small>Enforced {display(key, enforced)}</small>}
    </td></>}
    {!observed && <td className="np-proposal">
      {edit ? <input autoComplete="off" aria-label={"Edit " + label} maxLength={40}
        aria-invalid={invalidQuota(row)} value={proposed} onChange={e => edit(key, e.target.value)} />
        : display(key, proposed)}
    </td>}
    {!creating && <td className={warn ? "np-effect np-warning" : "np-effect"}>
      {warn && <TriangleAlert size={15} aria-hidden />}{effect}
    </td>}
  </tr>;
}
type Edit = (key: string, value: string) => void;
export function LimitSheet({ rows, title, profile, edit, observed = false, checking = false, creating = false, checked = checking, children }: {
  rows: Row[]; title: string; profile: ReactNode; edit?: Edit; observed?: boolean; checking?: boolean; creating?: boolean; checked?: boolean; children: ReactNode;
}) {
  const defaults = rows.filter(isDefault);
  const quota = rows.filter(row => !isDefault(row));
  return <section className={"panel np-sheet" + (observed ? " np-observed" : "") + (checking ? " np-checking" : "") + (creating ? " np-creating" : "")}>
    <header className="np-line"><h2>{title}</h2>{profile}</header>
    {!!quota.length && <table aria-label={title}>
      <thead><tr><th scope="col">Resource</th>{!creating && <><th scope="col">In use</th><th scope="col">Configured</th></>}
        {!observed && <th scope="col">Proposed</th>}{!creating && <th scope="col">Quota left{!observed && " after change"}</th>}</tr></thead>
      <tbody>{quota.map(row => <QuotaRow key={row.key} row={row} observed={observed} creating={creating} checked={checked} edit={edit} />)}</tbody>
    </table>}
    {defaults.length ? <details className="np-defaults" open={checking || undefined}>
      <summary><ChevronRight size={16} aria-hidden /><strong>Container defaults</strong>
        <span>{defaults.map(r => display(r.key, observed ? r.configured : r.proposed)).join(" · ")}</span></summary>
      <div><p>New containers inherit defaults for omitted requests or limits.</p>
        <dl>{defaults.map(row => {
          const [field, resource] = row.key.split(".");
          return <div key={row.key}><dt>{resource === "cpu" ? "CPU" : "Memory"} {field === "defaultRequest" ? "request" : "limit"}</dt>
            <dd>{!creating && (row.configured || !checked ? display(row.key, row.configured) : "Not set")}{!observed && (creating ? "" : " → ") + display(row.key, row.proposed)}</dd></div>;
        })}</dl></div>
    </details> : !observed && <p className="np-excluded">Quota only · Container defaults stay unchanged.</p>}
    {children}
  </section>;
}
