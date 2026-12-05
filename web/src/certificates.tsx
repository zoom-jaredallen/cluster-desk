import { useEffect, useState } from "react";
import { Plus } from "lucide-react";
import type {
  Certificate,
  CertificateCondition,
  CertificateList,
} from "./api/generated";
import { NameList, PageActions, Pair, Status } from "./components";
import { CertificateRequest } from "./certificate-request";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import "./network-detail.css";
import "./certificates.css";

const params = () => new URLSearchParams(location.hash.split("?")[1]);
const directory = (p: URLSearchParams) =>
  "#/certificates" + (p.size ? "?" + p : "");

export function certificateLocation() {
  const p = params();
  return { name: p.get("certificate") || "", ns: p.get("scope") || "" };
}

export function certificateBack() {
  const p = params();
  p.delete("certificate");
  p.delete("scope");
  return directory(p);
}

export function certificateLink(ns: string, name: string) {
  const p = params();
  p.set("scope", ns);
  p.set("certificate", name);
  return directory(p);
}

export function certificatePath(ns: string) {
  return "/api/v1/namespaces/" + encodeURIComponent(ns) + "/certificates";
}

const certificateStatus = {
  ready: "Ready",
  pending: "Issuance pending",
  failed: "Issuance failed",
  expired: "Expired",
  notReady: "Not ready",
  unknown: "Readiness unknown",
  deleting: "Deleting",
} satisfies Record<Certificate["status"], string>;

const renewalStatus = {
  scheduled: "Scheduled",
  due: "Due",
  renewing: "In progress",
  retrying: "Retrying after failure",
  unknown: "Unscheduled",
} satisfies Record<Certificate["renewal"], string>;

const issuerStatus = {
  ready: "Ready",
  notReady: "Not ready",
  unknown: "Readiness unknown",
  missing: "Issuer missing",
  denied: "Access denied",
  unsupported: "External issuer",
  unavailable: "Unavailable",
};

const date = (time?: string) =>
  time ? <time dateTime={time}>{new Date(time).toLocaleString()}</time> : "—";

function CertificateDirectory({
  namespace,
  revision,
  writable,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
}) {
  const [requesting, request] = useState(false);
  const result = useData<CertificateList>(
    "/api/v1/certificates" +
      (namespace ? "?" + new URLSearchParams({ namespace }) : ""),
    revision,
  );
  const list = result.data;
  const rows = useRows<Certificate>({
    name: "Certificates",
    rows: list?.items ?? [],
    searchLabel: "Search certificates",
    placeholder: "Search names, issuers or DNS names",
    initialOrder: "name:asc",
    share: true,
    extra: (c) => [...c.dnsNames, c.secretName],
    columns: [
      {
        key: "name",
        label: "Certificate",
        value: (c) => c.name,
        render: (c) => (
          <a href={certificateLink(c.namespace, c.name)}>{c.name}</a>
        ),
      },
      { key: "namespace", label: "Namespace", value: (c) => c.namespace },
      {
        key: "issuer",
        label: "Issuer",
        value: (c) => c.issuer.name,
        render: (c) => (
          <>
            {c.issuer.name || "—"}
            {c.issuer.kind === "ClusterIssuer" && <small>ClusterIssuer</small>}
          </>
        ),
      },
      {
        key: "status",
        label: "Status",
        value: (c) => certificateStatus[c.status],
        render: (c) => <Status value={certificateStatus[c.status]} />,
      },
      {
        key: "expiry",
        label: "Expires",
        value: (c) => c.notAfter,
        render: (c) => date(c.notAfter),
      },
      {
        key: "renewal",
        label: "Renews",
        value: (c) => c.renewalTime,
        render: (c) =>
          c.renewal === "scheduled" ? (
            date(c.renewalTime)
          ) : (
            <span>{renewalStatus[c.renewal]}</span>
          ),
      },
    ],
  });
  const available = list?.state === "available" || list?.state === "partial";
  const canRequest = writable && available;
  return (
    <>
      {canRequest && (
        <PageActions>
          <button className="primary" onClick={() => request(true)}>
            <Plus size={16} aria-hidden /> Request certificate
          </button>
        </PageActions>
      )}
      <section className="panel certificates-directory" aria-busy={result.busy}>
        {list?.state === "partial" && list.message && (
          <p className="certificate-notice" role="status">
            {list.message}
          </p>
        )}
        {available ? (
          <RowTable
            view={rows}
            rowKey={(c) => c.namespace + "/" + c.name}
            empty="No certificates in this scope."
          />
        ) : (
          <p className="empty" role={result.busy ? "status" : "alert"}>
            {result.error || list?.message || "Loading certificates…"}
            {list?.state === "denied" &&
              !namespace &&
              " Select a namespace with Certificate access."}
          </p>
        )}
      </section>
      {requesting && canRequest && (
        <CertificateRequest
          namespace={namespace}
          revision={revision}
          close={() => request(false)}
          accepted={(certificate) => {
            request(false);
            location.hash = certificateLink(
              certificate.namespace,
              certificate.name,
            );
          }}
        />
      )}
    </>
  );
}

function Condition({ condition }: { condition: CertificateCondition }) {
  return (
    <span className="certificate-condition">
      {condition.status}
      {!condition.current && " · Previous revision"}
      {condition.reason && " · " + condition.reason}
      {condition.lastTransitionTime && (
        <>
          {" · "}
          {date(condition.lastTransitionTime)}
        </>
      )}
    </span>
  );
}

function CertificateDetail({
  ns,
  name,
  namespace,
  revision,
  writable,
  ingressesEnabled,
}: {
  ns: string;
  name: string;
  namespace: string;
  revision: number;
  writable: boolean;
  ingressesEnabled: boolean;
}) {
  const [tick, refresh] = useState(0);
  const result = useData<Certificate>(
    certificatePath(ns) + "/" + encodeURIComponent(name),
    revision + tick,
  );
  const c = result.data;
  const observing =
    c?.status === "pending" ||
    (c?.status === "unknown" && c.source === "clusterDesk");
  useEffect(() => {
    if (!observing) return;
    const timer = window.setInterval(() => {
      if (!document.hidden) refresh((n) => n + 1);
    }, 8000);
    return () => clearInterval(timer);
  }, [observing]);

  if (!c) {
    return (
      <section className="panel empty" role={result.error ? "alert" : "status"}>
        {result.error || "Loading certificate…"}
      </section>
    );
  }
  const issuer = c.issuerStatus;
  const ingressQuery = new URLSearchParams({
    scope: c.namespace,
    create: "1",
    certificate: c.name,
  });
  if (namespace) ingressQuery.set("namespace", namespace);
  return (
    <div className="network-detail">
      <header>
        <div>
          <h2>{c.name}</h2>
          <small>{c.namespace}</small>
        </div>
        <Status value={certificateStatus[c.status]} />
      </header>
      {writable && ingressesEnabled && c.status === "ready" && c.secretName && (
        <PageActions>
          <a className="primary" href={"#/ingresses?" + ingressQuery}>
            Create ingress
          </a>
        </PageActions>
      )}
      <section
        className="panel network-summary"
        aria-label="Certificate overview"
      >
        <h3>Certificate overview</h3>
        <Pair name="DNS names">
          <NameList items={c.dnsNames} label="DNS names" />
        </Pair>
        <Pair name="TLS Secret">{c.secretName || "—"}</Pair>
        <Pair name="Management source">
          {c.source === "clusterDesk" ? "Cluster Desk" : "External · read-only"}
        </Pair>
        <Pair name="Certificate revision">{c.revision ?? "—"}</Pair>
      </section>
      <section className="panel" aria-label="Issuer diagnostics">
        <h3>Issuer diagnostics</h3>
        <Pair name={c.issuer.kind || "Issuer"}>{c.issuer.name || "—"}</Pair>
        <Pair name="Issuer scope">
          {c.issuer.namespace ||
            (c.issuer.kind === "ClusterIssuer" ? "Cluster" : c.issuer.group)}
        </Pair>
        <Pair name="Issuer readiness">
          <Status
            value={issuer ? issuerStatus[issuer.state] : "Readiness unknown"}
          />
        </Pair>
        {issuer?.condition && (
          <Pair name="Ready condition">
            <Condition condition={issuer.condition} />
          </Pair>
        )}
        {issuer?.message && <p>{issuer.message}</p>}
      </section>
      <section className="panel" aria-label="Issuance and renewal">
        <h3>Issuance and renewal</h3>
        <Pair name="Valid from">{date(c.notBefore)}</Pair>
        <Pair name="Expires">{date(c.notAfter)}</Pair>
        <Pair name="Renewal status">{renewalStatus[c.renewal]}</Pair>
        <Pair name="Scheduled renewal">{date(c.renewalTime)}</Pair>
        {!!c.failedIssuanceAttempts && (
          <Pair name="Failed issuance attempts">
            {c.failedIssuanceAttempts}
          </Pair>
        )}
        {c.lastFailureTime && (
          <Pair name="Last issuance failure">{date(c.lastFailureTime)}</Pair>
        )}
        {c.conditions.map((condition) => (
          <Pair key={condition.type} name={condition.type + " condition"}>
            <Condition condition={condition} />
          </Pair>
        ))}
        {c.status === "pending" && (
          <p role="status">
            Waiting for cert-manager to issue the certificate.
          </p>
        )}
      </section>
    </div>
  );
}

export function Certificates({
  namespace,
  revision,
  writable,
  ingressesEnabled = false,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
  ingressesEnabled?: boolean;
}) {
  const { ns, name } = certificateLocation();
  return ns && name ? (
    <CertificateDetail
      key={ns + "/" + name}
      ns={ns}
      name={name}
      namespace={namespace}
      revision={revision}
      writable={writable}
      ingressesEnabled={ingressesEnabled}
    />
  ) : (
    <CertificateDirectory
      key={namespace}
      namespace={namespace}
      revision={revision}
      writable={writable}
    />
  );
}
