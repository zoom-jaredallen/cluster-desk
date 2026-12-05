import { zoneFor } from "./certificate-health-model";
import {
  ArrowRight,
  CircleAlert,
  Clock3,
  Download,
  GitBranch,
  Search,
} from "lucide-react";
import { useEffect, useState } from "react";
import type {
  Certificate,
  PKILog,
  PKILogs,
  PKIRecord,
  PKIReport,
} from "./api/generated";
import {
  CertificateChange,
  PKIWarnings,
  requestTarget,
} from "./certificate-changes";
import {
  certificateBack,
  certificateIssuerLink,
  certificateLink,
  certificateParams,
  certificateRequestLink,
  certificateTab,
  certificateURL,
  downloadCertificateFile,
  timestamp,
} from "./certificate-navigation";
import { PageActions, Pair, Status } from "./components";
import { namespaced } from "./model";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";

type WriteAccess = (ns: string) => boolean;

export function CertificateTime({ value }: { value?: string }) {
  return value && Number.isFinite(timestamp(value)) ? (
    <time dateTime={value} title={new Date(value).toISOString()}>
      {new Date(value).toLocaleString("en-GB", {
        day: "numeric",
        month: "short",
        year: "numeric",
        hour: "2-digit",
        minute: "2-digit",
        timeZone: zoneFor(new URLSearchParams(location.hash.split("?")[1])),
        timeZoneName: "short",
      })}
    </time>
  ) : (
    <>—</>
  );
}

const recordKey = (row: PKIRecord) =>
  row.uid || [row.kind, row.namespace, row.name].join("/");
const recordState = (row: PKIRecord) =>
  row.kind === "CertificateRequest" && row.state === "Pending"
    ? "Pending approval"
    : row.state || "Unknown";

function RecordDescription({ record: row }: { record: PKIRecord }) {
  return (
    <>
      {row.dnsName && <span>{row.dnsName}</span>}
      {row.solver && <span>{row.solver}</span>}
      {row.reason && <span>{row.reason}</span>}
      {row.detail && <span>{row.detail}</span>}
    </>
  );
}

function RequestSigner({ request }: { request: PKIRecord }) {
  return request.issuer ? (
    <a
      href={certificateIssuerLink(
        {
          name: request.issuer,
          kind: request.issuerKind || "Issuer",
          group: "cert-manager.io",
        },
        request.namespace,
      )}
    >
      {request.issuer}
    </a>
  ) : (
    <>—</>
  );
}

function TraceStep({
  record: row,
  children,
}: {
  record: PKIRecord;
  children?: React.ReactNode;
}) {
  return (
    <li className="certificate-trace-step">
      <div className="certificate-trace-heading">
        <div>
          <small>
            {row.kind}
            {row.revision ? " · Revision " + row.revision : ""}
          </small>
          <strong>
            {row.kind === "CertificateRequest" ? (
              <a href={certificateRequestLink(row)}>{row.name}</a>
            ) : (
              row.name
            )}
          </strong>
        </div>
        <Status value={recordState(row)} />
      </div>
      <div className="certificate-record-detail">
        <RecordDescription record={row} />
      </div>
      {children}
    </li>
  );
}

export function CertificateIssuance({
  certificate: c,
  report,
  openLogs,
}: {
  certificate: Certificate;
  report: PKIReport;
  openLogs: string;
}) {
  const requests = report.items
    .filter((item) => item.kind === "CertificateRequest")
    .sort(
      (a, b) =>
        (b.revision || 0) - (a.revision || 0) ||
        (timestamp(b.time) || 0) - (timestamp(a.time) || 0),
    );
  const latest = requests[0];
  const active = c.revision
    ? requests.filter((item) => (item.revision || 0) >= c.revision!)
    : requests;
  const shown = active.length ? active : requests.slice(0, 1);
  const orders = report.items.filter((item) => item.kind === "Order");
  const challenges = report.items.filter((item) => item.kind === "Challenge");
  const events = report.items
    .filter((item) => item.kind === "Event")
    .sort((a, b) => (timestamp(b.time) || 0) - (timestamp(a.time) || 0));
  const affected = events.find((row) => row.state === "Warning");
  const activeNames = new Set(shown.map((row) => row.name));
  for (const row of orders)
    if (row.parent && activeNames.has(row.parent)) activeNames.add(row.name);
  const blocked = challenges.find(
    (row) =>
      row.parent &&
      activeNames.has(row.parent) &&
      row.state !== "valid" &&
      row.detail,
  );
  const delivery = report.items.find((row) => row.kind === "Secret");
  return (
    <>
      <PKIWarnings items={report.warnings} />
      <div className="certificate-split">
        <section className="panel certificate-panel">
          <h2>Issuance path</h2>
          <ol className="certificate-trace">
            <TraceStep
              record={{
                kind: "Certificate",
                name: c.name,
                namespace: c.namespace,
                state: c.status === "ready" ? "Ready" : "Reconciling",
                revision: c.revision,
              }}
            />
            {shown.map((request) => (
              <TraceStep key={recordKey(request)} record={request}>
                {orders.some((order) => order.parent === request.name) && (
                  <ol className="certificate-trace">
                    {orders
                      .filter((order) => order.parent === request.name)
                      .map((order) => (
                        <TraceStep key={recordKey(order)} record={order}>
                          {challenges.some(
                            (challenge) => challenge.parent === order.name,
                          ) && (
                            <ol className="certificate-trace">
                              {challenges
                                .filter(
                                  (challenge) =>
                                    challenge.parent === order.name,
                                )
                                .map((challenge) => (
                                  <TraceStep
                                    key={recordKey(challenge)}
                                    record={challenge}
                                  />
                                ))}
                            </ol>
                          )}
                        </TraceStep>
                      ))}
                  </ol>
                )}
              </TraceStep>
            ))}
            {delivery && <TraceStep record={delivery} />}
          </ol>
          {!requests.length && (
            <p className="certificate-muted">
              No related requests are visible. A new request can take time to
              appear and older requests may have been pruned.
            </p>
          )}
          {!delivery && (
            <p className="certificate-muted">
              TLS Secret delivery awaits public leaf inspection.
            </p>
          )}
          <a className="certificate-button" href={openLogs}>
            Inspect related logs <ArrowRight size={15} aria-hidden />
          </a>
        </section>
        <div className="certificate-stack">
          {(blocked || affected) && (
            <section className="panel certificate-panel">
              <h2>
                {blocked
                  ? (blocked.solver || "ACME") + " validation"
                  : "Latest warning"}
              </h2>
              {blocked?.dnsName && <Pair name="Domain">{blocked.dnsName}</Pair>}
              <Pair name="State">
                <Status value={(blocked || affected)?.state || "Unknown"} />
              </Pair>
              <div className="certificate-record-detail">
                {(blocked || affected) && (
                  <RecordDescription record={(blocked || affected)!} />
                )}
              </div>
            </section>
          )}
          <section className="panel certificate-panel">
            <h2>Request decision</h2>
            {latest ? (
              <>
                <Pair name="Latest request">
                  <a href={certificateRequestLink(latest)}>{latest.name}</a>
                </Pair>
                <Pair name="State">
                  <Status value={recordState(latest)} />
                </Pair>
                <Pair name="Signer">
                  <RequestSigner request={latest} />
                </Pair>
              </>
            ) : (
              <p className="certificate-muted">
                No visible CertificateRequest.
              </p>
            )}
          </section>
          <section className="panel certificate-panel">
            <h2>Related events</h2>
            <Timeline items={events.slice(0, 6)} />
          </section>
        </div>
      </div>
    </>
  );
}

function Timeline({ items }: { items: PKIRecord[] }) {
  if (!items.length)
    return (
      <p className="certificate-muted">No retained records are visible.</p>
    );
  return (
    <ol className="certificate-timeline">
      {items.map((row) => (
        <li key={recordKey(row)}>
          {row.kind === "Event" && row.state === "Warning" ? (
            <CircleAlert size={16} aria-hidden />
          ) : (
            <Clock3 size={16} aria-hidden />
          )}
          <div>
            <strong>{row.reason || row.kind}</strong>
            <small>
              <CertificateTime value={row.time} />
              {row.revision ? " · Revision " + row.revision : ""}
            </small>
            <p>
              {row.kind === "CertificateRequest" ? (
                <a href={certificateRequestLink(row)}>{row.name}</a>
              ) : (
                row.parent || row.name
              )}{" "}
              · {recordState(row)}
            </p>
            {row.detail && <small>{row.detail}</small>}
          </div>
        </li>
      ))}
    </ol>
  );
}

export function CertificateHistory({
  report,
  namespace,
}: {
  report: PKIReport;
  namespace: string;
}) {
  const items = report.items
    .filter((row) =>
      ["CertificateRequest", "Event", "Activity"].includes(row.kind),
    )
    .sort((a, b) => (timestamp(b.time) || 0) - (timestamp(a.time) || 0));
  return (
    <section className="panel certificate-panel">
      <h2>Issuance history</h2>
      <p className="certificate-muted">
        Kubernetes may prune older CertificateRequests and events. This view
        shows the records still visible to you.
      </p>
      <PKIWarnings items={report.warnings} />
      <Timeline items={items} />
      <a href={"#/activity" + namespaced(namespace)}>Open Activity</a>
    </section>
  );
}

export function CertificateRequests({
  namespace,
  revision,
  canWrite,
  canSubmit,
}: {
  namespace: string;
  revision: number;
  canWrite: WriteAccess;
  canSubmit: boolean;
}) {
  const p = certificateParams();
  const selected = p.get("request") || "";
  const requestNamespace = p.get("requestNamespace") || namespace;
  const creating = p.get("create") === "csr";
  const scope = selected ? requestNamespace : namespace;
  const [tick, setTick] = useState(0);
  const [action, setAction] = useState<"approve" | "deny">();
  const [message, setMessage] = useState("");
  const data = useData<PKIReport>(
    creating ? "" : "/api/v1/pki/requests" + namespaced(scope),
    revision + tick,
  );
  const rows = useRows<PKIRecord>({
    name: "CertificateRequests",
    rows: data.data?.items || [],
    searchLabel: "Search requests",
    placeholder: "Search requests, issuers or names",
    share: true,
    queryPrefix: "requests",
    initialOrder: "created:desc",
    extra: (r) => [r.namespace, r.certificate, r.dnsName, r.detail],
    facets: [
      {
        key: "state",
        label: "Request state",
        all: "All request states",
        value: recordState,
      },
    ],
    columns: [
      {
        key: "name",
        label: "CertificateRequest",
        value: (r) => r.name,
        render: (r) => (
          <>
            <a href={certificateRequestLink(r)}>{r.name}</a>
            <small>{r.namespace}</small>
          </>
        ),
      },
      {
        key: "state",
        label: "Result",
        value: recordState,
        render: (r) => <Status value={recordState(r)} />,
      },
      {
        key: "issuer",
        label: "Signer",
        value: (r) => r.issuer,
        render: (r) => <RequestSigner request={r} />,
      },
      {
        key: "cert",
        label: "Certificate",
        value: (r) => r.certificate,
        render: (r) =>
          r.certificate ? (
            <a href={certificateLink(r.namespace, r.certificate, "issuance")}>
              {r.certificate}
            </a>
          ) : (
            "Standalone request"
          ),
      },
      {
        key: "created",
        label: "Created",
        value: (r) => r.time,
        sort: (r) => timestamp(r.time),
        render: (r) => <CertificateTime value={r.time} />,
      },
    ],
  });
  if (creating && (!canSubmit || !canWrite(namespace)))
    return (
      <section className="panel empty" role="alert">
        Signing request submission requires cluster-wide administration and
        write access to the selected namespace.
      </section>
    );
  if (creating)
    return (
      <CertificateChange
        action="submit"
        namespace={namespace}
        close={() => {
          location.hash = certificateBack();
        }}
        accepted={(ns, name) => {
          location.hash = certificateRequestLink({
            namespace: ns,
            name,
            kind: "CertificateRequest",
            state: "",
          });
        }}
        writable={canWrite}
        fullPage
      />
    );
  if (!data.data)
    return (
      <section className="panel empty" role={data.error ? "alert" : "status"}>
        {data.error || "Loading CertificateRequests…"}
      </section>
    );
  if (selected) {
    const request = data.data.items.find(
      (row) => row.name === selected && row.namespace === requestNamespace,
    );
    if (!request)
      return (
        <section className="panel certificate-panel">
          <h2>{selected}</h2>
          <p role="status">
            This request is outside the visible inventory or has been removed.
          </p>
          <PKIWarnings items={data.data.warnings} />
        </section>
      );
    const canDecide =
      request.canDecide &&
      request.uid &&
      request.resourceVersion &&
      canWrite(request.namespace);
    return (
      <>
        {canDecide && (
          <PageActions>
            <button type="button" onClick={() => setAction("deny")}>
              Deny request
            </button>
            <button
              className="primary"
              type="button"
              onClick={() => setAction("approve")}
            >
              Approve request
            </button>
          </PageActions>
        )}
        {message && (
          <p role="status" className="certificate-notice">
            {message}
          </p>
        )}
        <div className="certificate-split">
          <section className="panel certificate-panel">
            <h2>{request.name}</h2>
            <Pair name="Namespace">{request.namespace}</Pair>
            <Pair name="Signer">
              <RequestSigner request={request} />
            </Pair>
            <Pair name="Requested">
              <CertificateTime value={request.time} />
            </Pair>
            {request.certificate && (
              <Pair name="Certificate">
                <a
                  href={certificateLink(
                    request.namespace,
                    request.certificate,
                    "issuance",
                  )}
                >
                  {request.certificate}
                </a>
              </Pair>
            )}
            {request.revision && (
              <Pair name="Revision">{request.revision}</Pair>
            )}
            <div className="certificate-record-detail">
              <RecordDescription record={request} />
            </div>
          </section>
          <section className="panel certificate-panel">
            <h2>Request decision</h2>
            <Pair name="State">
              <Status value={recordState(request)} />
            </Pair>
            <p className="certificate-muted">
              {canDecide
                ? "Verify the signing request and its intended use before deciding."
                : "The configured approver and signer determine how this request proceeds."}{" "}
              An approval or denial is final.
            </p>
            <PKIWarnings items={data.data.warnings} />
          </section>
        </div>
        {action && canDecide && (
          <CertificateChange
            action={action}
            namespace={request.namespace}
            target={requestTarget(request)}
            writable={canWrite}
            close={() => setAction(undefined)}
            accepted={(_ns, _name, result) => {
              setAction(undefined);
              setMessage(result.summary);
              setTick((n) => n + 1);
            }}
          >
            <Pair name="Signer">
              <RequestSigner request={request} />
            </Pair>
            <div className="certificate-record-detail">
              <RecordDescription record={request} />
            </div>
          </CertificateChange>
        )}
      </>
    );
  }
  const query = new URLSearchParams(certificateTab("requests").split("?")[1]);
  query.set("create", "csr");
  return (
    <>
      {canSubmit && canWrite(namespace) && (
        <PageActions>
          <a className="primary" href={certificateURL(query)}>
            Submit signing request
          </a>
        </PageActions>
      )}
      <section className="panel certificates-directory">
        <PKIWarnings items={data.data.warnings} />
        <RowTable
          view={rows}
          rowKey={recordKey}
          empty="No CertificateRequests in this scope."
        />
      </section>
    </>
  );
}

function logSeverity(log: PKILog) {
  if (
    /^(?:E\d{4}\s|\s*(?:error|fatal)\b)|\blevel=(?:error|fatal)\b/i.test(
      log.text,
    )
  )
    return "Error";
  if (/^(?:W\d{4}\s|\s*warn(?:ing)?\b)|\blevel=warn(?:ing)?\b/i.test(log.text))
    return "Warning";
  if (/^(?:I\d{4}\s|\s*info\b)|\blevel=info\b/i.test(log.text)) return "Info";
  return "Unclassified";
}

export function CertificateLogs({
  certificate,
  revision,
  allowed,
}: {
  certificate?: Certificate;
  revision: number;
  allowed: boolean;
}) {
  const [load, setLoad] = useState(false);
  const [live, setLive] = useState(false);
  const [tick, refresh] = useState(0);
  const [component, setComponent] = useState("controller");
  const [minutes, setMinutes] = useState("15");
  const [previous, setPrevious] = useState(false);
  const [severity, setSeverity] = useState("");
  const [query, setQuery] = useState("");
  const p = new URLSearchParams({
    component,
    minutes,
    previous: String(previous),
  });
  if (certificate) {
    p.set("namespace", certificate.namespace);
    p.set("certificate", certificate.name);
  }
  const result = useData<PKILogs>(
    allowed && load ? "/api/v1/pki/logs?" + p : "",
    revision + tick,
  );
  useEffect(() => {
    if (!load || !live || result.error || !allowed) return;
    const timer = window.setInterval(() => {
      if (!document.hidden) refresh((n) => n + 1);
    }, 15_000);
    return () => clearInterval(timer);
  }, [allowed, live, load, result.error]);

  const rows = (result.data?.items || []).filter(
    (log) =>
      (!severity || logSeverity(log) === severity) &&
      [log.text, log.pod, log.time]
        .join(" ")
        .toLowerCase()
        .includes(query.toLowerCase()),
  );
  return (
    <section className="panel certificate-panel">
      <h2>{certificate ? "Related controller logs" : "Component logs"}</h2>
      <p className="certificate-muted">
        {certificate
          ? "Matched by certificate name and namespace. Check exact object identity in the issuance trace."
          : "Logs can include every namespace. Cluster-wide administration and Kubernetes pod log access are required."}
      </p>
      {!allowed ? (
        <p role="status">
          Cluster-wide administration is required to read cert-manager logs.
        </p>
      ) : (
        <>
          <div className="toolbar certificate-log-tools">
            <label className="certificate-control">
              <span>Component</span>
              <select
                aria-label="Component"
                value={component}
                onChange={(e) => setComponent(e.target.value)}
              >
                <option value="controller">Controller</option>
                <option value="webhook">Webhook</option>
                <option value="cainjector">CA injector</option>
              </select>
            </label>
            <label className="certificate-control">
              <span>Time window</span>
              <select
                aria-label="Time window"
                value={minutes}
                onChange={(e) => setMinutes(e.target.value)}
              >
                <option value="5">Last 5 minutes</option>
                <option value="15">Last 15 minutes</option>
                <option value="60">Last hour</option>
                <option value="1440">Last day</option>
              </select>
            </label>
            <label className="certificate-control">
              <span>Container</span>
              <select
                aria-label="Container"
                value={String(previous)}
                onChange={(e) => setPrevious(e.target.value === "true")}
              >
                <option value="false">Current</option>
                <option value="true">Previous</option>
              </select>
            </label>
            <label className="certificate-control">
              <span>Level</span>
              <select
                aria-label="Level"
                value={severity}
                onChange={(e) => setSeverity(e.target.value)}
              >
                <option value="">All levels</option>
                <option>Error</option>
                <option>Warning</option>
                <option>Info</option>
                <option>Unclassified</option>
              </select>
            </label>
            <label className="search">
              <Search size={15} aria-hidden />
              <input
                type="search"
                aria-label="Search these lines"
                placeholder="Search these lines"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </label>
          </div>
          <div className="certificate-action-row">
            <button
              type="button"
              className={load ? "" : "primary"}
              disabled={result.busy}
              onClick={() => {
                setLoad(true);
                refresh((n) => n + 1);
              }}
            >
              {load ? "Refresh logs" : "Load logs"}
            </button>
            {load && (
              <button
                type="button"
                onClick={() => {
                  setLive(!live);
                  if (!live) refresh((n) => n + 1);
                }}
              >
                {live ? "Pause refresh" : "Resume live refresh"}
              </button>
            )}
            {load && (
              <button
                type="button"
                disabled={!rows.length}
                onClick={() =>
                  downloadCertificateFile(
                    "cert-manager-" + component + ".log",
                    "text/plain;charset=utf-8",
                    rows
                      .map((log) => [log.time, log.pod, log.text].join(" "))
                      .join("\n") + "\n",
                  )
                }
              >
                <Download size={15} aria-hidden /> Download redacted logs
              </button>
            )}
          </div>
          {load && (
            <>
              {result.error && (
                <p className="error" role="alert">
                  {result.error}
                </p>
              )}
              <PKIWarnings items={result.data?.warnings} />
              {!result.error && (
                <p className="certificate-muted" role="status">
                  {result.busy
                    ? "Loading log excerpt…"
                    : rows.length + " matching lines · UTC"}
                  {result.sampled &&
                    " · Read " + result.sampled.toLocaleTimeString()}
                </p>
              )}
              {rows.length > 0 && (
                <div
                  className="certificate-log-lines"
                  role="region"
                  aria-label="Redacted log excerpt"
                  tabIndex={0}
                >
                  {rows.map((log, i) => (
                    <div key={log.pod + log.time + i}>
                      <time dateTime={log.time}>{log.time}</time>{" "}
                      <strong>{logSeverity(log)}</strong> <span>{log.pod}</span>{" "}
                      {log.text}
                    </div>
                  ))}
                </div>
              )}
            </>
          )}
        </>
      )}
    </section>
  );
}

export function CertificateDiagnostics({
  namespace,
  revision,
  logAccess,
}: {
  namespace: string;
  revision: number;
  logAccess: boolean;
}) {
  const data = useData<PKIReport>("/api/v1/pki/diagnostics", revision);
  const components = data.data?.items.filter((row) => row.kind !== "API") || [];
  const apis = data.data?.items.filter((row) => row.kind === "API") || [];
  return (
    <div className="certificate-split certificate-diagnostics">
      <CertificateLogs revision={revision} allowed={logAccess} />
      <div className="certificate-stack">
        <section className="panel certificate-panel">
          <h2>Installation</h2>
          {data.busy && !data.data && (
            <p role="status">Checking cert-manager installation…</p>
          )}
          {data.error && (
            <p className="error" role="alert">
              {data.error}
            </p>
          )}
          {data.data && (
            <>
              <PKIWarnings items={data.data.warnings} />
              {!components.length && (
                <p className="certificate-muted">
                  No cert-manager deployments are visible in the configured
                  installation namespace.
                </p>
              )}
              {components.map((row) => (
                <Pair key={recordKey(row)} name={row.name}>
                  <Status value={row.state} />
                  <small>
                    {row.namespace} · {row.detail}
                  </small>
                </Pair>
              ))}
              {apis.length > 0 && (
                <details className="certificate-form-settings">
                  <summary>Served APIs</summary>
                  {apis.map((row) => (
                    <Pair key={recordKey(row)} name={row.name}>
                      <Status value={row.state} />
                      <small>{row.detail}</small>
                    </Pair>
                  ))}
                </details>
              )}
            </>
          )}
        </section>
        <section className="panel certificate-panel">
          <h2>Installation and observability</h2>
          <ul className="certificate-link-list">
            {(
              [
                ["marketplace", "Marketplace"],
                ["helmreleases", "Helm releases"],
                ["gitops", "GitOps"],
                ["logs", "Logbook"],
                ["monitoring", "Resource history"],
              ] as const
            ).map(([page, label]) => (
              <li key={page}>
                <a href={"#/" + page + namespaced(namespace)}>
                  <GitBranch size={14} aria-hidden /> {label}
                </a>
              </li>
            ))}
          </ul>
        </section>
      </div>
    </div>
  );
}
