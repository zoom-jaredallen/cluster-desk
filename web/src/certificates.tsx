import { useVisibleRefresh } from "./use-visible-refresh";
import { applicationName } from "./brand";
import { IconButton } from "./vm-tool-button";
import { useActiveDirectory, useVisitedResource } from "./visited-resource";
import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useState } from "react";
import {
  Activity,
  FilePenLine,
  GitPullRequest,
  KeyRound,
  ShieldX,
  ScanSearch,
  Network,
  CopyPlus,
  ArrowRight,
  CalendarDays,
  Download,
  FileCheck,
  History,
  List,
  ShieldPlus,
  RefreshCw,
  ScrollText,
  ShieldCheck,
  TriangleAlert,
} from "lucide-react";
import type {
  Certificate,
  CertificateCondition,
  CertificateList,
  PKIPolicy,
  PKIReport,
} from "./api/generated";
import { NameList, PageActions, Pair, ResourceContext, Status } from "./components";
import {
  CertificateRequest,
  type CertificateDraft,
} from "./certificate-request";
import { CertificatePlatform } from "./certificate-platform";
import { CertificateCalendar } from "./certificate-calendar";
import {
  CertificateBatch,
  CertificateChange,
  PKIWarnings,
} from "./certificate-changes";
import {
  CertificateDiagnostics,
  CertificateHistory,
  CertificateIssuance,
  CertificateLogs,
  CertificateRequests,
  CertificateTime,
} from "./certificate-investigation";
import {
  certificateBack,
  certificateIssuerLink,
  certificateLink,
  certificateListPath,
  certificateParams,
  certificatePath,
  certificateStatus,
  certificateTab,
  certificateTracePath,
  certificateURL,
  ownerLabel,
  renewalStatus,
  safeSourceURL,
  timestamp,
} from "./certificate-navigation";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import "./certificates.css";
import { CertificateHealth, Health, Metrics, useCertificateHealth, Zone } from "./certificate-health";
import {
  deadline,
  certificateHealth,
  type Observation,
  deliveryResult,
} from "./certificate-health-model";

// An installed package can outlive the host that introduced list sharing.
// Bind once at module load so the order of hooks stays fixed across renders.
const useCertificateDirectory = useActiveDirectory ?? (() => {});

const CertificateEvents = lazy(() =>
  import("./certificate-events").then((m) => ({
    default: m.CertificateEvents,
  })),
);
const IssuerWorkspace = lazy(() =>
  import("./certificate-issuers").then((m) => ({ default: m.IssuerWorkspace })),
);
const CertificateExport = lazy(() =>
  import("./certificate-export").then((m) => ({
    default: m.CertificateExport,
  })),
);

const workspaceTabs = [
  ["inventory", "Inventory", List],
  ["health", "Health", Activity],
  ["issuers", "Issuers", ShieldCheck],
  ["calendar", "Renewals", CalendarDays],
  ["requests", "Requests", FileCheck],
  ["history", "History", History],
  ["diagnostics", "Diagnostics", ScrollText],
] as const;
const detailTabs = [
  ["overview", "Overview", ShieldCheck],
  ["issuance", "Issuance", FileCheck],
  ["history", "History", History],
  ["consumers", "Consumers", List],
  ["logs", "Logs", ScrollText],
] as const;

const issuerStatus = {
  ready: "Ready",
  notReady: "Not ready",
  unknown: "Readiness unknown",
  missing: "Issuer missing",
  denied: "Access denied",
  unsupported: "External issuer",
  unavailable: "Unavailable",
};
const leafStatus = (c: Certificate) => {
  const notAfter = timestamp(c.notAfter);
  if (!Number.isFinite(notAfter)) return "Validity unknown";
  if (notAfter <= Date.now()) return "Expired";
  if (timestamp(c.notBefore) > Date.now()) return "Not yet valid";
  return "Valid by status";
};
const expiryWindow = (c: Certificate) => {
  const days = (timestamp(c.notAfter) - Date.now()) / 86_400_000;
  return !Number.isFinite(days)
    ? "Unscheduled"
    : days <= 0
      ? "Expired"
      : days <= 7
        ? "Within 7 days"
        : days <= 30
          ? "8–30 days"
          : "Over 30 days";
};
const certKey = (c: Certificate) =>
  [c.namespace, c.name, c.uid || ""].join("/");
type WriteAccess = (ns: string) => boolean;

function IssuerLink({ certificate: c }: { certificate: Certificate }) {
  return c.issuer.name ? (
    <a href={certificateIssuerLink(c.issuer, c.namespace)}>{c.issuer.name}</a>
  ) : (
    <>—</>
  );
}

function availabilityError(list?: CertificateList, error?: string) {
  return (
    error ||
    list?.message ||
    (list?.state === "missing"
      ? "cert-manager Certificates are unavailable."
      : list?.state === "denied"
        ? "Certificate access denied."
        : list?.state === "unsupported"
          ? "The installed version of the Certificate API is unsupported."
          : list?.state === "unavailable"
            ? "The Certificate API is temporarily unavailable."
            : "Loading certificates…")
  );
}

function CertificateDirectory({
  namespace,
  revision,
  canWrite,
  calendar = false,
}: {
  namespace: string;
  revision: number;
  canWrite: WriteAccess;
  calendar?: boolean;
}) {
  const { observed, issue, includesRisk } = useCertificateHealth();
  const [tick, refresh] = useState(0);
  const query = certificateParams();
  const issuerName = query.get("testIssuer");
  const issuerKind = query.get("testIssuerKind");
  const preset =
    issuerName && (issuerKind === "Issuer" || issuerKind === "ClusterIssuer")
      ? issuerKind + "/" + issuerName
      : undefined;
  const [requesting, request] = useState(!!preset);
  const [draft, setDraft] = useState<CertificateDraft>();
  const [batch, setBatch] = useState(false);
  const [selected, select] = useState<string[]>([]);
  const result = useData<CertificateList>(
    certificateListPath(namespace),
    revision + tick,
  );
  useCertificateDirectory({
    url: result.url,
    sampled: result.sampled,
    certificates: result.busy || result.error ? undefined : result.data,
  });
  const list = result.data;
  const focus = query.get("focusCertificate");
  useLayoutEffect(() => {
    if (!list || !focus || calendar) return;
    const links = document.querySelectorAll<HTMLAnchorElement>(
      "[data-certificate-key]",
    );
    const link = [...links].find(
      (item) => item.dataset.certificateKey === focus,
    );
    if (
      link &&
      (document.activeElement === document.body ||
        document.activeElement === null)
    )
      link.focus();
    const p = certificateParams();
    p.delete("focusCertificate");
    history.replaceState(history.state, "", certificateURL(p));
  }, [calendar, focus, list]);
  const items = list?.items || [];
  const health = query.get("tab") === "health",
    risk = query.get("risk") || "";
  const [clock, setClock] = useState(Date.now);
  useVisibleRefresh(30000, () => setClock(Date.now()));
  const now = Math.max(clock, result.sampled?.getTime() || 0);
  const next = items
    .flatMap((c) =>
      [c.notAfter, c.renewalTime].map((value, i) => ({
        c,
        value,
        kind: i ? "Renewal target" : "Expiry",
      })),
    )
    .filter((e) => timestamp(e.value) >= now)
    .sort((a, b) => timestamp(a.value) - timestamp(b.value))[0];
  const priority = (c: Certificate) =>
    (issue(c, now) ? 0 : 1e14) + (timestamp(c.notAfter) || 5e13);
  const rows = useRows<Certificate>({
    name: "Certificates",
    rows: items.filter((c) => includesRisk(c, risk, now)),
    collapseFacets: true,
    searchLabel: "Search certificates",
    placeholder: "Search…",
    initialOrder: "status:asc",
    share: true,
    sharePage: true,
    extra: (c) => [...c.dnsNames, c.secretName, c.namespace],
    facets: [
      {
        key: "health",
        label: "Issuance status",
        all: "All issuance statuses",
        value: (c) => certificateStatus[c.status],
      },
      {
        key: "owner",
        label: "Management source",
        all: "All sources",
        value: ownerLabel,
      },
      {
        key: "issuerKind",
        label: "Issuer kind",
        all: "All issuer kinds",
        value: (c) => c.issuer.kind,
      },
      {
        key: "expiryWindow",
        label: "Expiry window",
        all: "All expiry windows",
        value: expiryWindow,
      },
      {
        key: "keyType",
        label: "Key algorithm",
        all: "All key algorithms",
        value: (c) => c.policy?.algorithm || "Unspecified",
      },
      {
        key: "work",
        label: "Renewal status",
        all: "All renewal statuses",
        value: (c) => renewalStatus[c.renewal],
      },
    ],
    columns: [
      {
        key: "name",
        label: "Certificate",
        value: (c) => c.name,
        render: (c) => (
          <>
            <a
              data-certificate-key={c.namespace + "/" + c.name}
              href={certificateLink(c.namespace, c.name)}
            >
              {c.name}
            </a>
            <small>
              {c.namespace}
              {c.dnsNames.length > 0 && (
                <>
                  {" "}
                  · {c.dnsNames[0]}
                  {c.dnsNames.length > 1 && " +" + (c.dnsNames.length - 1)}
                </>
              )}
            </small>
          </>
        ),
      },
      {
        key: "status",
        label: "Status",
        value: (c) => issue(c, now) || certificateStatus[c.status],
        sort: priority,
        render: (c) => (
          <>
            <Status value={issue(c, now) || certificateStatus[c.status]} />
            <small>
              {issue(c, now) === observed(c, now)?.state && issue(c, now)
                ? certificateStatus[c.status]
                : observed(c, now)?.state || "Delivery unchecked"}
            </small>
          </>
        ),
      },
      {
        key: "issuer",
        label: "Issuer",
        value: (c) => c.issuer.name,
        render: (c) => (
          <>
            <IssuerLink certificate={c} />
            {c.issuer.kind && <small>{c.issuer.kind}</small>}
          </>
        ),
      },
      {
        key: "renewal",
        label: "Next action",
        value: (c) => c.renewalTime,
        sort: (c) => timestamp(c.renewalTime),
        render: (c) => (
          <>
            {issue(c, now) ? (
              <a
                href={certificateLink(
                  c.namespace,
                  c.name,
                  c.renewal === "retrying" || c.status === "failed"
                    ? "issuance"
                    : "overview",
                )}
              >
                {c.renewal === "retrying" || c.status === "failed"
                  ? "Investigate renewal"
                  : "Review certificate"}
              </a>
            ) : c.renewalTime ? (
              <>
                Renew · <CertificateTime value={c.renewalTime} />
              </>
            ) : (
              renewalStatus[c.renewal]
            )}
            {c.renewalTime && c.renewal !== "scheduled" && (
              <small>{renewalStatus[c.renewal]}</small>
            )}
          </>
        ),
      },
      {
        key: "expiry",
        label: "Expires",
        value: (c) => c.notAfter,
        sort: (c) => timestamp(c.notAfter),
        render: (c) => (
          <>
            {deadline(c.notAfter, now)}
            <small>
              <CertificateTime value={c.notAfter} />
            </small>
          </>
        ),
      },
      { key: "owner", label: "Managed by", value: ownerLabel },
    ],
  });
  const available = list?.state === "available" || list?.state === "partial";
  const canRequest = canWrite(namespace) && available;
  const advanced = query.get("create") === "advanced";
  const chosen = items.filter(
    (c) =>
      selected.includes(certKey(c)) &&
      canWrite(c.namespace) &&
      !!c.uid &&
      !!c.resourceVersion,
  );
  const selectable = rows.shown
    .filter((c) => c.uid && c.resourceVersion && canWrite(c.namespace))
    .map(certKey);
  const allSelected =
    selectable.length > 0 && selectable.every((k) => selected.includes(k));
  const capacity = 20 - chosen.length;
  const add = selectable
    .filter((k) => !selected.includes(k))
    .slice(0, capacity);
  const accepting = (c: { namespace: string; name: string }) => {
    request(false);
    location.hash = certificateLink(c.namespace, c.name);
  };
  if (!available)
    return (
      <section className="panel empty" role={result.busy ? "status" : "alert"}>
        {availabilityError(list, result.error)}
        {list?.state === "denied" &&
          !namespace &&
          " Select a namespace with Certificate access."}
      </section>
    );
  if (calendar)
    return (
      <>
        {list.message && (
          <p className="certificate-notice" role="status">
            {list.message}
          </p>
        )}
        <CertificateCalendar rows={items} partial={list.state === "partial"} />
      </>
    );
  if (advanced && canRequest)
    return (
      <CertificateChange
        action="create"
        namespace={namespace}
        initialNamespace={draft?.namespace}
        initialName={draft?.name}
        policy={draft?.policy}
        writable={canWrite}
        fullPage
        close={() => {
          location.hash = certificateBack();
        }}
        accepted={(ns, name) => accepting({ namespace: ns, name })}
      />
    );

  function toggle(c: Certificate) {
    const key = certKey(c);
    select((old) =>
      old.includes(key) ? old.filter((item) => item !== key) : [...old, key],
    );
  }
  return (
    <>
      {canRequest && (
        <PageActions>
          <IconButton
            name="Request certificate"
            className="primary"
            icon={<ShieldPlus />}
            onClick={() => request(true)}
          />
        </PageActions>
      )}
      {list.state === "partial" && (
        <p className="certificate-notice" role="status">
          <strong>Partial inventory</strong> ·{" "}
          {list.message || "Counts include visible resources only."}
        </p>
      )}
      <div className="cert-scope">
        <span>
          {namespace || "All accessible namespaces"} · {items.length} visible{" "}
          {result.sampled && (
            <>
              {" "}
              · Updated <CertificateTime value={result.sampled.toISOString()} />
            </>
          )}
        </span>
        <Zone />
      </div>
      {!health && query.get("tab") !== "history" && next && (
        <a
          className="cert-phone-next"
          href={certificateLink(next.c.namespace, next.c.name)}
        >
          {next.kind} · {next.c.name} · {deadline(next.value, now)}
        </a>
      )}
      {query.get("tab") !== "history" && (
        <Metrics items={items} now={now} health={health} />
      )}
      {query.get("tab") === "history" ? (
        <Suspense fallback={<p role="status">Loading history…</p>}>
          <CertificateEvents
            namespace={namespace}
            items={items}
            now={now}
            revision={revision + tick}
          />
        </Suspense>
      ) : health ? (
        <Health items={items} now={now} partial={list.state === "partial"} />
      ) : (
        <>
          {risk && (
            <div className="cert-risk">
              Showing {risk} ·{" "}
              <a
                href={(() => {
                  const p = certificateParams();
                  p.delete("risk");
                  p.delete("page");
                  return certificateURL(p);
                })()}
              >
                Remove status filter
              </a>
            </div>
          )}
          <section
            className="panel certificates-directory"
            aria-busy={result.busy}
          >
            <RowTable
              view={rows}
              rowKey={certKey}
              empty={
                risk
                  ? "No visible certificates match this status."
                  : "No certificates in this scope."
              }
              above={
                selected.length > 0 && (
                  <div className="certificate-selection">
                    <span role="status">
                      {chosen.length} selected ·{" "}
                      {chosen.filter((c) => !rows.shown.includes(c)).length}{" "}
                      outside this page · Maximum 20 per batch
                      {selected.length > chosen.length &&
                        " · " +
                          (selected.length - chosen.length) +
                          " excluded after an identity or access change"}
                    </span>
                    <button type="button" onClick={() => select([])}>
                      Clear selection
                    </button>
                    <button
                      type="button"
                      disabled={!chosen.length}
                      onClick={() => setBatch(true)}
                    >
                      <RefreshCw size={15} aria-hidden /> Review batch renewal
                    </button>
                  </div>
                )
              }
              selection={
                canRequest && items.some((c) => !!c.resourceVersion)
                  ? {
                      head: (
                        <input
                          type="checkbox"
                          aria-label={
                            allSelected
                              ? "Clear this page"
                              : "Select " +
                                add.length +
                                " eligible certificates on this page"
                          }
                          title={
                            allSelected
                              ? "Clear this page"
                              : "Select first " +
                                add.length +
                                " eligible rows on this page (20 maximum)"
                          }
                          checked={allSelected}
                          disabled={!allSelected && !add.length}
                          ref={(el) => {
                            if (el)
                              el.indeterminate =
                                !allSelected &&
                                selectable.some((k) => selected.includes(k));
                          }}
                          onChange={() =>
                            select(
                              allSelected
                                ? selected.filter(
                                    (k) => !selectable.includes(k),
                                  )
                                : [...chosen.map(certKey), ...add],
                            )
                          }
                        />
                      ),
                      cell: (c) => {
                        if (
                          !c.uid ||
                          !c.resourceVersion ||
                          !canWrite(c.namespace)
                        )
                          return null;
                        const checked = selected.includes(certKey(c));
                        return (
                          <input
                            type="checkbox"
                            aria-label={
                              "Select " + c.name + " in " + c.namespace
                            }
                            checked={checked}
                            disabled={!checked && chosen.length >= 20}
                            onChange={() => toggle(c)}
                          />
                        );
                      },
                    }
                  : undefined
              }
            />
          </section>
        </>
      )}
      {requesting && canRequest && (
        <CertificateRequest
          namespace={namespace}
          revision={revision}
          presetIssuer={preset}
          close={() => {
            request(false);
            if (preset)
              history.replaceState(history.state, "", certificateBack());
          }}
          accepted={accepting}
          advanced={(intent) => {
            setDraft(intent);
            request(false);
            const p = certificateParams();
            p.set("create", "advanced");
            location.hash = certificateURL(p);
          }}
          writable={canWrite}
        />
      )}
      {batch && chosen.length > 0 && (
        <CertificateBatch
          certificates={chosen}
          close={() => setBatch(false)}
          refresh={() => refresh((n) => n + 1)}
        />
      )}
    </>
  );
}

function Condition({ condition }: { condition: CertificateCondition }) {
  return (
    <span className="certificate-condition">
      {condition.status}
      {!condition.current && " · Historical"}
      {condition.reason && " · " + condition.reason}
      {condition.lastTransitionTime && (
        <>
          {" "}
          · <CertificateTime value={condition.lastTransitionTime} />
        </>
      )}
    </span>
  );
}

function ConsumerPanel({
  c,
  report,
  ingressURL,
}: {
  c: Certificate;
  report?: PKIReport;
  ingressURL?: string;
}) {
  const consumers =
    report?.items.filter((row) =>
      [
        "Ingress",
        "HTTPRoute",
        "Gateway",
        "Deployment",
        "StatefulSet",
        "DaemonSet",
        "Job",
        "CronJob",
        "Pod",
        "Issuer",
      ].includes(row.kind),
    ) || [];
  return (
    <section className="panel certificate-panel">
      <h2>Consumers</h2>
      <p className="certificate-muted">
        Visible references to {c.secretName || "the TLS Secret"}. Endpoint
        delivery requires verification at the consumer.
      </p>
      {report && !consumers.length && (
        <p role="status">No visible consumer references.</p>
      )}
      {consumers.map((row) => {
        const p = new URLSearchParams({
          namespace: row.namespace,
          scope: row.namespace,
        });
        const ingress = row.kind === "Ingress";
        p.set(ingress ? "ingress" : "q", row.name);
        return (
          <Pair key={row.uid || row.kind + row.name} name={row.kind}>
            {row.kind === "Issuer" ? (
              <a
                href={certificateIssuerLink(
                  { kind: "Issuer", name: row.name, group: "cert-manager.io" },
                  row.namespace,
                )}
              >
                {row.name}
              </a>
            ) : ingress ||
              [
                "Deployment",
                "Pod",
                "StatefulSet",
                "DaemonSet",
                "Job",
                "CronJob",
              ].includes(row.kind) ? (
              <a href={"#/" + (ingress ? "ingresses" : "workloads") + "?" + p}>
                {row.name}
              </a>
            ) : (
              row.name
            )}
            <small>
              {row.namespace}
              {row.dnsName && " · " + row.dnsName}
            </small>
          </Pair>
        );
      })}
      {ingressURL && (
        <a href={ingressURL}>
          Create ingress <ArrowRight size={14} aria-hidden />
        </a>
      )}
    </section>
  );
}

const publicKeyFingerprint = (report?: PKIReport) =>
  report?.items
    .find((row) => row.kind === "Certificate")
    ?.detail?.match(/Public key SHA-256 ([0-9a-f]{64})\b/i)?.[1]
    .toUpperCase();

function CertificateOverview({
  c,
  report,
  writable,
  material,
  inspect,
  busy,
  previousKey,
  awaiting,
}: {
  c: Certificate;
  report?: PKIReport;
  writable: boolean;
  material: boolean;
  inspect: () => void;
  busy: boolean;
  previousKey?: string;
  awaiting: boolean;
}) {
  const policy = c.policy;
  const issuer = c.issuerStatus;
  const leaf = report?.items.find((row) => row.kind === "Certificate");
  const delivery = report?.items.find((row) => row.kind === "Secret");
  const endpoints =
    report?.items.filter((row) => row.kind === "Endpoint") || [];
  const currentKey = publicKeyFingerprint(report);
  const sourceURL = safeSourceURL(report?.url);
  const validity =
    c.notBefore && c.notAfter
      ? Math.round((timestamp(c.notAfter) - timestamp(c.notBefore)) / 3_600_000)
      : NaN;
  return (
    <>
      <PKIWarnings items={report?.warnings} />
      <div className="certificate-split">
        <div className="certificate-stack">
          <section className="panel certificate-panel">
            <div className="delivery-heading">
              <h2>Certificate delivery</h2>
              {writable && c.uid && (
                <IconButton
                  name={
                    busy && material
                      ? "Checking TLS Secret…"
                      : material
                        ? "Verify delivery again"
                        : "Inspect public certificate"
                  }
                  icon={<ScanSearch />}
                  className="primary"
                  disabled={busy}
                  onClick={inspect}
                />
              )}
            </div>
            <Pair name="TLS Secret delivery">
              <Status value={delivery?.state || "Unverified"} />
              {delivery?.detail && <small>{delivery.detail}</small>}
            </Pair>
            {endpoints.map((endpoint, index) => (
              <Pair
                key={endpoint.uid || endpoint.name + index}
                name={"Served · " + endpoint.name}
              >
                <Status value={endpoint.state} />
                <small>
                  Trust ·{" "}
                  {endpoint.trust === "trusted"
                    ? "Trusted by system roots"
                    : endpoint.trust === "untrusted"
                      ? "Trust check failed"
                      : "Unknown"}
                </small>
                {endpoint.state === "Mismatch" && (
                  <p>
                    The endpoint served a different leaf from the TLS Secret.
                    Check the ingress, routing and reload status before
                    renewing.
                  </p>
                )}
                {endpoint.detail && <small>{endpoint.detail}</small>}
                {endpoint.time && (
                  <small>
                    Checked from {applicationName()} ·{" "}
                    <CertificateTime value={endpoint.time} />
                  </small>
                )}
              </Pair>
            ))}
            {!endpoints.length && (
              <p className="certificate-muted">
                {material && report && !busy
                  ? "No matching configured endpoint was available to verify."
                  : "Consumer endpoint delivery is unverified."}
              </p>
            )}
            {previousKey && currentKey && (
              <Pair name="Public key rotation">
                <Status
                  value={
                    currentKey !== previousKey
                      ? "Fingerprint changed"
                      : awaiting
                        ? "Waiting for replacement key"
                        : "Fingerprint unchanged"
                  }
                />
              </Pair>
            )}
            {leaf && (
              <>
                {leaf.dnsName && (
                  <Pair name="Issued DNS names">{leaf.dnsName}</Pair>
                )}
                {leaf.detail && (
                  <p className="certificate-leaf-metadata">{leaf.detail}</p>
                )}
              </>
            )}
          </section>
          <section
            className="panel certificate-panel"
            aria-label="Certificate identity"
          >
            <h2>Certificate identity</h2>
            <Pair name="DNS names">
              <NameList items={c.dnsNames} label="DNS names" />
            </Pair>
            {policy?.commonName && (
              <Pair name="Common name">{policy.commonName}</Pair>
            )}
            {policy?.organizations?.length ? (
              <Pair name="Organizations">
                <NameList items={policy.organizations} label="organizations" />
              </Pair>
            ) : null}
            {policy?.ipAddresses?.length ? (
              <Pair name="IP addresses">
                <NameList items={policy.ipAddresses} label="IP addresses" />
              </Pair>
            ) : null}
            {policy?.uris?.length ? (
              <Pair name="URI SANs">
                <NameList items={policy.uris} label="URIs" />
              </Pair>
            ) : null}
            {policy?.emails?.length ? (
              <Pair name="Email SANs">
                <NameList items={policy.emails} label="emails" />
              </Pair>
            ) : null}
            <Pair name="Issuer readiness">
              <Status
                value={
                  issuer ? issuerStatus[issuer.state] : "Readiness unknown"
                }
              />
              {issuer?.condition && (
                <small>
                  <Condition condition={issuer.condition} />
                </small>
              )}
            </Pair>
            {issuer?.message && (
              <p className="certificate-muted">{issuer.message}</p>
            )}
            <Pair name="TLS Secret">{c.secretName || "—"}</Pair>
            <Pair name="Certificate revision">{c.revision ?? "—"}</Pair>
          </section>
          <ConsumerPanel c={c} report={report} />
        </div>
        <div className="certificate-stack">
          <section className="panel certificate-panel">
            <h2>Validity and renewal</h2>
            <Pair name="Current leaf">
              <Status value={leaf?.state || leafStatus(c)} />
            </Pair>
            <Pair name="Valid from">
              <CertificateTime value={c.notBefore} />
            </Pair>
            {Number.isFinite(validity) && (
              <Pair name="Reported lifetime">{validity} hours</Pair>
            )}
            {!!c.failedIssuanceAttempts && (
              <Pair name="Failed attempts">{c.failedIssuanceAttempts}</Pair>
            )}
            {c.lastFailureTime && (
              <Pair name="Last failure">
                <CertificateTime value={c.lastFailureTime} />
              </Pair>
            )}
            {c.conditions.map((condition) => (
              <Pair key={condition.type} name={condition.type + " condition"}>
                <Condition condition={condition} />
              </Pair>
            ))}
            {!leaf && (
              <p className="certificate-muted">
                Validity comes from controller status.
              </p>
            )}
          </section>
          <section className="panel certificate-panel">
            <h2>Requested policy</h2>
            {policy ? (
              <>
                <Pair name="Requested lifetime">
                  {policy.duration || "Default"}
                </Pair>
                <Pair name="Renew before expiry">
                  {policy.renewPercent
                    ? policy.renewPercent + "%"
                    : policy.renewBefore || "Default"}
                </Pair>
                <Pair name="Key algorithm">
                  {[
                    policy.algorithm,
                    policy.size && policy.size + " bits",
                    policy.encoding,
                  ]
                    .filter(Boolean)
                    .join(" · ") || "Default"}
                </Pair>
                <Pair name="Key rotation">{policy.rotation || "Default"}</Pair>
                <Pair name="Usages">
                  <NameList items={policy.usages || []} label="usages" />
                </Pair>
                {policy.isCA && <Pair name="CA requested">Yes</Pair>}
                {policy.outputFormats?.length ? (
                  <Pair name="Additional output formats">
                    {policy.outputFormats.join(", ")}
                  </Pair>
                ) : null}
              </>
            ) : (
              <p className="certificate-muted">
                Requested policy is unavailable.
              </p>
            )}
          </section>
          <section className="panel certificate-panel">
            <h2>Management</h2>
            <Pair name="Managed by">{ownerLabel(c)}</Pair>
            {report?.source && <Pair name="Source">{report.source}</Pair>}
            {report?.revision && (
              <Pair name="Observed source revision">{report.revision}</Pair>
            )}
            {sourceURL && (
              <a href={sourceURL} target="_blank" rel="noreferrer">
                Open repository source <ArrowRight size={14} aria-hidden />
              </a>
            )}
            {ownerLabel(c) !== "Direct" && (
              <p className="certificate-muted">
                Review declarative changes through the controlling source.
              </p>
            )}
          </section>
        </div>
      </div>
    </>
  );
}

function CertificateDetail({
  ns,
  name,
  namespace,
  revision,
  canWrite,
  ingressesEnabled,
  logAccess,
}: {
  ns: string;
  name: string;
  namespace: string;
  revision: number;
  canWrite: WriteAccess;
  ingressesEnabled: boolean;
  logAccess: boolean;
}) {
  const [tick, refresh] = useState(0);
  const { observed, remember, forget } = useCertificateHealth();
  const [traceTick, refreshTrace] = useState(0);
  const [exporting, setExport] = useState(false);
  const [material, setMaterial] = useState(false);
  const [action, setAction] = useState<
    "edit" | "delete" | "renew" | "rotate"
  >();
  const [message, setMessage] = useState("");
  const [replacement, setReplacement] = useState<{
    revision: number;
    expires: number;
  }>();
  const [previousKey, setPreviousKey] = useState<string>();
  const q = certificateParams();
  const view =
    detailTabs.find((tab) => tab[0] === q.get("view"))?.[0] || "overview";
  const result = useData<Certificate>(
    certificatePath(ns) + "/" + encodeURIComponent(name),
    revision + tick,
  );
  const replaced = useVisitedResource(result.data?.uid);
  const c = replaced ? undefined : result.data;
  const writable = canWrite(ns);
  const inspectCurrentLeaf = material && writable && view === "overview";
  const trace = useData<PKIReport>(
    c && view !== "logs" ? certificateTracePath(c, inspectCurrentLeaf, view !== "consumers") : "",
    revision + (inspectCurrentLeaf || view === "consumers" ? traceTick : tick),
    c && JSON.stringify([c.uid, c.secretName]),
  );
  const lastObservation = c ? observed(c) : undefined;
  const currentTrace =
    trace.data?.certificateVersion &&
    trace.data.certificateVersion !== c?.resourceVersion
      ? undefined
      : trace.data;
  useEffect(() => {
    if (
      c &&
      inspectCurrentLeaf &&
      !trace.busy &&
      trace.sampled &&
      currentTrace?.certificateVersion === c.resourceVersion &&
      currentTrace
    )
      remember(c, currentTrace.items, trace.sampled.getTime());
  }, [c, inspectCurrentLeaf, trace.busy, trace.sampled, currentTrace]);
  useEffect(() => {
    if (c && inspectCurrentLeaf && trace.error) forget(c);
  }, [c, inspectCurrentLeaf, trace.error]);
  const awaiting =
    !!c &&
    !!replacement &&
    (c.revision || 0) <= replacement.revision &&
    Date.now() < replacement.expires;
  const observing =
    !!c &&
    (awaiting ||
      c.status === "pending" ||
      c.renewal === "renewing" ||
      (c.status === "unknown" && c.source === "clusterDesk"));
  useVisibleRefresh(observing && !result.error && view !== "logs" ? 8000 : 0, () => refresh(n => n + 1));
  if (replaced)
    return (
      <p role="alert">
        The certificate identity changed. Select it again from Certificates.
      </p>
    );
  if (!c)
    return (
      <section className="panel empty" role={result.error ? "alert" : "status"}>
        {result.error || "Loading certificate…"}
      </section>
    );
  const ingressQuery = new URLSearchParams({
    scope: ns,
    create: "1",
    certificate: c.name,
  });
  if (namespace) ingressQuery.set("namespace", namespace);
  const ingressURL =
    writable && ingressesEnabled && c.status === "ready" && c.secretName
      ? "#/ingresses?" + ingressQuery
      : undefined;
  const canChange =
    writable && !!c.uid && !!c.resourceVersion && c.status !== "deleting";
  const canEditPolicy = canChange && !!c.policy;
  const direct = ownerLabel(c) === "Direct";
  const duplicate = q.get("duplicate") === "1";
  if (duplicate && writable && c.policy) {
    const policy: PKIPolicy = {
      ...c.policy,
      secretName: undefined,
      secretLabels: undefined,
      secretAnnotations: undefined,
    };
    return (
      <CertificateChange
        action="create"
        fullPage
        namespace={ns}
        policy={policy}
        writable={canWrite}
        close={() => {
          location.hash = certificateLink(ns, name);
        }}
        accepted={(targetNamespace, targetName) => {
          location.hash = certificateLink(targetNamespace, targetName);
        }}
      />
    );
  }
  const duplicateQuery = new URLSearchParams(q);
  duplicateQuery.set("duplicate", "1");
  return (
    <div className="certificate-detail">
      <PageActions>
        {ingressURL && (
          <a className="certificate-shortcut" href={ingressURL}>
            <Network size={16} aria-hidden /> Create ingress
          </a>
        )}
        {canChange && !observing && (
          <IconButton
            name="Renew now"
            icon={<RefreshCw />}
            onClick={() => setAction("renew")}
          />
        )}
        {canEditPolicy && (
          <IconButton
            name={direct ? "Edit policy" : "Review source change"}
            icon={direct ? <FilePenLine /> : <GitPullRequest />}
            onClick={() => setAction("edit")}
          />
        )}
        {writable && (
          <IconButton
            name="Export"
            icon={<Download />}
            onClick={() => setExport(true)}
          />
        )}
      </PageActions>
      <ResourceContext
        icon={<FileCheck size={16} aria-hidden />}
        kind="Certificate"
        namespace={c.namespace}
      >
        <span>
          Issuance <Status value={certificateStatus[c.status]} />
        </span>
        {c.dnsNames[0] && (
          <span className="certificate-host">{c.dnsNames[0]}</span>
        )}
      </ResourceContext>
      <div className="cert-facts">
        <div>
          Expires<strong>{deadline(c.notAfter)}</strong>
          <CertificateTime value={c.notAfter} />
        </div>
        <div>
          <span>Renewal target</span>
          <strong>{renewalStatus[c.renewal]}</strong>
          <CertificateTime value={c.renewalTime} />
        </div>
        <div>
          Issuer
          <strong>
            <IssuerLink certificate={c} />
          </strong>
          {c.issuer.kind && c.issuer.kind + " · "}
          {ownerLabel(c)}
        </div>
        <div>
          Delivery
          <strong>
            {inspectCurrentLeaf && currentTrace
              ? deliveryResult(currentTrace.items)
              : lastObservation?.state || "Unchecked"}
          </strong>
          {inspectCurrentLeaf && currentTrace && trace.sampled ? (
            <CertificateTime value={trace.sampled.toISOString()} />
          ) : lastObservation ? (
            <CertificateTime
              value={new Date(lastObservation.at).toISOString()}
            />
          ) : (
            "On request"
          )}
        </div>
      </div>
      {inspectCurrentLeaf && trace.data && !currentTrace && (
        <p role="status">
          The certificate changed. Refresh and verify delivery again.
        </p>
      )}
      <nav className="certificate-tabs" aria-label="Certificate details">
        {detailTabs.map(([id, label, Icon]) => (
          <a
            key={id}
            aria-current={id === view ? "page" : undefined}
            href={certificateLink(ns, name, id === "overview" ? "" : id)}
          >
            <Icon size={16} aria-hidden /> {label}
          </a>
        ))}
      </nav>
      {message && (
        <p className="certificate-notice" role="status">
          {message}
          {awaiting && " Waiting for cert-manager to report a new revision."}
        </p>
      )}
      {(c.status === "failed" || c.renewal === "retrying") && (
        <section
          className="certificate-callout"
          aria-label="Issuance needs attention"
        >
          <TriangleAlert size={19} aria-hidden />
          <div>
            <strong>Issuance needs attention</strong>
            <p>
              {leafStatus(c) === "Valid by status" ? (
                <>
                  The reported leaf remains valid through{" "}
                  <CertificateTime value={c.notAfter} />.
                </>
              ) : (
                "Check the latest request and signing conditions."
              )}
            </p>
          </div>
          <a
            href={certificateLink(
              ns,
              name,
              view === "issuance" ? "logs" : "issuance",
            )}
          >
            {view === "issuance" ? "Inspect logs" : "Trace issuance"}{" "}
            <ArrowRight size={14} aria-hidden />
          </a>
        </section>
      )}
      {trace.error && view !== "logs" && (
        <p className="certificate-notice error" role="alert">
          {trace.error}
        </p>
      )}
      {view === "overview" && (
        <>
          <CertificateOverview
            c={c}
            report={currentTrace}
            material={material}
            writable={writable}
            inspect={() => {
              if (material) refreshTrace((n) => n + 1);
              else setMaterial(true);
            }}
            busy={trace.busy}
            previousKey={previousKey}
            awaiting={awaiting}
          />
          {canChange && (
            <section className="panel certificate-panel">
              <h2>Lifecycle actions</h2>
              <div className="certificate-action-row">
                {!observing && (
                  <IconButton
                    name="Rotate key"
                    icon={<KeyRound />}
                    onClick={() => {
                      setMaterial(true);
                      setAction("rotate");
                    }}
                  />
                )}
                {c.policy && (
                  <a
                    className="certificate-shortcut"
                    href={certificateURL(duplicateQuery)}
                  >
                    <CopyPlus size={16} aria-hidden /> Duplicate certificate
                  </a>
                )}
                {direct && (
                  <IconButton
                    name="Retire certificate"
                    icon={<ShieldX />}
                    className="destructive"
                    onClick={() => setAction("delete")}
                  />
                )}
              </div>
            </section>
          )}
        </>
      )}
      {view === "issuance" && trace.data && (
        <CertificateIssuance
          certificate={c}
          report={trace.data}
          openLogs={certificateLink(ns, name, "logs")}
        />
      )}
      {view === "history" && trace.data && (
        <CertificateHistory report={trace.data} namespace={ns} />
      )}
      {view === "consumers" && (
        <>
          <PKIWarnings items={trace.data?.warnings} />
          {trace.data && trace.sampled && (
            <p className="certificate-muted">Checked <CertificateTime value={trace.sampled.toISOString()} /></p>
          )}
          <ConsumerPanel c={c} report={trace.data} ingressURL={ingressURL} />
        </>
      )}
      {["issuance", "history", "consumers"].includes(view) &&
        !trace.data &&
        !trace.error && (
          <p className="certificate-notice" role="status">
            {c.uid
              ? "Loading related resources…"
              : "Related resources require a Certificate UID. Refresh the directory."}
          </p>
        )}
      {view === "logs" && (
        <CertificateLogs
          certificate={c}
          revision={revision}
          allowed={logAccess}
        />
      )}
      {action && canChange && (
        <CertificateChange
          action={action}
          namespace={ns}
          target={c}
          policy={c.policy}
          writable={canWrite}
          close={() => setAction(undefined)}
          accepted={(_ns, _name, operation) => {
            setAction(undefined);
            if (action === "delete") location.hash = certificateBack();
            else {
              setMessage(operation.summary);
              refresh((n) => n + 1);
              if (action === "rotate")
                setPreviousKey(publicKeyFingerprint(trace.data));
              if (action === "renew" || action === "rotate") {
                setReplacement({
                  revision: c.revision || 0,
                  expires: Date.now() + 120_000,
                });
                location.hash = certificateLink(ns, name, "issuance");
              }
            }
          }}
        />
      )}
      {exporting && writable && (
        <Suspense fallback={<p role="status">Loading export…</p>}>
          <CertificateExport certificate={c} close={() => setExport(false)} />
        </Suspense>
      )}
    </div>
  );
}

// Older ABI 2 hosts omit the optional cache. Keep those observations local
// to the workspace instance and discard them when it unmounts.
export function Certificates({
  observations,
  ...props
}: Parameters<typeof CertificateWorkspace>[0] & {
  observations?: Map<string, Observation>;
}) {
  const health = useMemo(() => certificateHealth(observations), [observations]);
  useEffect(() => {
    if (observations) return;
    window.addEventListener("clusterdesk-session-expired", health.clearObservations);
    return () => window.removeEventListener("clusterdesk-session-expired", health.clearObservations);
  }, [observations, health]);
  return (
    <CertificateHealth.Provider value={health}>
      <CertificateWorkspace {...props} />
    </CertificateHealth.Provider>
  );
}

function CertificateWorkspace({
  namespace,
  revision,
  writable,
  canWrite = () => writable,
  ingressesEnabled = false,
  logAccess = false,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
  canWrite?: WriteAccess;
  ingressesEnabled?: boolean;
  logAccess?: boolean;
}) {
  const p = certificateParams();
  const ns = p.get("scope") || "";
  const name = p.get("certificate") || "";
  const tab =
    workspaceTabs.find((entry) => entry[0] === p.get("tab"))?.[0] ||
    "inventory";
  if (ns && name)
    return (
      <CertificateDetail
        key={ns + "/" + name}
        ns={ns}
        name={name}
        namespace={namespace}
        revision={revision}
        canWrite={canWrite}
        ingressesEnabled={ingressesEnabled}
        logAccess={logAccess}
      />
    );

  return (
    <div className="certificate-workspace">
      <select
        className="cert-view-select"
        aria-label="Certificate section"
        value={tab}
        onChange={(e) => (location.hash = certificateTab(e.target.value))}
      >
        {workspaceTabs.map(([id, label]) => (
          <option key={id} value={id}>{label}</option>
        ))}
      </select>
      <nav className="certificate-tabs" aria-label="Certificate workspace">
        {workspaceTabs.map(([id, label, Icon]) => (
          <a
            key={id}
            aria-current={id === tab ? "page" : undefined}
            href={certificateTab(id)}
          >
            <Icon size={16} aria-hidden /> {label}
          </a>
        ))}
      </nav>
      {tab === "issuers" ? (
        <Suspense fallback={<p role="status">Loading issuers…</p>}>
          <IssuerWorkspace
            namespace={namespace}
            revision={revision}
            writable={writable}
          />
        </Suspense>
      ) : tab === "requests" ? (
        <CertificateRequests
          key={
            (p.get("requestNamespace") || namespace) +
            "/" +
            (p.get("request") || "")
          }
          namespace={namespace}
          revision={revision}
          canWrite={canWrite}
          canSubmit={logAccess}
        />
      ) : tab === "diagnostics" ? (
        <>
          <CertificateDiagnostics
            namespace={namespace}
            revision={revision}
            logAccess={logAccess}
          />
          <CertificatePlatform
            namespace={namespace}
            revision={revision}
            writable={writable}
          />
        </>
      ) : (
        <CertificateDirectory
          key={namespace + "/" + tab + "/" + (p.get("risk") || "")}
          namespace={namespace}
          revision={revision}
          canWrite={canWrite}
          calendar={tab === "calendar"}
        />
      )}
    </div>
  );
}
