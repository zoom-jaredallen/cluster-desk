import { traceLink } from "./operation-links";
import { useState, lazy, Suspense } from "react";
import {
  Globe,
  Archive,
  ExternalLink,
  RefreshCw,
  Settings2,
  Activity,
  ScrollText,
} from "lucide-react";
import { Pair } from "./components";
import { PodLogs } from "./pod-logs";
import type { ManagedItem, ManagedChange } from "./api/generated";

const Recovery = lazy(() => import("./application-recovery"));
const Publish = lazy(() => import("./application-publish"));
export function ApplicationWorkspace({
  item,
  ns,
  manager,
  install,
  edit,
  refresh,
  sampled,
}: {
  item: ManagedItem;
  ns: string;
  manager: string;
  install: (draft: ManagedChange) => void;
  edit: (item: ManagedItem, action: string) => void;
  refresh: () => void;
  sampled?: Date;
}) {
  const [tab, show] = useState("Overview");
  const r = item.runtime;
  const cfg = item.data;
  const usage = r?.usage;
  const small = cfg?.size === "small";
  const cpu = usage?.cpu === undefined ? undefined : usage.cpu * 1000;
  const memory =
    usage?.memory === undefined ? undefined : usage.memory / 1048576;
  const privateService = cfg?.service === "ClusterIP";
  const port = item.chart === "home-assistant" ? 8123 : 80;
  const route = r?.route;
  const host = route?.rules[0]?.host;
  const link =
    host &&
    r?.routeState === "addressed" &&
    !route?.withdrawing &&
    r.health === "Healthy" &&
    /^[a-z0-9.-]+$/.test(host)
      ? (route?.tls.some((t) => t.hosts.includes(host))
          ? "https://"
          : "http://") +
        host +
        "/"
      : "";
  const access =
    r?.address?.match(/^http:\/\/[a-z0-9.:[\]-]+\/$/i) &&
    !privateService &&
    item.chart === "nginx";
  return (
    <article className="release-page">
      <header>
        <div>
          <h2>{item.name}</h2>
          <span>
            {ns} · {item.chart} {item.version} · {manager}
          </span>
        </div>
        <div className="release-tools">
          {link && (
            <a href={link} target="_blank" rel="noopener noreferrer">
              Open application <ExternalLink size={15} />
            </a>
          )}
          {!link && access && (
            <a href={r?.address} target="_blank" rel="noopener noreferrer">
              Open application <ExternalLink size={15} />
            </a>
          )}
          {item.actions.includes("update") && (
            <button onClick={() => edit(item, "update")}>
              <Settings2 size={16} />
              Edit settings
            </button>
          )}
          <button
            aria-label="Refresh application"
            title="Refresh application"
            onClick={refresh}
          >
            <RefreshCw size={16} />
          </button>
        </div>
      </header>
      <div
        className="marketplace-views"
        role="group"
        aria-label="Application views"
      >
        {[
          ["Overview", Activity],
          ["Publishing", Globe],
          ["Backups", Archive],
          ["Logs", ScrollText],
          ["Configuration", Settings2],
        ].map(([text, Icon]) => (
          <button
            key={String(text)}
            aria-pressed={tab === text}
            onClick={() => show(String(text))}
          >
            <Icon size={16} aria-hidden />
            {String(text)}
          </button>
        ))}
      </div>
      {tab === "Overview" ? (
        <div className="release-grid">
          <section>
            <h3>Workload health</h3>
            {(route?.uid || (r?.pod && r.podUID)) && (
              <a href={traceLink(route?.uid
                ? { ...route, kind: "Ingress" }
                : { namespace: ns, kind: "Pod", name: r?.pod ?? "", uid: r?.podUID })}>Trace application</a>
            )}
            <Pair name="Runtime">
              <span className="release-health" data-health={r?.health}>
                {r?.health ?? "Unknown"}
              </span>
            </Pair>
            {r?.reason && <p role="status">{r.reason}</p>}
            <Pair name={manager + " release"}>{item.status}</Pair>
            <Pair name="Pod">{r?.pod ?? "Awaiting pod"}</Pair>
            <Pair name="Node">{r?.node || "Unassigned"}</Pair>
            <Pair name="Restarts">{r?.restarts ?? "—"}</Pair>
          </section>
          <section>
            <h3>Resource usage</h3>
            {[
              {
                title: "CPU",
                value: cpu,
                request: small ? 100 : 500,
                unit: "mCPU",
              },
              {
                title: "Memory",
                value: memory,
                request: small ? 128 : 1024,
                unit: "MiB",
              },
            ].map(({ title, value, request, unit }) => (
              <div className="release-meter" key={title}>
                <Pair name={title}>
                  {value === undefined
                    ? "Unavailable"
                    : Number(value.toFixed(1)) + " " + unit}
                </Pair>
                {value !== undefined && (
                  <progress
                    max={request}
                    value={Math.min(value, request)}
                    aria-label={title + " relative to request"}
                  />
                )}
                <small>
                  {request} {unit} requested
                  {value !== undefined && value > request
                    ? " · Above request"
                    : ""}
                </small>
              </div>
            ))}
            <p>
              {usage
                ? "Sampled " +
                  new Date(usage.timestamp).toLocaleTimeString() +
                  " · " +
                  r?.metricsState
                : "Waiting for a current Metrics Server sample."}
            </p>
          </section>
          <section>
            <h3>Access</h3>
            <Pair name="Service">{cfg?.service}</Pair>
            <Pair name="Cluster DNS">
              {item.name}.{ns}.svc
            </Pair>
            <Pair name="Web port">{port}</Pair>
            {item.chart === "pihole" && (
              <Pair name="DNS port">53 TCP and UDP</Pair>
            )}
            <p>
              {host
                ? "Traefik · " + host
                : privateService
                  ? "Internal service. Use a private connection to reach it from your browser."
                  : r?.address || "No verified external address yet."}
            </p>
            <button onClick={() => show("Publishing")}>
              {host ? "Manage route" : "Publish application"}
            </button>
          </section>
        </div>
      ) : tab === "Backups" ? (
        <Suspense fallback={<p>Loading backups…</p>}>
          <Recovery ns={ns} item={item} install={install} />
        </Suspense>
      ) : tab === "Publishing" ? (
        <Suspense fallback={<p role="status">Loading publishing controls…</p>}>
          <Publish item={item} ns={ns} refresh={refresh} />
        </Suspense>
      ) : tab === "Logs" ? (
        <section>
          <h3>Pod logs</h3>
          {r?.pod ? (
            <>
              <p>{r.pod}</p>
              <PodLogs
                key={r.podUID}
                namespace={ns}
                name={r.pod}
                containers={item.chart ?? ""}
              />
            </>
          ) : (
            <p>No verified pod available for logs.</p>
          )}
        </section>
      ) : (
        <section>
          <h3>Release settings</h3>
          <Pair name="Chart">
            {item.chart} {item.version}
          </Pair>
          <Pair name="Running image">{r?.image || "Unavailable"}</Pair>
          <Pair name="Requests">
            {small ? "100 mCPU · 128 MiB" : "500 mCPU · 1 GiB"}
          </Pair>
          <Pair name="Service">{cfg?.service}</Pair>
          <Pair name="Volume">{cfg?.claim ?? "Stateless"}</Pair>
          {cfg?.secret && <Pair name="Password Secret">{cfg.secret}</Pair>}
          <div className="release-tools">
            {item.actions.includes("rollback") && (
              <button onClick={() => edit(item, "rollback")}>
                Roll back to {item.history?.[0]}
              </button>
            )}
            {item.actions.includes("delete") && (
              <button className="danger" onClick={() => edit(item, "delete")}>
                Remove release
              </button>
            )}
          </div>
        </section>
      )}
      <p className="hint">
        Checked {sampled?.toLocaleTimeString()} · Refreshes every 20 seconds
        while visible
      </p>
    </article>
  );
}
