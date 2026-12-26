import { ChevronDown, ChevronRight, RefreshCw, ArrowLeft } from "lucide-react";
import { useState, type KeyboardEvent } from "react";
import type { ApplicationTrace as Trace, ApplicationTraceNode } from "./api/generated";
import { Status, Warnings } from "./components";
import { useData } from "./use-data";
import { appendTrace, orderTrace } from "./application-trace-order";
import "./application-trace.css";

type TraceProps = {
  namespace: string;
  kind: string;
  name: string;
  uid: string;
  openPod: (namespace: string, name: string, uid: string) => void;
  back?: () => void;
};

const healthLabel = {
  ready: "Ready",
  failed: "Failed",
  unknown: "Unknown",
  observed: "Observed",
  scaledDown: "Scaled to zero",
  unsupported: "Unsupported",
};

function Dependencies({ graph, openPod }: { graph: Trace; openPod: TraceProps["openPod"] }) {
  const [tree, setTree] = useState(true);
  const [collapsed, setCollapsed] = useState(new Set<string>());
  const rows = orderTrace(graph, tree ? collapsed : undefined);
  function toggle(id: string) {
    const next = new Set(collapsed);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    setCollapsed(next);
  }
  function navigate(event: KeyboardEvent<HTMLOListElement>) {
    if (!tree || event.altKey || event.ctrlKey || event.metaKey) return;
    const items = [...event.currentTarget.querySelectorAll<HTMLElement>("[data-trace-row]")];
    const i = items.indexOf(event.target as HTMLElement);
    if (i < 0) return;
    const row = rows[i];
    const open = row.branch && !collapsed.has(row.node.id);
    let next = i;
    switch (event.key) {
      case "Home": next = 0; break;
      case "End": next = rows.length - 1; break;
      case "ArrowDown": next++; break;
      case "ArrowUp": next--; break;
      case "ArrowLeft":
        if (open) toggle(row.node.id);
        else while (next > 0 && rows[next].depth >= row.depth) next--;
        break;
      case "ArrowRight":
        if (row.branch && !open) toggle(row.node.id);
        else if (rows[i + 1]?.depth > row.depth) next++;
        break;
      default: return;
    }
    event.preventDefault();
    items[next]?.focus();
  }
  return (
    <section className="panel" aria-label="Dependencies">
      <div className="panel-head">
        <h2>Dependencies</h2>
        <div className="trace-switch" role="group" aria-label="Dependency view">
          <button aria-pressed={tree} onClick={() => setTree(true)}>Tree</button>
          <button aria-pressed={!tree} onClick={() => setTree(false)}>Ordered list</button>
        </div>
      </div>
      <ol className={tree ? "trace-tree" : "trace-ordered"} onKeyDown={navigate}>
        {rows.map(({ node, depth, branch, links }) => {
          const title = node.kind + " " + node.name;
          const expanded = !collapsed.has(node.id);
          return (
            <li key={node.id}>
              <div className="trace-row" style={{ paddingInlineStart: tree ? `min(${depth * 1.35 + 0.75}rem, ${depth * 3 + 3}%)` : undefined }}>
                <div>
                  {tree && branch ? (
                    <button className="text trace-branch" data-trace-row aria-expanded={expanded} onClick={() => toggle(node.id)}>
                      {expanded ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
                      {title}
                    </button>
                  ) : (
                    <strong data-trace-row tabIndex={tree ? 0 : undefined}>{title}</strong>
                  )}
                  {links.map(({ parent, evidence }) => (
                    <small key={parent.id + evidence}>{evidence} · {parent.kind} {parent.name}</small>
                  ))}
                </div>
                <div className="trace-health">
                  <Status value={healthLabel[node.health]} />
                  <span>{node.reason}</span>
                </div>
                {node.kind === "Pod" && (
                  <button onClick={() => openPod(node.namespace, node.name, node.uid)}>Pod diagnostics</button>
                )}
              </div>
            </li>
          );
        })}
      </ol>
    </section>
  );
}

function TraceResults({ graph, openPod }: { graph: Trace; openPod: TraceProps["openPod"] }) {
  const nodes = new Map<string, ApplicationTraceNode>(graph.nodes.map((n) => [n.id, n]));
  const paths = [...graph.paths].sort((a,b) => Number(b.health==="failed")-Number(a.health==="failed"));
  return <>
    <Warnings items={graph.warnings} summary="Incomplete trace" />
    {paths.length > 0 && <section className="panel" aria-label="Path health">
      <div className="panel-head">
        <h2>Path health</h2>
        <small>Observed <time dateTime={graph.observedAt}>{new Date(graph.observedAt).toLocaleString()}</time></small>
      </div>
      <ul className="trace-paths">
        {paths.map((path, i) => {
          const backend = path.backend && nodes.get(path.backend);
          const failure = path.firstFailure && nodes.get(path.firstFailure);
          return <li key={i}>
            <div><strong>{path.label || "Default path"}</strong>{backend && backend.id !== graph.root && <small>Service {backend.name}</small>}</div>
            <Status value={healthLabel[path.health]} />
            <div>
              {failure && <strong>First failure · {failure.kind} {failure.name}</strong>}
              {path.reason}
            </div>
          </li>;
        })}
      </ul>
      <p>Readiness does not verify external DNS or application reachability.</p>
    </section>}
    <Dependencies graph={graph} openPod={openPod} />
  </>;
}

function TracePage({ namespace, kind, name, uid, openPod, back }: TraceProps) {
  const [revision, setRevision] = useState(0);
  const [previous, setPrevious] = useState<Trace>();
  const query = new URLSearchParams({ kind, name, uid });
  if (previous?.continue) query.set("continue", previous.continue);
  const url = `/api/v1/namespaces/${encodeURIComponent(namespace)}/operations/application-trace?${query}`;
  const { data, busy, error } = useData<Trace>(url, revision, String(revision));
  const graph = previous && data ? appendTrace(previous, data) : data;
  function refresh() {
    setPrevious(undefined);
    setRevision(revision + 1);
  }
  return (
    <article className="application-trace">
      <header>
        {back && <button onClick={back}><ArrowLeft size={16} />Back</button>}
        <div><h2>{kind} {name}</h2><small>Namespace {namespace}</small></div>
        <button onClick={refresh} disabled={busy}><RefreshCw size={16}/>Refresh trace</button>
      </header>
      {busy && <p role="status">Reading application dependencies…</p>}
      {(error || (data && !graph)) && <div role="alert" className="error">{error || "The trace changed. Refresh the trace."}</div>}
      {graph && <>
        <TraceResults graph={graph} openPod={openPod} />
        {graph.continue && <button className="trace-more" onClick={() => setPrevious(graph)}>Load more dependencies</button>}
      </>}
    </article>
  );
}

export function ApplicationTrace(props: TraceProps) {
  return <TracePage key={JSON.stringify([props.namespace, props.kind, props.name, props.uid])} {...props} />;
}

export default ApplicationTrace;
