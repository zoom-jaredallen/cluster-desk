import { AlertTriangle, CheckCircle2, ChevronRight, CircleHelp, History, RefreshCw } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { TimelineLink, TimelineReference, TimelineObservation, WorkloadTimeline } from "./api/generated";
import { Drawer, Pair } from "./components";
import type { DeploymentSection } from "./deployment-workspace";
import { operationsLink } from "./resource-route";
import { useData } from "./use-data";
import { IconButton } from "./vm-tool-button";

type Props = {
  namespace: string;
  name: string;
  uid: string;
  full: boolean;
  historyWindow: string;
  setHistoryWindow: (next: string) => void;
  onHealth: (value: string) => void;
  go: (section: DeploymentSection, target?: TimelineReference) => void;
};
const labels = {
  logs: "Read Pod logs",
  rollout: "Rollout and recovery",
  network: "Inspect request path",
  configuration: "Review consumers",
  gitops: "GitOps",
  certificate: "Certificates",
  storage: "Volumes and claims",
  incidents: "Alerts",
};

function Link({ link, go }: { link: TimelineLink; go: Props["go"] }) {
  const { target: t, view, container } = link;
  if (view === "network" || view === "configuration")
    return (
      <button className="deployment-link" onClick={() => go(view === "network" ? "Network" : "Configuration", t)}>
        {labels[view]} · {t.name}
      </button>
    );
  const scope = t.namespace;
  const { name, uid, kind } = t;
  let url: string;
  switch (view) {
    case "logs":
      url = operationsLink("logs", scope, { scope, pod: name, uid, ...(container ? { container } : {}) });
      break;
    case "rollout":
      url = operationsLink("rollouts", scope, { scope, workload: name, kind, uid, tab: "history" });
      break;
    case "certificate":
      url = operationsLink("certificates", scope, { scope, certificate: name, uid });
      break;
    case "storage":
      url = operationsLink("storage", scope, { scope, claim: name, uid });
      break;
    default:
      url = operationsLink(view === "gitops" ? "gitops" : "alerts", scope, {
        target: scope, item: name, itemKind: kind, uid,
      });
  }
  return (
    <a href={url} title={t.kind + " · " + t.name}>
      {labels[view]}
    </a>
  );
}
const icons = { failed: AlertTriangle, healthy: CheckCircle2, change: History, unknown: CircleHelp };
const time = (value: string) =>
  new Date(value).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });

export function WorkloadHistory({
  namespace,
  name,
  uid,
  full,
  go,
  onHealth,
  historyWindow,
  setHistoryWindow,
}: Props) {
  const [revision, refresh] = useState(0);
  const [cursor, page] = useState("");
  const heading = useRef<HTMLHeadingElement>(null);
  function changePage(next: string) {
    heading.current?.focus();
    page(next);
  }
  const [selected, select] = useState<TimelineObservation>();
  const query = new URLSearchParams({ kind: "Deployment", name, uid, window: historyWindow, limit: "50" });
  if (full && cursor) query.set("continue", cursor);
  const result = useData<WorkloadTimeline>(
    "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/operations/timeline?" + query,
    revision,
    undefined,
    15000,
  );
  const data = !result.error && result.data?.target?.uid === uid ? result.data : undefined;
  const state = data?.health;
  useEffect(
    () =>
      onHealth(
        state
          ? { healthy: "Ready", unknown: "Unverified", degraded: "Degraded", scaledDown: "Scaled down" }[state]
          : "Unverified",
      ),
    [state, onHealth],
  );
  const gaps = data?.sources.filter((s) => s.state !== "complete") || [];
  function reload() {
    page("");
    select(undefined);
    refresh((n) => n + 1);
  }
  const jump = (section: DeploymentSection, target?: TimelineReference) => {
    select(undefined);
    go(section, target);
  };
  return (
    <>
      {data && (
        <div
          className={"deployment-notice ai-summary" + (data.health === "degraded" ? " deployment-warning" : "")}
        >
          {data.health === "degraded" ? (
            <AlertTriangle size={20} />
          ) : data.health === "healthy" ? (
            <CheckCircle2 size={20} />
          ) : (
            <CircleHelp size={20} />
          )}
          <div>
            <strong>{data.reason}</strong>
            <p>
              {
                {
                  healthy: "Healthy",
                  degraded: "Degraded",
                  unknown: "Health unverified",
                  scaledDown: "Scaled down",
                }[data.health]
              }{" "}
              · Observed {time(data.observedAt)}
              {gaps.length > 0 && " · Incomplete history"}
            </p>
          </div>
          {data.firstFailure && <Link link={data.firstFailure} go={jump} />}
        </div>
      )}
      <section className="panel deployment-panel ai-history">
        <div className="deployment-line">
          <h2 ref={heading} tabIndex={-1}>Change timeline</h2>
          <div className="work-buttons">
            <select
              aria-label="Timeline window"
              value={historyWindow}
              onChange={(e) => {
                setHistoryWindow(e.target.value);
                page("");
                select(undefined);
              }}
            >
              <option value="15m">Last 15 min</option>
              <option value="1h">Last hour</option>
              <option value="24h">Last 24 hours</option>
            </select>
            <IconButton name="Refresh health" disabled={result.busy} icon={<RefreshCw />} onClick={reload} />
          </div>
        </div>
        <div role="status">
          {result.busy ? "Checking health…" : data && full && (
            <small>{cursor ? "Older observations" : "Latest observations"} · {data.observations.length} shown</small>
          )}
        </div>
        {result.error ? (
          <p role="alert">{result.error}</p>
        ) : (
          result.data && !data && <p role="alert">Deployment identity changed. Select it again in Workloads.</p>
        )}
        {data && (
          <>
            <ol className="ai-events">
              {data.observations.slice(0, full ? 50 : 5).map((row) => {
                const Icon = icons[row.state];
                return (
                  <li key={row.id}>
                    <button onClick={() => select(row)}>
                      <time
                        title={row.occurredAt ? new Date(row.occurredAt).toLocaleString() : "Event time unknown"}
                      >
                        {row.occurredAt ? time(row.occurredAt) : "—"}
                      </time>
                      <span className={"ai-mark ai-" + row.state}>
                        <Icon size={15} />
                      </span>
                      <span>
                        <strong>{row.summary}</strong>
                        <small>
                          {row.target.name} · {row.source}
                        </small>
                      </span>
                      <ChevronRight size={15} />
                    </button>
                  </li>
                );
              })}
            </ol>
            {!data.observations.length && <p>No observations in this interval.</p>}
            <div className="deployment-line">
              <small>Local time · {new Date(data.observedAt).toLocaleDateString()}</small>
              {!full && (
                <button className="deployment-link" onClick={() => go("Timeline")}>
                  Inspect timeline
                </button>
              )}
              {full && cursor && <button onClick={() => changePage("")}>Latest observations</button>}
              {full && data.continue && <button onClick={() => changePage(data.continue!)}>Older observations</button>}
            </div>
            {!full && (
              <div className="ai-coverage work-buttons">
                {data.links
                  .filter((link) => link.view === "rollout" || link.view === "incidents")
                  .map((link, i) => (
                    <Link key={i} link={link} go={jump} />
                  ))}
              </div>
            )}
            {full && (
              <div className="work-buttons">
                {data.links.map((link, i) => (
                  <Link key={i} link={link} go={jump} />
                ))}
              </div>
            )}
            {full && (
              <section className="ai-coverage">
                <h3>Evidence sources</h3>
                {data.sources.map((s) => (
                  <p key={s.source}>
                    {s.source} · {s.state}
                    {s.reason && " · " + s.reason}
                  </p>
                ))}
                <p>Sequence alone cannot establish the cause of a failure.</p>
              </section>
            )}
          </>
        )}
        {selected && data && (
          <Drawer title={selected.summary} onClose={() => select(undefined)}>
            <Pair name={selected.target.kind}>{selected.target.name}</Pair>
            <Pair name="Source">{selected.source}</Pair>
            <Pair name="Occurred">
              {selected.occurredAt ? new Date(selected.occurredAt).toLocaleString() : "Unknown"}
            </Pair>
            <Pair name="Observed">{new Date(selected.observedAt).toLocaleString()}</Pair>
            {selected.changes?.map((change, i) => (
              <section className="ai-diff" key={i}>
                <h3>{change.field}</h3>
                <Pair name="Before">
                  <code>{change.before}</code>
                </Pair>
                <Pair name="After">
                  <code>{change.after}</code>
                </Pair>
              </section>
            ))}
            <div className="work-buttons">
              {selected.links.map((link, i) => (
                <Link key={i} link={link} go={jump} />
              ))}
            </div>
          </Drawer>
        )}
      </section>
    </>
  );
}
