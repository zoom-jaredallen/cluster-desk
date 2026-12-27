import { ChevronDown, RefreshCw } from "lucide-react";
import { useRef, useState, type ReactNode } from "react";
import type { Incident, IncidentInboxResult, IncidentRef } from "./api/generated";
import { operationsLink } from "./resource-route";
import { PageActions } from "./components";
import { filterIncidents, incidentLink, incidentTabs, type IncidentTab } from "./incident-filter";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import { IconButton } from "./vm-tool-button";
import "./incident-inbox.css";

type Props = {
  namespace: string;
  revision: number;
  delivery?: ReactNode;
  provider?: Incident[];
  providerState?: string;
  refreshDelivery?: () => void;
  traceLink?: (ref: IncidentRef) => string | undefined;
};

const tabs = Object.keys(incidentTabs) as IncidentTab[];
const title = (value: string) => value.charAt(0).toUpperCase() + value.slice(1);
const severityColor = { critical: "red", warning: "amber", info: "neutral" };

function route(key: string, value: string) {
  const [path, query] = location.hash.split("?");
  const q = new URLSearchParams(query);
  if (value) q.set(key, value);
  else q.delete(key);
  q.delete("alert-page");
  return path + (q.size ? "?" + q : "");
}

function timestamp(value: string) {
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return "Unknown";
  return <time dateTime={value}>{date.toLocaleString()}</time>;
}

export function IncidentInbox({
  namespace, revision, delivery, provider = [], providerState, traceLink, refreshDelivery,
}: Props) {
  const [refresh, setRefresh] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  const params = new URLSearchParams(location.hash.split("?")[1]);
  const current = tabs.find((t) => t === params.get("inbox")) ?? "active";
  const cursor = params.get("after");
  const query = new URLSearchParams();
  if (namespace) query.set("namespace", namespace);
  if (cursor) query.set("continue", cursor);
  const result = useData<IncidentInboxResult>(
    "/api/v1/operations/incidents" + (query.size ? "?" + query : ""),
    revision + refresh,
  );
  const snapshot = result.error ? undefined : result.data;
  const incomplete = snapshot?.sources.filter((s) => s.state !== "available") ?? [];
  const supplied = provider.filter((r) => !namespace || r.affected.namespace === namespace);
  const rows = [...(snapshot?.items ?? []), ...supplied];
  const table = useRows<Incident>({
    name: "Alerts",
    rows: filterIncidents(rows, current),
    share: true,
    sharePage: true,
    queryPrefix: "alert",
    searchLabel: "Search alerts",
    placeholder: "Search alerts",
    collapseFacets: "drawer",
    fitRevision: result.sampled?.getTime(),
    facets: [
      { key: "severity", label: "Severity", all: "All severities", value: (r) => r.severity, display: title, options: Object.keys(severityColor) },
      { key: "namespace", label: "Alert namespace", all: "All namespaces", value: (r) => r.affected.namespace || "Cluster" },
      { key: "source", label: "Source", all: "All sources", value: (r) => r.source },
    ],
    columns: [
      {
        key: "name", label: "Resource", value: (r) => r.affected.name,
        render: ({ affected }) => (
          <div className="incident-cell">
            <strong>{affected.name}</strong>
            <span>{[affected.kind, affected.namespace].filter(Boolean).join(" · ")}</span>
          </div>
        ),
      },
      {
        key: "severity", label: "Severity", value: (r) => r.severity,
        render: (r) => (
          <div className="incident-cell">
            <span className={"status " + severityColor[r.severity]}><i />{title(r.severity)}</span>
            {r.state === "unknown" && <strong>Unknown status</strong>}
          </div>
        ),
      },
      { key: "reason", label: "Reason", value: (r) => r.reason },
      {
        key: "source", label: "Source", value: (r) => r.source,
        render: (r) => <div className="incident-cell">{r.source}<span>{supplied.includes(r) ? "Provider" : "Local snapshot"}</span></div>,
      },
      {
        key: "observed", label: "Last observed", value: (r) => r.lastObservedAt,
        render: (r) => timestamp(r.lastObservedAt),
      },
      {
        key: "first", label: "First observed", value: (r) => r.firstObservedAt || "",
        initiallyHidden: true, render: (r) => r.firstObservedAt ? timestamp(r.firstObservedAt) : "Unknown",
      },
      {
        key: "action", label: "Next action", value: (r) => r.nextAction,
        render: (r) => {
          const link = incidentLink(r.recoveryLink);
          const trace = incidentLink(traceLink?.(r.affected));
          return (
            <div className="incident-cell">
              {link ? <a href={link}>{r.nextAction}</a> : r.nextAction}
              {r.affected.kind === "Deployment" && r.affected.namespace && r.affected.uid && trace && (
                <a href={operationsLink("workloads", r.affected.namespace, {
                  itemKind:"Deployment", item:r.affected.name, uid:r.affected.uid, target:r.affected.namespace,
                })}>Application health</a>
              )}
              {trace && !link?.startsWith("#/application-trace?") && <a href={trace}>Trace application</a>}
            </div>
          );
        },
      },
    ],
  });

  function select(tab: IncidentTab) {
    location.hash = route("inbox", tab === "active" ? "" : tab);
    list.current?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[tabs.indexOf(tab)]?.focus();
  }

  const empty = current === "silenced"
    ? !providerState || providerState === "disabled" || providerState === "restricted"
      ? "Local checks cannot be silenced. Provider silences are unavailable for this session."
      : providerState === "available" ? "No silenced alerts." : "Silence status is unknown."
    : current === "resolved"
      ? "No confirmed recoveries in this session."
      : current === "recommendation" ? "No recommendations in this snapshot."
      : "No active alerts from the available checks.";
  return (
    <>
      <PageActions>
        <IconButton name="Refresh alerts" icon={<RefreshCw />} disabled={result.busy}
          onClick={() => {
            refreshDelivery?.();
            if (cursor) location.hash = route("after", "");
            else setRefresh((n) => n + 1);
          }} />
      </PageActions>
      <section className="panel incident-inbox" aria-label="Alert inbox" aria-busy={result.busy}>
        <div className="incident-tabs" role="tablist" aria-label="Alert views" ref={list}>
          {tabs.map((tab, i) => (
            <button key={tab} role="tab" aria-selected={current === tab}
              id={"alerts-" + tab} aria-controls="incident-list"
              tabIndex={current === tab ? 0 : -1} onClick={() => select(tab)}
              onKeyDown={(e) => {
                const target = { ArrowRight: (i + 1) % tabs.length, ArrowLeft: (i + tabs.length - 1) % tabs.length, Home: 0, End: tabs.length - 1 }[e.key];
                if (target === undefined) return;
                e.preventDefault();
                select(tabs[target]);
              }}>
              {incidentTabs[tab]} <span>{filterIncidents(rows, tab).length}</span>
            </button>
          ))}
        </div>
        <div className="incident-summary">
          {snapshot && <span>Snapshot at {timestamp(snapshot.observedAt)}. Local checks run on refresh. History is limited to this session.</span>}
          {!delivery && providerState && <span>Provider · {providerState}</span>}
          {!!incomplete.length && (
            <details>
              <summary><ChevronDown size={15} aria-hidden />Incomplete sources ({incomplete.length})</summary>
              <ul>
                {incomplete.map(({ source, namespace, state }) => (
                  <li key={source + "/" + namespace}>{[source, namespace, state].filter(Boolean).join(" · ")}</li>
                ))}
              </ul>
              Missing evidence cannot confirm recovery.
            </details>
          )}
          {(snapshot?.continue || cursor) && (
            <div className="incident-batches">
              Filters and counts apply to this batch.
              {cursor && <a href={route("after", "")}>First batch</a>}
              {snapshot?.continue && <a href={route("after", snapshot.continue)}>Next batch</a>}
            </div>
          )}
          {result.error && <p role="alert">
            {result.status === 403 ? "Access denied for this namespace." :
              result.status === 400 && cursor ? "The list changed. Refresh alerts to start again." :
              "Local checks unavailable. Refresh alerts to retry."}
          </p>}
          {!snapshot && result.busy && <span role="status">Checking for incidents…</span>}
        </div>
        <div role="tabpanel" id="incident-list" aria-labelledby={"alerts-" + current}>
          {(snapshot || supplied.length > 0) && <RowTable view={table}
            rowKey={(r) => (supplied.includes(r) ? "provider:" : "local:") + r.fingerprint}
            empty={empty} />}
        </div>
      </section>
      {delivery}
    </>
  );
}
