import { ServiceEditor } from "./load-balancer-editor";
import { useEffect, useState } from "react";
import type { LBList, LBService, LBBackend, LBPort } from "./api/generated";
import { NameList, Pair, Warnings, PageActions } from "./components";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import "./load-balancers.css";
const query = () => new URLSearchParams(location.hash.split("?")[1]);
const url = (q: URLSearchParams) =>
  "#/load-balancers" + (q.size ? "?" + q : "");
export function lbLocation() {
  const q = query();
  return {
    name: q.get("service") || "",
    ns: q.get("scope") || q.get("namespace") || "",
    tab: q.get("tab") || "Overview",
  };
}
export function lbBack() {
  const q = query();
  for (const key of ["service", "scope", "tab", "create", "target"])
    q.delete(key);
  return url(q);
}
export function lbLink(ns: string, name: string) {
  const q = query();
  q.set("scope", ns);
  q.set("service", name);
  q.delete("tab");
  return url(q);
}
export const lbPath = (ns: string) =>
  "/api/v1/namespaces/" + encodeURIComponent(ns) + "/load-balancers";
const port = (p: LBPort) =>
  p.protocol +
  " " +
  p.port +
  " → " +
  p.target +
  (p.nodePort ? " · node " + p.nodePort : "");
const counts = (s: LBService) =>
  s.known ? s.ready + " / " + s.total : "Unknown";

const isWorkload = (kind: string) =>
  kind === "Deployment" || kind === "StatefulSet";

function ServiceTarget({
  service,
  workloadsEnabled,
}: {
  service: LBService;
  workloadsEnabled: boolean;
}) {
  if (!service.target) return <>See selector</>;
  if (isWorkload(service.kind)) {
    const label = service.kind + " " + service.target;
    const q = new URLSearchParams({
      namespace: service.namespace,
      q: service.target,
      kind: service.kind,
    });
    return workloadsEnabled ? (
      <a href={"#/workloads?" + q}>{label}</a>
    ) : (
      <>{label}</>
    );
  }
  return (
    <>
      {service.kind} {service.target}
    </>
  );
}
function Directory({
  ns,
  revision,
  paused,
  workloadsEnabled,
}: {
  ns: string;
  revision: number;
  paused: boolean;
  workloadsEnabled: boolean;
}) {
  const [items, set] = useState<LBService[]>([]),
    [warnings, warn] = useState<string[]>([]),
    [busy, loading] = useState(true);
  const [all, show] = useState(query().get("view") === "all");
  useEffect(() => {
    const a = new AbortController();
    let timer: number;
    function schedule() {
      timer = window.setTimeout(() => {
        if (document.hidden || paused) schedule();
        else void read();
      }, 30000);
    }
    async function read() {
      let cursor = "",
        rows: LBService[] = [],
        notes = new Set<string>(),
        seen = new Set<string>();
      try {
        do {
          const q = new URLSearchParams({
            namespace: ns,
            limit: "100",
            cursor,
          });
          const res = await fetch("/api/v1/load-balancers?" + q, {
            signal: a.signal,
            cache: "no-store",
            headers: { Accept: "application/json" },
          });
          if (!res.ok)
            throw Error(
              "Service inventory unavailable (" +
                res.status +
                "). Check namespace access and refresh.",
            );
          const data: LBList = await res.json();
          rows.push(...data.items);
          data.warnings.forEach((x) => notes.add(x));
          cursor = data.cursor;
          if (cursor && seen.has(cursor))
            throw Error("Repeated inventory cursor");
          seen.add(cursor);
        } while (cursor);
        if (!a.signal.aborted) {
          set(rows);
          warn([...notes]);
        }
      } catch (e) {
        if (!a.signal.aborted) {
          set([]);
          warn([String(e)]);
        }
      } finally {
        if (!a.signal.aborted) {
          loading(false);
          schedule();
        }
      }
    }
    void read();
    return () => {
      a.abort();
      clearTimeout(timer);
    };
  }, [ns, revision, paused]);
  const targets = items.filter(
    (s) =>
      isWorkload(s.kind) ||
      [
        "VirtualMachine",
        "VirtualMachineInstance",
        "VirtualMachinePool",
      ].includes(s.kind) ||
      Object.keys(s.selector).some(
        (k) =>
          k.startsWith("kubevirt.io/") ||
          k === "clusterdesk.local/pool-id" ||
          k === "clusterdesk.local/vm-uid",
      ),
  );
  const table = useRows({
    name: "Load balancers",
    searchLabel: "Search load balancers",
    share: true,
    rows: all ? items : targets,
    placeholder: "Search names, addresses or ports",
    extra: (s) => [s.clusterIP, ...s.ports.map((p) => p.name)],
    facets: [
      {
        key: "type",
        label: "Service type",
        all: "All types",
        value: (s) => s.type,
      },
      {
        key: "ns",
        label: "Namespace",
        all: "All namespaces",
        value: (s) => s.namespace,
      },
      {
        key: "owner",
        label: "Ownership",
        all: "All owners",
        value: (s) => s.owner,
      },
      {
        key: "state",
        label: "Status",
        all: "All states",
        value: (s) => s.status,
      },
    ],
    columns: [
      {
        key: "name",
        label: "Service",
        value: (s) => s.name,
        render: (s) => (
          <>
            <a href={lbLink(s.namespace, s.name)}>{s.name}</a>
            <small>{s.owner}</small>
          </>
        ),
      },
      { key: "ns", label: "Namespace", value: (s) => s.namespace },
      { key: "type", label: "Type", value: (s) => s.type },
      {
        key: "target",
        label: "Target",
        value: (s) => (s.target ? s.kind + " " + s.target : "—"),
        render: (s) =>
          s.target ? (
            <ServiceTarget service={s} workloadsEnabled={workloadsEnabled} />
          ) : (
            "—"
          ),
      },
      {
        key: "address",
        label: "Address",
        value: (s) => s.addresses.join(", ") || s.clusterIP,
        render: (s) => (
          <NameList
            items={
              s.addresses.length
                ? s.addresses
                : [s.type === "LoadBalancer" ? "Pending" : s.clusterIP || "—"]
            }
            label="addresses"
          />
        ),
      },
      {
        key: "ports",
        label: "Ports",
        value: (s) => s.ports.map(port).join(", "),
        render: (s) => <NameList items={s.ports.map(port)} label="ports" />,
      },
      {
        key: "ready",
        label: "Ready",
        value: counts,
        sort: (s) => (s.known ? s.ready : null),
      },
      { key: "status", label: "Status", value: (s) => s.status },
    ],
  });
  return (
    <>
      <div className="lb-tabs" aria-label="Service scope">
        {[false, true].map((v) => (
          <button
            key={String(v)}
            aria-pressed={all === v}
            onClick={() => {
              show(v);
              const q = query();
              if (v) q.set("view", "all");
              else q.delete("view");
              history.replaceState(history.state, "", url(q));
            }}
          >
            {v ? "All Services" : "Workload and VM Services"} ·{" "}
            {v ? items.length : targets.length}
          </button>
        ))}
      </div>
      <Warnings items={warnings} />
      <section className="panel">
        <RowTable
          view={table}
          rowKey={(s) => s.uid}
          empty={
            busy
              ? "Loading Services…"
              : all
                ? "No matching Services."
                : "No matching workload or VM Services. Choose All Services to see the full inventory."
          }
        />
      </section>
    </>
  );
}
function Address({ value }: { value: string }) {
  const [message, set] = useState("Copy");
  return (
    <span className="lb-address">
      {value}{" "}
      <button
        aria-label={"Copy " + value}
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(value);
            set("Copied");
          } catch {
            set("Select address to copy");
          }
        }}
      >
        {message}
      </button>
    </span>
  );
}
function Detail({
  s,
  tab,
  workloadsEnabled,
  createIngress,
}: {
  s: LBService;
  tab: string;
  workloadsEnabled: boolean;
  createIngress: string;
}) {
  const backends = useRows<LBBackend>({
    name: "Backends",
    rows: s.backends,
    columns: [
      { key: "vm", label: "Guest or pod", value: (b) => b.vm || b.pod || "—" },
      {
        key: "address",
        label: "Address",
        value: (b) => b.addresses.join(", "),
      },
      { key: "ports", label: "Ports", value: (b) => b.ports.join(", ") },
      { key: "node", label: "Node", value: (b) => b.node },
      { key: "arch", label: "Architecture", value: (b) => b.arch },
      { key: "ready", label: "Ready", value: (b) => b.ready },
      { key: "serving", label: "Serving", value: (b) => b.serving },
      { key: "end", label: "Terminating", value: (b) => b.terminating },
      { key: "probe", label: "Application", value: (b) => b.probe },
    ],
  });
  const ports = useRows<LBPort>({
    name: "Ports",
    rows: s.ports,
    columns: [
      { key: "name", label: "Name", value: (p) => p.name },
      { key: "proto", label: "Protocol", value: (p) => p.protocol },
      { key: "port", label: "Service port", value: (p) => p.port },
      { key: "target", label: "Target port", value: (p) => p.target },
      {
        key: "node",
        label: "Node port",
        value: (p) => p.nodePort || "Automatic or unused",
      },
    ],
  });
  return (
    <>
      <header className="lb-head">
        <div>
          <small>
            {s.namespace} / {s.type}
          </small>
          <h2>{s.name}</h2>
        </div>
        <strong>
          {s.status} · {counts(s)} ready
        </strong>
      </header>
      <div className="lb-tabs" role="tablist" aria-label="Service details">
        {["Overview", "Ports", "Backends", "Events"].map((t) => (
          <button
            role="tab"
            key={t}
            aria-selected={t === tab}
            onClick={() => {
              const q = query();
              q.set("tab", t);
              location.hash = url(q);
            }}
          >
            {t}
          </button>
        ))}
      </div>
      <Warnings items={s.warnings} />
      {s.status === "Address pending" && (
        <p>
          Waiting for the cluster to assign an address. Check Events for port
          conflicts or an unavailable address pool.
        </p>
      )}
      {s.status === "None ready" && (
        <p>
          Inspect Backends for readiness and check that the application is
          listening on the target port.
        </p>
      )}
      {s.status === "No endpoints" && (
        <p>
          Check that the selector matches pod labels and confirm a backend is
          running.
        </p>
      )}
      {s.status === "Withdrawing" && (
        <p role="status">
          Waiting for Kubernetes and the provider to release this Service. Check
          Events if withdrawal stalls.
        </p>
      )}
      <section className="panel" role="tabpanel">
        {tab === "Ports" ? (
          <RowTable view={ports} rowKey={port} empty="No ports" />
        ) : tab === "Backends" ? (
          <RowTable
            view={backends}
            rowKey={(b) => JSON.stringify(b)}
            empty={
              s.known
                ? "No endpoints yet. Check the selector and running replicas."
                : "Endpoint inventory unavailable."
            }
          />
        ) : tab === "Events" ? (
          s.events.length ? (
            s.events.map((e, i) => <p key={i}>{e}</p>)
          ) : (
            <p>No events available.</p>
          )
        ) : (
          <div className="lb-info">
            <Pair name="Cluster address">
              {s.clusterIP && s.clusterIP !== "None" ? (
                <Address key={s.clusterIP} value={s.clusterIP} />
              ) : (
                s.clusterIP || "—"
              )}
            </Pair>
            <Pair name="External addresses">
              {s.addresses.length
                ? s.addresses.map((value) => (
                    <Address key={value} value={value} />
                  ))
                : "—"}
            </Pair>
            <Pair name="Owner">{s.owner}</Pair>
            <Pair name="Target">
              <ServiceTarget service={s} workloadsEnabled={workloadsEnabled} />
            </Pair>
            <Pair name="Session affinity">{s.affinity || "None"}</Pair>
            <Pair name="External traffic policy">{s.traffic || "—"}</Pair>
            <Pair name="Selector">
              {Object.entries(s.selector)
                .map(([k, v]) => k + "=" + v)
                .join(", ") || "No selector"}
            </Pair>
            <p>{s.reason}</p>
            {s.note && <p>{s.note}</p>}
            {createIngress && (
              <p>
                <a href={createIngress}>Create ingress</a>
              </p>
            )}
            {s.manifest && (
              <details>
                <summary>Portable Service manifest</summary>
                <p>
                  Review selectors and ownership before exporting. Controller
                  allocations and Cluster Desk management metadata are omitted.
                </p>
                <pre>{s.manifest}</pre>
                <a
                  download={s.name + ".yaml"}
                  href={
                    "data:text/yaml;charset=utf-8," +
                    encodeURIComponent(s.manifest)
                  }
                >
                  Download YAML
                </a>
              </details>
            )}
            <p>
              Endpoint readiness comes from Kubernetes. Verify application
              responses and network policy separately.
            </p>
          </div>
        )}
      </section>
    </>
  );
}
export function LoadBalancers({
  namespace,
  revision,
  writable,
  workloadsEnabled = false,
  ingressesEnabled = false,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
  workloadsEnabled?: boolean;
  ingressesEnabled?: boolean;
}) {
  const { ns, name, tab } = lbLocation();
  const [tick, set] = useState(0);
  const [editor, open] = useState<
    { initial?: LBService; remove: boolean } | undefined
  >(() => (query().has("create") ? { remove: false } : undefined));
  const [withdrawing, track] = useState<{ path: string; uid: string }>();
  function close() {
    open(undefined);
    if (query().has("create"))
      history.replaceState(history.state, "", lbBack());
  }

  useEffect(() => {
    if (!name) return;
    const id = setInterval(
      () => {
        if (!document.hidden && !editor) set((n) => n + 1);
      },
      withdrawing ? 3000 : 30000,
    );
    return () => clearInterval(id);
  }, [editor, name, withdrawing]);
  const detail = useData<LBService>(
    name && ns ? lbPath(ns) + "/" + encodeURIComponent(name) : "",
    revision + tick,
  );
  useEffect(() => {
    if (!withdrawing) return;
    if (withdrawing.path !== ns + "/" + name) {
      track(undefined);
      return;
    }
    if (
      !detail.busy &&
      (detail.status === 404 ||
        (detail.data && detail.data.uid !== withdrawing.uid))
    ) {
      track(undefined);
      location.hash = lbBack();
    }
  }, [withdrawing, ns, name, detail]);
  const service = detail.data;
  const createIngress =
    writable &&
    ingressesEnabled &&
    service &&
    service.status !== "Withdrawing" &&
    service.type !== "ExternalName" &&
    Object.keys(service.selector).length > 0 &&
    service.ports.some((p) => p.protocol === "TCP")
      ? "#/ingresses?" +
        new URLSearchParams({
          ...(namespace ? { namespace } : {}),
          scope: service.namespace,
          create: "1",
          service: service.name,
        })
      : "";
  return (
    <div className="lb-page">
      {writable && !withdrawing && (
        <PageActions>
          {!name ? (
            <button className="primary" onClick={() => open({ remove: false })}>
              Publish service
            </button>
          ) : detail.data?.managed ? (
            <>
              {detail.data.editable && (
                <button
                  className="primary"
                  onClick={() => open({ initial: detail.data, remove: false })}
                >
                  Edit service
                </button>
              )}
              <button
                onClick={() => open({ initial: detail.data, remove: true })}
              >
                Withdraw
              </button>
            </>
          ) : null}
        </PageActions>
      )}
      {writable && editor && (
        <ServiceEditor
          namespace={editor.initial?.namespace || ns || namespace}
          selection={query().get("target") || ""}
          initial={editor.initial}
          remove={editor.remove}
          close={close}
          done={(scope, service) => {
            close();
            set((n) => n + 1);
            if (service) location.hash = lbLink(scope, service);
            else if (editor.initial)
              track({
                path: scope + "/" + editor.initial.name,
                uid: editor.initial.uid,
              });
          }}
        />
      )}
      {name ? (
        detail.data ? (
          <Detail
            s={detail.data}
            tab={tab}
            workloadsEnabled={workloadsEnabled}
            createIngress={createIngress}
          />
        ) : (
          <p>{detail.error || "Loading Service…"}</p>
        )
      ) : (
        <Directory
          paused={!!editor}
          key={namespace}
          ns={namespace}
          revision={revision + tick}
          workloadsEnabled={workloadsEnabled}
        />
      )}
    </div>
  );
}
