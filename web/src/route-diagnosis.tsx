import { useEffect, useRef, useState } from "react";
import { AlertTriangle, Box, CircleHelp, Globe, Lock, Network, RefreshCw, Server, Shield } from "lucide-react";
import type {
  TimelineReference,
  RouteDiagnosis as Diagnosis,
  RouteCheckOption,
  RouteCheckResult,
} from "./api/generated";
import { requestJSON } from "./json-request";
import { useData } from "./use-data";
import { IconButton } from "./vm-tool-button";

const stages = {
  dns: ["DNS", Globe],
  tls: ["TLS", Lock],
  ingress: ["Ingress", Network],
  loadBalancer: ["Load balancer", Server],
  service: ["Service", Server],
  endpoint: ["Endpoints", Network],
  pod: ["Pods", Box],
  policy: ["Network policy", Shield],
} as const;
const outcomes = {
  response: "Expected response",
  status: "Unexpected status",
  tls: "TLS verification",
  dns: "DNS resolution",
  marker: "Unexpected content",
  timeout: "Timeout",
  connection: "Connection failed",
  redirect: "Redirect refused",
  unavailable: "Unavailable",
};
function Check({ option, root, pathId }: { option: RouteCheckOption; root: string; pathId: string }) {
  const [result, set] = useState<RouteCheckResult>();
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  async function run() {
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    wait(true);
    fail("");
    set(undefined);
    try {
      const data = await requestJSON<RouteCheckResult>(root + "route-checks", {
        method: "POST",
        signal: controller.signal,
        body: { selection: option.selection, vantage: option.id },
        failure: (_status, message) => new Error(message || "Target unavailable. Refresh paths."),
      });
      if (data.pathId !== pathId || data.vantage !== option.id || data.location !== option.location)
        throw new Error("Path changed. Refresh paths.");
      set(data);
    } catch (e) {
      if (controller.signal.aborted) return;
      fail(e instanceof Error ? e.message : "Could not check this path.");
    } finally {
      request.current = null;
      if (!controller.signal.aborted) wait(false);
    }
  }
  return (
    <div className="ai-check">
      <div className="deployment-line">
        <strong>{option.label}</strong>
        <button disabled={busy} onClick={() => void run()}>
          {result ? "Retest " : "Test "}
          {option.location === "internal" ? "internal" : "Ingress"}
        </button>
      </div>
      {error && <p role="alert">{error}</p>}
      <p role="status">
        {busy ? (
          "Testing…"
        ) : result ? (
          <>
            <b className={result.status === "passed" ? "ai-ok" : "ai-attention"}>
              {{ passed: "Passed", failed: "Failed", unknown: "Unverified" }[result.status]}
            </b>{" "}
            · {outcomes[result.outcome]} {result.httpStatus} · {result.elapsedMs} ms
            <small>{new Date(result.observedAt).toLocaleString()}</small>
          </>
        ) : (
          "Unverified"
        )}
      </p>
    </div>
  );
}

export function RouteDiagnosis({
  namespace,
  name,
  uid,
  focus,
  inventoryRevision,
}: {
  namespace: string;
  name: string;
  uid: string;
  focus?: TimelineReference;
  inventoryRevision: number;
}) {
  const [localRevision, refresh] = useState(0);
  const revision = localRevision + inventoryRevision;
  const [selected, choose] = useState("");
  const root = "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/operations/";
  const result = useData<Diagnosis>(
    root + "route-diagnosis?" + new URLSearchParams({ kind: "Deployment", name, uid }),
    revision,
    undefined,
    15000,
  );
  const data = result.data?.root?.uid === uid && !result.error && !result.busy ? result.data : undefined;
  const specific = focus && ["Ingress", "Service"].includes(focus.kind);
  const related = data?.paths.find((path) =>
    path.hops.some((h) => h.resource?.uid === focus?.uid && h.resource?.kind === focus?.kind),
  );
  const route = selected
    ? data?.paths.find((p) => p.id === selected)
    : specific ? related : data?.paths.find((p) => p.firstFailure) || data?.paths[0];
  return (
    <section className="panel deployment-panel ai-routes">
      <div className="deployment-line">
        <h2>Request path</h2>
        <div className="work-buttons">
          {data && data.paths.length > 0 && (
            <select aria-label="Request path" value={route?.id || ""} onChange={(e) => choose(e.target.value)}>
              {!route && <option disabled value="">Choose a current path</option>}
              {data.paths.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.label} · {p.health}
                </option>
              ))}
            </select>
          )}
          <IconButton
            name="Refresh paths"
            icon={<RefreshCw />}
            disabled={result.busy}
            onClick={() => refresh((n) => n + 1)}
          />
        </div>
      </div>
      {result.busy && <p role="status">Reading network evidence…</p>}
      {result.error && <p role="alert">{result.error}</p>}
      {result.data && !result.error && !result.busy && !data && (
        <p role="alert">Deployment identity changed. Return to Workloads.</p>
      )}
      {data && (
        <>
          {data.state === "partial" && <p>Partial visibility. Some paths may be missing.</p>}
          {data.warnings.map((w, i) => (
            <p key={i}>{w}</p>
          ))}
          {!route && selected ? (
            <p role="status">The selected path is unavailable. Refresh paths or choose another path.</p>
          ) : !route ? (
            <p>
              {specific
                ? "The linked resource is no longer on a verified path. Choose a current path."
                : "No matching paths found. Review network access below."}
            </p>
          ) : (
            <div className="ai-route-body" key={route.id + ":" + revision}>
              <div>
                <div
                  className={"deployment-notice ai-summary" + (route.firstFailure ? " deployment-warning" : "")}
                >
                  {route.firstFailure ? <AlertTriangle size={18} /> : <Network size={18} />}
                  <div>
                    <strong>{route.reason}</strong>
                    <p>
                      {route.protocol} · {route.label} · Observed {new Date(data.observedAt).toLocaleTimeString()}
                    </p>
                  </div>
                </div>
                <ol className="ai-hops">
                  {route.hops.map((h, i) => {
                    const [label, Icon] = stages[h.kind];
                    return (
                      <li key={i}>
                        <span className={"ai-mark ai-" + h.state}>
                          {h.state === "unknown" ? <CircleHelp size={16} /> : <Icon size={16} />}
                        </span>
                        <div>
                          <strong>
                            {label}
                            {h.resource && " · " + h.resource.name}
                          </strong>
                          <small>{h.detail}</small>
                        </div>
                        <span>
                          {h.state === "scaledDown" ? "Scaled down" : h.state}
                          <small>{h.evidence}</small>
                        </span>
                      </li>
                    );
                  })}
                </ol>
                <button className="deployment-link" onClick={() => document.getElementById("publishing")?.focus()}>
                  Review Services and Ingresses
                </button>
              </div>
              <div>
                <h3>Connection tests</h3>
                <p>Requests originate from Cluster Desk. Refresh the path and retest after a repair.</p>
                {(["internal", "external"] as const).map((location) => {
                  const options = route.checks.filter((c) => c.location === location);
                  return (
                    <section key={location} className="ai-location">
                      <h3>{location === "internal" ? "Internal Service" : "Public Ingress"}</h3>
                      {options.length ? (
                        options.map((option) => (
                          <Check
                            key={option.id + option.selection}
                            option={option}
                            root={root}
                            pathId={route.id}
                          />
                        ))
                      ) : (
                        <p>Unverified · No approved check available</p>
                      )}
                    </section>
                  );
                })}
                <section className="ai-location">
                  <h3>External client</h3>
                  <p>Unverified · Test from outside the cluster to confirm public access.</p>
                </section>
              </div>
            </div>
          )}
        </>
      )}
    </section>
  );
}
