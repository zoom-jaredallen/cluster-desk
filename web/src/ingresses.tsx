import { traceLink } from "./operation-links";
import { useVisibleRefresh } from "./use-visible-refresh";
import { applicationName } from "./brand";
import { ArrowRight, Plus, RefreshCw, Route, Unplug } from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { useEffect, useState } from "react";
import type { IngressList, IngressSummary } from "./api/generated";
import {
  NameList,
  PageActions,
  Pair,
  ResourceContext,
  Status,
} from "./components";
import { IngressEditor } from "./ingress-editor";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import "./network-detail.css";
import "./ingresses.css";

const ingressQuery = () => new URLSearchParams(location.hash.split("?")[1]);

function ingressLink(query: URLSearchParams) {
  return "#/ingresses" + (query.size ? "?" + query : "");
}

export function ingressLocation() {
  const query = ingressQuery();
  return {
    name: query.get("ingress") || "",
    ns: query.get("scope") || query.get("namespace") || "",
    create: query.get("create") === "1",
    service: query.get("service") || "",
    certificate: query.get("certificate") || "",
  };
}

export function ingressBack() {
  const query = ingressQuery();
  for (const key of ["scope", "ingress", "create", "service", "certificate"])
    query.delete(key);
  return ingressLink(query);
}

function ingressDetailLink(ns: string, name: string) {
  const query = new URLSearchParams(ingressBack().split("?")[1]);
  query.set("scope", ns);
  query.set("ingress", name);
  return ingressLink(query);
}

function relatedLink(page: string, ns: string, key: string, name: string) {
  const query = new URLSearchParams({ scope: ns, [key]: name });
  const filter = ingressQuery().get("namespace");
  if (filter) query.set("namespace", filter);
  return "#/" + page + "?" + query;
}

const routeStatus = (row: IngressSummary) =>
  row.withdrawing
    ? "Withdrawing"
    : row.addresses.length
      ? "Address reported"
      : "Address pending";

const routeOwner = (row: IngressSummary) =>
  row.managed ? applicationName() : "External";

function IngressDirectory({ items }: { items: IngressSummary[] }) {
  const view = useRows({
    name: "Ingresses",
    rows: items,
    searchLabel: "Search Ingresses",
    placeholder: "Search names, hosts or Services",
    share: true,
    initialOrder: "name:asc",
    extra: (row) => row.rules.flatMap((rule) => [rule.service, rule.path]),
    facets: [
      {
        key: "class",
        label: "Class",
        all: "All classes",
        value: (row) => row.className,
      },
      {
        key: "owner",
        label: "Ownership",
        all: "All owners",
        value: routeOwner,
      },
    ],
    columns: [
      {
        key: "name",
        label: "Ingress",
        value: (row) => row.name,
        render: (row) => (
          <>
            <a href={ingressDetailLink(row.namespace, row.name)}>{row.name}</a>
            <small>
              {row.namespace} · {routeOwner(row)}
            </small>
          </>
        ),
      },
      {
        key: "hosts",
        label: "Hosts",
        value: (row) => row.rules.map((rule) => rule.host).join(", "),
        render: (row) => (
          <NameList
            items={[
              ...new Set(row.rules.map((rule) => rule.host || "Any host")),
            ]}
            label="hosts"
          />
        ),
      },
      {
        key: "class",
        label: "Class",
        value: (row) => row.className || "Unspecified",
      },
      {
        key: "tls",
        label: "TLS",
        value: (row) => (row.tls.length ? "Configured" : "—"),
      },
      {
        key: "status",
        label: "Controller address",
        value: routeStatus,
        render: (row) => <Status value={routeStatus(row)} />,
      },
    ],
  });
  return (
    <RowTable
      view={view}
      rowKey={(row) => row.namespace + "/" + row.name}
      empty="No Ingresses in this scope."
    />
  );
}

function IngressDetail({ row, operationsEnabled }: { row: IngressSummary; operationsEnabled: boolean }) {
  return (
    <div className="network-detail">
      <ResourceContext
        icon={<Route />}
        kind="Ingress"
        namespace={row.namespace}
        status={routeStatus(row)}
      >
        <span>{row.tls.length ? "TLS configured" : "No TLS configured"}</span>
      </ResourceContext>
      {operationsEnabled && row.uid && <a href={traceLink({ ...row, kind: "Ingress" })}>Trace application</a>}
      <div className="ingress-paths">
        <section className="panel">
          <h2>Routing rules</h2>
          {row.rules.length === 0 ? (
            <p>No routing rules.</p>
          ) : (
            <ul className="ingress-rules">
              {row.rules.map((rule, i) => (
                <li key={i}>
                  <div>
                    <strong>
                      {rule.pathType === "Default"
                        ? "Default backend"
                        : rule.host || "Any host"}
                    </strong>
                    {rule.path && (
                      <span>
                        {rule.path} · {rule.pathType || "Controller-defined"}
                      </span>
                    )}
                  </div>
                  <ArrowRight size={17} aria-hidden="true" />
                  <div>
                    {rule.service ? (
                      <span>
                        Service{" "}
                        <a
                          href={relatedLink(
                            "load-balancers",
                            row.namespace,
                            "service",
                            rule.service,
                          )}
                        >
                          {rule.service}
                        </a>
                        {rule.portName || rule.port
                          ? " · " + (rule.portName || rule.port)
                          : ""}
                      </span>
                    ) : (
                      <span>{rule.resource || "Backend unspecified"}</span>
                    )}
                    {rule.diagnostic && <small>{rule.diagnostic}</small>}
                  </div>
                </li>
              ))}
            </ul>
          )}
        </section>
        {row.tls.length > 0 && (
          <section className="panel">
            <h2>TLS</h2>
            {row.certificate && (
              <Pair name="Certificate">
                <a
                  href={relatedLink(
                    "certificates",
                    row.namespace,
                    "certificate",
                    row.certificate,
                  )}
                >
                  {row.certificate}
                </a>
              </Pair>
            )}
            {row.tls.map((tls, i) => (
              <div key={i} className="ingress-tls-binding">
                <Pair name="Hosts">
                  {tls.hosts.join(", ") || "Controller default"}
                </Pair>
                <Pair name="TLS Secret">
                  {tls.secret || "Controller default certificate"}
                </Pair>
              </div>
            ))}
          </section>
        )}
      </div>
      <section className="panel ingress-details" aria-label="Ingress overview">
        <h2>Controller</h2>
        <Pair name="Ingress class">{row.className || "Unspecified"}</Pair>
        <Pair name="Management source">
          {row.withdrawing ? "Withdrawal pending" : routeOwner(row)}
        </Pair>
        <Pair name="Addresses">{row.addresses.join(", ") || "Pending"}</Pair>
        <p>
          Client reachability unverified. Test DNS and access from a client.
        </p>
        {!row.managed && !row.withdrawing && (
          <p>This Ingress is read-only here. Manage it at its source.</p>
        )}
      </section>
    </div>
  );
}

export function Ingresses({
  operationsEnabled = false,
  namespace,
  revision,
  writable,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
  operationsEnabled?: boolean;
}) {
  const route = ingressLocation();
  const [tick, refresh] = useState(0);
  const [create, startCreation] = useState(false);
  const [withdraw, startWithdrawal] = useState<IngressSummary>();
  const [pending, track] = useState<{
    namespace: string;
    name: string;
    uid: string;
  }>();
  const [dismissedCreate, dismissCreate] = useState("");
  const detailsPath =
    route.name && route.ns
      ? "/api/v1/namespaces/" +
        encodeURIComponent(route.ns) +
        "/ingresses/" +
        encodeURIComponent(route.name)
      : "";
  const details = useData<IngressSummary>(detailsPath, revision + tick);
  const list = useData<IngressList>(
    route.name
      ? ""
      : "/api/v1/ingresses" +
          (namespace ? "?" + new URLSearchParams({ namespace }) : ""),
    revision + tick,
  );
  const linkedCreate = route.create && location.hash !== dismissedCreate;
  const editing =
    writable && (withdraw || (!route.name && (create || linkedCreate)));
  const isPending =
    pending?.namespace === route.ns && pending?.name === route.name;
  const row = details.data;

  useVisibleRefresh(editing ? 0 : isPending ? 3000 : 30000, () => refresh(n => n + 1));

  useEffect(() => {
    if (!isPending || details.busy) return;
    if (details.status === 404 || (row && row.uid !== pending?.uid)) {
      track(undefined);
      location.hash = ingressBack();
    }
  }, [isPending, details.busy, details.status, pending?.uid, row]);

  function closeEditor() {
    if (linkedCreate) {
      dismissCreate(location.hash);
      history.replaceState(history.state, "", ingressBack());
    }
    startCreation(false);
    startWithdrawal(undefined);
  }

  const load = route.name ? details : list;
  const error =
    !detailsPath && route.name
      ? "Select a namespace to open this Ingress."
      : load.status === 403
        ? "Ingress access denied. Check your Kubernetes permissions."
        : load.status === 404
          ? route.name
            ? "This Ingress is no longer available."
            : "The Ingress API is unavailable."
          : load.error
            ? "Could not load Ingresses. Refresh to try again."
            : "";

  return (
    <div className="ingress-page">
      {writable && (
        <PageActions>
          {!route.name ? (
            <IconButton
              name="Create ingress"
              icon={<Plus />}
              className="primary"
              onClick={() => startCreation(true)}
            />
          ) : row?.managed && !row.withdrawing && !isPending ? (
            <IconButton
              name="Withdraw ingress"
              icon={<Unplug />}
              className="destructive"
              onClick={() => startWithdrawal(row)}
            />
          ) : null}
        </PageActions>
      )}
      {editing && (
        <IngressEditor
          namespace={
            withdraw?.namespace || (linkedCreate ? route.ns : "") || namespace
          }
          initial={withdraw}
          service={linkedCreate ? route.service : ""}
          certificate={linkedCreate ? route.certificate : ""}
          close={closeEditor}
          done={(result) => {
            closeEditor();
            refresh((n) => n + 1);
            if (withdraw) track(result);
            else
              location.hash = ingressDetailLink(result.namespace, result.name);
          }}
        />
      )}
      {isPending && (
        <p role="status">
          Withdrawal accepted. Waiting for the Ingress to be removed.
        </p>
      )}
      {error ? (
        <div className="panel ingress-details">
          <p role="alert">{error}</p>
          <IconButton
            name="Refresh"
            icon={<RefreshCw />}
            onClick={() => refresh((n) => n + 1)}
          />
        </div>
      ) : route.name && row ? (
        <IngressDetail row={row} operationsEnabled={operationsEnabled} />
      ) : !route.name && list.data ? (
        <IngressDirectory items={list.data.items} />
      ) : (
        <p role="status">Loading Ingresses…</p>
      )}
    </div>
  );
}
