import { applicationName } from "./brand";
import { DNSSetup } from "./dns-setup";
import { Globe, Pencil, Plus, Trash2 } from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type {
  DNSDestination,
  DNSDestinations,
  DNSIntent,
  DNSRecord,
} from "./api/generated";
import {
  NameList,
  PageActions,
  Pair,
  ResourceContext,
  Status,
  Warnings,
} from "./components";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import { useActivityRead } from "./activity-history";
import { useRecords } from "./dns-api";
import {
  audience,
  mode,
  observation,
  queryKey,
  recordKey,
  removal,
  reviewAllowed,
  safeGit,
  title,
} from "./dns-model";
import { dnsLink } from "./dns-navigation";
import { Lookup, type Samples } from "./dns-lookup";
import { Editor, type Change } from "./dns-editor";
import "./network-detail.css";
import "./dns.css";

function DestinationDetails({
  d,
  setup,
}: {
  d: DNSDestination;
  setup?: () => void;
}) {
  return (
    <section className="panel dns-section">
      <div className="dns-heading">
        <h3>{d.id}</h3>
        <Status value={d.status} />
      </div>
      {d.message && <p>{d.message}</p>}
      <Pair name="Zone">{d.zone || "Discovered sources"}</Pair>
      <Pair name="Audience">{audience(d)}</Pair>
      <Pair name="Publisher">
        {d.kind === "core" ? "CoreDNS" : "ExternalDNS"}
        {d.kind === "external" && d.provider && " · " + d.provider}
      </Pair>
      <Pair name="Changes">
        {mode(d)}
        {!d.canReview && " · Review unavailable"}
      </Pair>
      {d.policy && <Pair name="Policy">{d.policy}</Pair>}
      <Pair name="Record types">
        {d.types?.join(", ") || "No types advertised"}
      </Pair>
      {d.kind === "external" && (
        <Pair name="Endpoint namespaces">
          <NameList items={d.namespaces ?? []} label="namespaces" />
        </Pair>
      )}
      <Pair name="Resolver check">
        {d.canLookup ? "Available" : "Unavailable"}
      </Pair>
      {safeGit(d.gitURL) && (
        <p>
          <a href={safeGit(d.gitURL)} target="_blank" rel="noreferrer">
            Open Git source
          </a>
        </p>
      )}
      {setup && (
        <button className="primary" onClick={setup}>
          Prepare zone setup
        </button>
      )}
      <p>
        <a href={dnsLink({ destination: d.id, tab: "", page: "" })}>
          View records
        </a>
      </p>
    </section>
  );
}

const source = (r: DNSRecord) =>
  [r.namespace, r.sourceName].filter(Boolean).join("/");
function Source({ row: r }: { row: DNSRecord }) {
  const kind = r.sourceKind.toLowerCase(),
    label =
      r.sourceKind +
      " " +
      (kind === "configmap" && !r.namespace ? "kube-system/" : "") +
      source(r);
  if (!["service", "ingress"].includes(kind)) return <>{label}</>;
  const q = new URLSearchParams({
    scope: r.namespace ?? "",
    [kind]: r.sourceName,
  });
  return (
    <a
      href={
        "#/" + (kind === "service" ? "load-balancers" : "ingresses") + "?" + q
      }
    >
      {label}
    </a>
  );
}

function History({ row, revision }: { row: DNSRecord; revision: number }) {
  const query = new URLSearchParams({
    resource: row.destination + "/" + row.name,
    namespace: row.namespace ?? "",
    limit: "10",
  });
  const log = useActivityRead("/api/v1/activity?" + query, revision);
  // Older servers can return the entire visible log.
  const entries =
    log.data?.items?.filter(
      (e) =>
        e.resource === row.destination + "/" + row.name &&
        (e.namespace ?? "") === (row.namespace ?? ""),
    ) ?? [];
  return (
    <section className="panel dns-section">
      <h2>Recent requests</h2>
      {log.error ? (
        <p role="alert">
          Activity is unavailable. Check your access and refresh.
        </p>
      ) : !log.data ? (
        <p>Loading Activity…</p>
      ) : entries.length ? (
        <ul>
          {entries.slice(0, 10).map((e) => (
            <li key={e.requestId}>
              <details>
                <summary>
                  {e.status >= 200 && e.status < 300
                    ? "Request accepted"
                    : "Request unsuccessful"}{" "}
                  · {e.actor} · {new Date(e.time).toLocaleString()}
                </summary>
                {e.action} · HTTP {e.status}
              </details>
            </li>
          ))}
        </ul>
      ) : (
        <p>No matching requests in the available Activity history.</p>
      )}
      <p>
        <a href="#/activity">Open Activity</a>
      </p>
    </section>
  );
}

function Directory({
  rows,
  d,
  samples,
  now,
  remember,
  partial,
}: {
  rows: DNSRecord[];
  d: DNSDestination;
  samples: Samples;
  now: number;
  remember: (key: string) => void;
  partial: boolean;
}) {
  const sample = (r: DNSRecord) => samples[queryKey(d.id, r.name, r.type)];
  const state = (r: DNSRecord) => observation(r.values ?? [], sample(r), now);
  const view = useRows({
    name: "DNS records",
    rows,
    share: true,
    sharePage: true,
    initialOrder: "name:asc",
    initialSize: 25,
    collapseFacets: "phone",
    placeholder: "Search names, targets or sources",
    extra: (r) => [r.owner],
    facets: [
      {
        key: "kind",
        label: "Record type",
        all: "All types",
        value: (r) => r.type,
      },
      {
        key: "origin",
        label: "Source kind",
        all: "All sources",
        value: (r) => r.sourceKind,
      },
    ],
    columns: [
      {
        key: "name",
        label: "Name",
        value: (r) => r.name,
        render: (r) => (
          <a
            aria-label={
              r.name + " · " + r.type + " · " + r.sourceKind + " " + source(r)
            }
            data-dns-key={recordKey(r)}
            href={dnsLink({
              destination: d.id,
              record: r.name,
              source: recordKey(r),
            })}
            onClick={() => remember(recordKey(r))}
          >
            {r.name}
          </a>
        ),
      },
      { key: "type", label: "Type", value: (r) => r.type },
      {
        key: "target",
        label: "Requested target",
        value: (r) => r.values?.join(", "),
        render: (r) =>
          r.values?.length ? (
            <NameList items={r.values} label="targets" />
          ) : (
            "Controller selected"
          ),
      },

      {
        key: "source",
        label: "Source",
        value: (r) => r.sourceKind + " " + source(r),
        render: (r) => (
          <>
            {r.sourceKind}
            <small>{source(r)}</small>
          </>
        ),
      },
      {
        key: "state",
        label: "Last observation",
        value: state,
        render: (r) => (
          <>
            {state(r)}
            <small>
              {sample(r)
                ? new Date(sample(r).observedAt).toLocaleString()
                : "No lookup yet"}
            </small>
          </>
        ),
      },
    ],
  });
  return (
    <div className="panel dns-records">
      <RowTable
        view={view}
        rowKey={recordKey}
        empty={
          partial ? (
            "No records could be shown from the available sources. Check the warnings and refresh."
          ) : (
            <>
              No requested records.{" "}
              <a href={dnsLink({ tab: "domains", page: "" })}>Check domains</a>
              {d.canLookup && (
                <>
                  {" "}
                  or{" "}
                  <a href={dnsLink({ tab: "diagnostics", page: "" })}>
                    look up a name
                  </a>
                </>
              )}
              .
            </>
          )
        }
      />
    </div>
  );
}

export default function DNS({
  admin,
  namespace,
  revision,
  writable,
  vms,
}: {
  admin: boolean;
  namespace: string;
  revision: number;
  writable: boolean;
  vms: boolean;
}) {
  const q = new URLSearchParams(location.hash.split("?")[1]);
  const view = q.get("tab");
  const tab =
      view === "providers" || view === "destinations"
        ? "domains"
        : view === "lookup"
          ? "diagnostics"
          : view || "records",
    detail = q.get("record"),
    sourceKey = q.get("source");
  const [tick, refresh] = useState(0),
    [change, edit] = useState<Change>(),
    [notice, notify] = useState(""),
    [saved, setSaved] = useState<DNSIntent>();
  const [samples, setSamples] = useState<Samples>({}),
    [now, setNow] = useState(Date.now);
  const rev = revision + tick;
  const [discover, setDiscover] = useState(false);
  const destinations = useData<DNSDestinations>(
    "/api/v1/dns/destinations" + (admin && discover ? "?discover=true" : ""),
    rev,
  );
  const items = destinations.data?.items ?? [];
  const d =
    items.find((x) => x.id === q.get("destination")) ??
    (!q.has("destination") ? items[0] : undefined);
  const needsScope = !admin && !d?.namespaces.includes(namespace);
  const records = useRecords(
    !needsScope && tab === "records" && d?.policy !== "bootstrap"
      ? (d?.id ?? "")
      : "",
    d?.kind === "external" ? namespace : "",
    rev,
  );
  const row = records?.items.find(
    (r) => r.name === detail && recordKey(r) === sourceKey,
  );
  const returnTo = useRef<{ y: number; key: string } | null>(null);
  useLayoutEffect(() => {
    if (detail) {
      window.scrollTo(0, 0);
      return;
    }
    if (!returnTo.current || !records || records.busy) return;
    const { y, key } = returnTo.current;
    document
      .querySelector<HTMLElement>('[data-dns-key="' + CSS.escape(key) + '"]')
      ?.focus({ preventScroll: true });
    window.scrollTo(0, y);
    returnTo.current = null;
  }, [detail, records]);
  useEffect(() => {
    edit(undefined);
  }, [tab, detail, d?.id]);
  useEffect(() => {
    // Repaint only when a sampled answer expires. No background DNS queries.
    const next = Math.min(
      ...Object.values(samples)
        .filter((a) => a.status === "answer")
        .map((a) => Date.parse(a.observedAt) + a.ttl * 1000)
        .filter((expiry) => expiry > now),
    );
    if (!Number.isFinite(next)) return;
    const timer = window.setTimeout(
      () => setNow(Date.now()),
      Math.min(next - Date.now(), 2147483647),
    );
    return () => window.clearTimeout(timer);
  }, [samples, now]);
  function rescan() {
    refresh((n) => n + 1);
  }
  const renderDetails = (item: DNSDestination) => (
    <DestinationDetails
      key={item.id}
      d={item}
      setup={
        item.policy === "bootstrap" && reviewAllowed(item, writable)
          ? () => edit({ action: "bootstrap", destination: item.id })
          : undefined
      }
    />
  );
  const canChange = d && reviewAllowed(d, writable) && d.policy !== "bootstrap";
  const lookup = {
    samples,
    now,
    observe: (key: string, answer: Samples[string]) => {
      if (saved && queryKey(saved.destination, saved.name, saved.type) === key)
        notify("");
      setNow(Date.now());
      setSamples((old) => ({ ...old, [key]: answer }));
    },
  };
  if (destinations.error)
    return (
      <p className="error" role="alert">
        {destinations.status === 403
          ? "DNS access denied. Check your role and namespace permissions."
          : "DNS destinations are unavailable. Check the API and refresh."}{" "}
        {destinations.error}
      </p>
    );
  if (!destinations.data) return <p role="status">Loading DNS destinations…</p>;
  return (
    <div className="dns-page">
      {!detail && (
        <nav className="dns-tabs" aria-label="DNS views">
          {(admin
            ? ["Records", "Domains", "Diagnostics"]
            : ["Records", "Domains"]
          ).map((label) => (
            <a
              key={label}
              aria-current={tab === label.toLowerCase() ? "page" : undefined}
              href={dnsLink({
                tab: label === "Records" ? "" : label.toLowerCase(),
                lookup: "",
                type: "",
              })}
            >
              {label}
            </a>
          ))}
        </nav>
      )}
      {notice && (
        <div role="status" className="notice">
          {notice} <button onClick={() => notify("")}>Dismiss</button>
        </div>
      )}
      {tab === "domains" && admin && writable ? (
        <DNSSetup
          revision={revision}
          items={items}
          details={renderDetails}
          done={(message) => {
            notify(message);
            rescan();
          }}
        />
      ) : !items.length ? (
        <section className="panel dns-section">
          <h2>No enrolled destinations</h2>
          {admin ? (
            <>
              <p>
                {writable ? (
                  <a href={dnsLink({ tab: "domains" })}>
                    Set up CoreDNS or install ExternalDNS
                  </a>
                ) : (
                  `Ask a ${applicationName()} administrator to enroll a DNS destination.`
                )}
              </p>
              <button
                onClick={() => {
                  setDiscover(true);
                  refresh((n) => n + 1);
                }}
              >
                Check installed controllers
              </button>
              <ul aria-live="polite">
                {destinations.data.hints?.map((hint) => (
                  <li key={hint}>{hint}</li>
                ))}
              </ul>
            </>
          ) : (
            <p>
              Ask an administrator to enroll an ExternalDNS destination for your
              namespace.
            </p>
          )}
        </section>
      ) : tab === "domains" ? (
        <div className="network-detail">{items.map(renderDetails)}</div>
      ) : !d ? (
        <p role="alert">
          This destination is unavailable.{" "}
          <a href={dnsLink({ tab: "domains", destination: "" })}>
            Choose a destination
          </a>
          .
        </p>
      ) : (
        <>
          {!detail && (
            <div className="dns-picker">
              <label className="field">
                Destination
                <select
                  value={d.id}
                  onChange={(e) => {
                    location.hash = dnsLink({
                      destination: e.target.value,
                      page: "",
                      lookup: "",
                      type: "",
                    });
                  }}
                >
                  {items.map((item) => (
                    <option key={item.id} value={item.id}>
                      {title(item)}
                    </option>
                  ))}
                </select>
              </label>
              <span>
                {d.kind === "external" ? "Controller" : "Zone"}{" "}
                <Status value={d.status} /> · {mode(d)}
              </span>
            </div>
          )}
          {d.status !== "ready" ? (
            d.message && <p role="status">{d.message}</p>
          ) : (
            <div className="dns-state">
              {d.kind === "external" && (
                <span>Provider publication has not been checked.</span>
              )}
              <details key={d.id}>
                <summary>
                  {d.kind === "external"
                    ? "Controller details"
                    : "Zone details"}
                </summary>
                {d.message && <p>{d.message}</p>}
                <p>
                  {d.kind === "core"
                    ? "Pods use cluster DNS. Custom resolvers may return different answers."
                    : "This list excludes records created directly at the provider."}
                </p>
              </details>
            </div>
          )}
          {needsScope ? (
            <p role="status">Choose a namespace listed under Domains.</p>
          ) : admin && tab === "diagnostics" ? (
            <Lookup
              key={JSON.stringify([d.id, q.get("lookup"), q.get("type")])}
              destination={d}
              {...lookup}
              saved={saved}
              initialName={q.get("lookup") ?? ""}
              initialType={q.get("type") ?? "A"}
            />
          ) : d.policy === "bootstrap" ? (
            <p>
              Set up this zone in{" "}
              <a href={dnsLink({ tab: "domains" })}>Domains</a> before adding
              records.
            </p>
          ) : (
            <>
              {records?.error && (
                <p className="error" role="alert">
                  {records.error} Refresh to retry.
                </p>
              )}
              {!!records?.warnings.length && (
                <>
                  <p role="status">
                    Partial DNS inventory. Check the unavailable sources and
                    refresh.
                  </p>
                  <Warnings items={records.warnings} />
                </>
              )}
              {!records || (records.busy && !records.items.length) ? (
                <p role="status">Loading requested records…</p>
              ) : detail ? (
                row ? (
                  <div className="network-detail">
                    {canChange && row.editable && (
                      <PageActions>
                        <IconButton
                          name="Edit record"
                          icon={<Pencil />}
                          onClick={() =>
                            edit({ action: "update", destination: d.id, row })
                          }
                        />
                        <IconButton
                          name={removal(d)}
                          icon={<Trash2 />}
                          onClick={() =>
                            edit({ action: "delete", destination: d.id, row })
                          }
                          className="destructive"
                        />
                      </PageActions>
                    )}
                    <ResourceContext
                      icon={<Globe />}
                      kind={row.type + " record"}
                      namespace={row.namespace}
                    >
                      <span>
                        Destination <strong>{title(d)}</strong>
                      </span>
                    </ResourceContext>
                    <section className="panel dns-section">
                      <h2>Requested record</h2>
                      <Pair name="Targets">
                        {row.values?.join(", ") || "Controller selected"}
                      </Pair>
                      <Pair name="TTL">
                        {row.ttl ? row.ttl + " s" : "Unknown"}
                      </Pair>
                    </section>
                    <Lookup
                      key={recordKey(row)}
                      destination={d}
                      record={row}
                      {...lookup}
                    />
                    <section className="panel dns-section">
                      <h2>Ownership</h2>
                      <Pair name="Source">
                        <Source row={row} />
                      </Pair>
                      <Pair name="Owner">{row.owner || "Unknown"}</Pair>
                      <Pair name="Revision">{row.revision || "Unknown"}</Pair>
                      {row.message && <p>{row.message}</p>}
                      {!row.message && (!canChange || !row.editable) && (
                        <p>
                          Read only here. Make changes at the owning source.
                        </p>
                      )}
                      {safeGit(d.gitURL) && (
                        <p>
                          <a
                            href={safeGit(d.gitURL)}
                            target="_blank"
                            rel="noreferrer"
                          >
                            Open Git source
                          </a>
                        </p>
                      )}
                    </section>
                    <History row={row} revision={rev} />
                  </div>
                ) : (
                  <p role="status">
                    This source is no longer visible in the selected scope.{" "}
                    <a href={dnsLink()}>Return to records</a>.
                  </p>
                )
              ) : (
                <>
                  {canChange && (
                    <PageActions>
                      <IconButton
                        name="Create record"
                        icon={<Plus />}
                        className="primary"
                        onClick={() =>
                          edit({ action: "create", destination: d.id })
                        }
                      />
                    </PageActions>
                  )}
                  {(!records.error || records.items.length > 0) && (
                    <Directory
                      rows={records.items}
                      d={d}
                      samples={samples}
                      now={now}
                      partial={!!records.warnings.length || !!records.error}
                      remember={(key) => {
                        returnTo.current = { y: window.scrollY, key };
                      }}
                    />
                  )}
                </>
              )}
            </>
          )}
        </>
      )}
      {change && (
        <Editor
          change={change}
          destinations={items}
          live={row}
          loading={!!records?.busy || destinations.busy}
          writable={writable}
          namespace={namespace}
          vms={vms}
          refresh={rescan}
          close={() => edit(undefined)}
          done={(_message, intent) => {
            edit(undefined);
            setSaved(intent);
            notify(
              intent.action === "delete"
                ? "Source removed. Provider records and cached answers may remain."
                : "Source saved.",
            );
            rescan();
            setSamples((old) => {
              const next = { ...old };
              delete next[
                queryKey(intent.destination, intent.name, intent.type)
              ];
              return next;
            });
            location.hash = dnsLink({
              destination: intent.destination,
              tab: "diagnostics",
              lookup: intent.name,
              type: intent.type,
            });
          }}
        />
      )}
    </div>
  );
}
