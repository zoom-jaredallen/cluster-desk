import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";
import {
  Archive, Boxes, ChevronRight, Clock3, Container, FileCode2, Layers3, Network, Plus, RefreshCw,
} from "lucide-react";
import type { ComponentSpec, StackList, StackReport, StackRequest } from "./api/generated";
import { ResourceContext } from "./components";
import { ImageUpdates } from "./image-updates";
import { ExchangeUnavailable } from "./json-request";
import { traceLink } from "./operation-links";
import { preferenceKey } from "./preference-key";
import { StackEditor, exportStack } from "./stack-editor";
import {
  LifecycleConflict, LifecycleNotice, LifecycleProblem, LifecycleReview, StackSteps, StepStatus, lifecycleBase,
  lifecyclePost, lifecycleRead, operationPath, useLifecycleSubmit,
} from "./stack-progress";
import { useData } from "./use-data";
import { useVisibleRefresh } from "./use-visible-refresh";
import "./application-lifecycle.css";

const tabs = [
  ["overview", "Overview", Layers3],
  ["updates", "Updates", Container],
  ["path", "Service path", Network],
  ["history", "History", Clock3],
] as const;
type View = (typeof tabs)[number][0];
type Editor = { mode: "compose" | "yaml-import" | "visual"; initial?: StackReport; component?: string };
type StackIntent = { body: StackRequest; result: StackReport; id: string };
type Dirty = boolean | "busy" | "saved";
type Props = { namespace: string; writable: boolean; revision: number; onDirty: (value: Dirty) => void };

const query = () => new URLSearchParams(location.hash.split("?")[1] || "");
const readView = (params: URLSearchParams) => tabs.find(([key]) => key === params.get("view"))?.[0] ?? "overview";
const changeQuery = (updates: Record<string, string | undefined>) => {
  const next = query();
  for (const [key, value] of Object.entries(updates)) {
    if (value) next.set(key, value);
    else next.delete(key);
  }
  location.hash = "#/stacks" + (next.size ? "?" + next : "");
  return next;
};

function recentKey(namespace: string) {
  return preferenceKey("stack-recent-image-receipts." + namespace);
}

function readRecent(namespace: string): string[] {
  try {
    const list = JSON.parse(sessionStorage.getItem(recentKey(namespace)) ?? "[]");
    return Array.isArray(list) ? list.filter(id => typeof id === "string").slice(0, 25) : [];
  } catch { return []; }
}

function rememberReceipt(namespace: string, id: string) {
  const result = [id, ...readRecent(namespace).filter(row => row !== id)].slice(0, 25);
  try { sessionStorage.setItem(recentKey(namespace), JSON.stringify(result)); } catch { /* URL can still reopen the receipt. */ }
  return result;
}

export function ApplicationLifecycle(props: Props) {
  return props.namespace ? <Lifecycle key={props.namespace} {...props} />
    : <section className="lifecycle">
      <header className="lifecycle-heading"><h1>Application stacks</h1><ResourceContext icon={<Layers3 size={16} />} kind="Application lifecycle" /></header>
      <section className="panel lifecycle-panel">
        <h2>Choose a namespace</h2>
        <p>Use the namespace selector in the top bar to view stacks and image updates.</p>
      </section>
    </section>;
}

function ComponentInspector({ component, report, updates, canEdit, edit }: {
  component: ComponentSpec;
  report: StackReport;
  updates: () => void;
  canEdit: boolean;
  edit: () => void;
}) {
  const deployment = component.deployment;
  const steps = report.steps?.filter(step => step.componentId === component.id) ?? [];
  const deployed = steps.find(step => step.kind === "Deployment" && step.uid);
  const service = steps.find(step => step.kind === "Service" && step.uid);
  const path = service ? traceLink({ ...service, namespace: report.namespace }) : undefined;
  const owner = component.owner || (deployed ? "Stack" : "Unknown");
  return <section className="panel lifecycle-panel lifecycle-inspector">
    <h2><Container size={19} /> {component.name}</h2>
    <dl className="lifecycle-facts">
      <div><dt>Container</dt><dd>{component.container}</dd></div>
      <div><dt>Managed by</dt><dd>{owner}</dd></div>
      <div><dt>Image</dt><dd><code>{component.image}</code></dd></div>
      {deployment && <div><dt>Desired replicas</dt><dd>{deployment.replicas}</dd></div>}
      {!!deployment?.servicePort && <div><dt>Internal Service</dt><dd>{deployment.name}:{deployment.servicePort}</dd></div>}
      {!!component.platforms?.length && <div><dt>Linux platforms</dt><dd>{component.platforms.join(" · ")}</dd></div>}
      {!!deployment?.mounts.length && <div><dt>Mounted claims</dt><dd>{deployment.mounts.map(mount =>
        report.draft?.volumes.find(volume => volume.slot === mount.claim)?.claim || mount.claim).join(", ")}</dd></div>}
    </dl>
    {!!steps.length && <StackSteps report={{ ...report, order: undefined, warnings: undefined, steps }} />}
    <div className="lifecycle-actions">
      {path && <a href={path}>Inspect live Service path</a>}
      <button onClick={updates}>See image updates</button>
      {canEdit && <button onClick={edit}>Edit stack images</button>}
    </div>
  </section>;
}

function Inventory({ list, selected, choose }: {
  list: StackReport[];
  selected?: string;
  choose: (id: string) => void;
}) {
  const [filter, setFilter] = useState("");
  const rows = list.filter(row => row.requestId && row.draft?.name.toLowerCase().includes(filter.trim().toLowerCase()));
  return <section className="panel lifecycle-panel lifecycle-inventory">
    <div className="lifecycle-section-heading"><h2>Stacks</h2><span>{list.length}</span></div>
    {list.length > 7 && <input type="search" aria-label="Find a stack" placeholder="Find a stack" value={filter} onChange={e => setFilter(e.target.value)} />}
    {rows.length ? <ul className="lifecycle-selection">{rows.map(row =>
      <li key={row.requestId}><button aria-pressed={row.requestId === selected} onClick={() => choose(row.requestId!)}>
        <span><strong>{row.draft?.name}</strong><small>{row.draft?.components.length ?? 0} components</small></span>
        <StepStatus state={row.phase} /><ChevronRight size={16} aria-hidden="true" />
      </button></li>)}</ul> : <p>{list.length ? "No matching stacks." : "No stacks in this namespace. Import Compose or start a visual draft."}</p>}
  </section>;
}

function ServicePath({ report, current, select }: {
  report?: StackReport;
  current?: ComponentSpec;
  select: (id: string) => void;
}) {
  const rows = report?.draft?.components ?? [];
  const targets = new Map(rows.map(row => [row.id, row.name]));
  const source = rows.flatMap(row => (row.dependsOn ?? []).map(target => ({
    from: row, target, name: targets.get(target) || target,
  })));
  // A simple acyclic chain has one starting point and at most one target per component.
  const connected = new Set(source.map(edge => edge.target));
  const roots = rows.filter(row => !connected.has(row.id));
  const chain: ComponentSpec[] = [];
  if (roots.length === 1 && rows.every(row => (row.dependsOn?.length ?? 0) <= 1)) {
    const seen = new Set<string>();
    let cursor: ComponentSpec | undefined = roots[0];
    while (cursor && !seen.has(cursor.id)) {
      chain.push(cursor);
      seen.add(cursor.id);
      const next: string | undefined = cursor.dependsOn?.[0];
      cursor = rows.find(row => row.id === next);
    }
  }
  const steps = report?.steps ?? [];
  return <section className="panel lifecycle-panel">
    <h2><Network size={19} /> Service dependencies</h2>
    {!rows.length ? <p>Choose a stack from Overview to inspect its dependencies.</p> : <>
      <p className="muted">This view shows declared dependencies and recorded rollout results. Traffic and DNS require a separate observation.</p>
      {source.length === 0 ? <p>No dependencies are declared.</p> : chain.length === rows.length && rows.length <= 6 ?
        <ol className="lifecycle-path">
          {chain.map((row, index) => <li key={row.id}>
            <button aria-pressed={current?.id === row.id} onClick={() => select(row.id)}>
              <Container size={19} aria-hidden="true" />
              <span><strong>{row.name}</strong><small>{row.deployment?.servicePort ? "ClusterIP · " + row.deployment.servicePort : "Deployment"}</small></span>
              {steps.find(step => step.componentId === row.id && step.kind === "Deployment")?.state &&
                <StepStatus state={steps.find(step => step.componentId === row.id && step.kind === "Deployment")!.state} />}
            </button>
            {index < chain.length - 1 && <span className="lifecycle-hop">depends on <ChevronRight size={14} aria-hidden="true" /></span>}
          </li>)}
        </ol> : <ul className="lifecycle-selection">
          {source.map(edge => <li key={edge.from.id + "/" + edge.target}><button onClick={() => select(edge.from.id)}
            aria-pressed={current?.id === edge.from.id}>{edge.from.name} depends on {edge.name}</button></li>)}
        </ul>}
    </>}
  </section>;
}

function Lifecycle({ namespace, writable, revision, onDirty }: Props) {
  const id = useId();
  const [params, setParams] = useState(query);
  const [editor, setEditor] = useState<Editor>();
  const [editorDirty, setEditorDirty] = useState(false);
  const [refresh, reload] = useState(0);
  const [detailRefresh, refreshDetails] = useState(0);
  const [receipt, setReceipt] = useState<StackReport>();
  const [recent, setRecent] = useState(() => readRecent(namespace));
  const [imageId, setImageId] = useState("");
  const tabRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const progress = useRef<HTMLHeadingElement>(null);
  const imageHeading = useRef<HTMLHeadingElement>(null);
  const focusImage = useRef(false);
  const view = readView(params);
  const root = lifecycleBase(namespace);
  const stackBase = root + "/stacks";
  const stack = useData<StackList>(stackBase, refresh + revision, undefined, 15000);
  const list = stack.data?.items ?? [];
  const selectedId = params.get("stack") || list.find(row => row.phase !== "retired")?.requestId || "";
  const operation = useData<StackReport>(selectedId && view !== "updates" ? operationPath(stackBase, selectedId) : "", detailRefresh + revision, undefined, 15000);
  const current = operation.data?.namespace === namespace ? operation.data
    : receipt?.requestId === selectedId ? receipt
      : list.find(row => row.requestId === selectedId && row.namespace === namespace);
  const componentId = params.get("component") || "";
  const component = current?.draft?.components.find(row => row.id === componentId) ?? current?.draft?.components[0];
  const updateId = params.get("update") || "";
  const selectedStack = current?.draft ? new Map(current.draft.components.flatMap(row => {
    const step = current.steps?.find(step => step.kind === "Deployment" && step.componentId === row.id && step.uid);
    return step ? [[step.uid + "/" + row.container, row.id]] : [];
  })) : undefined;
  const stackOnly = params.get("images") === "stack";
  const canWrite = writable && (current?.writable ?? stack.data?.writable ?? false);
  const recoverable = !!current && ["pending", "failed", "blocked", "partial"].includes(current.phase);

  useVisibleRefresh(view !== "updates" && recoverable && current?.phase === "pending" ? 8000 : 0, () => refreshDetails(n => n + 1));
  useEffect(() => {
    const sync = () => setParams(query());
    window.addEventListener("hashchange", sync);
    return () => window.removeEventListener("hashchange", sync);
  }, []);
  useEffect(() => {
    if (receipt && view === "overview" && selectedId === receipt.requestId)
      progress.current?.focus();
  }, [receipt, selectedId, view]);

  useEffect(() => {
    if (view === "updates" && focusImage.current) {
      imageHeading.current?.focus();
      focusImage.current = false;
    }
  }, [view, updateId]);

  useEffect(() => {
    const tab = tabRefs.current[tabs.findIndex(([name]) => name === view)];
    const strip = tab?.parentElement;
    if (!strip || !tab) return;
    // Scroll just the tab strip. A bookmark or resize must not move page focus.
    const reveal = () => {
      const bounds = strip.getBoundingClientRect(), selected = tab.getBoundingClientRect();
      if (selected.right > bounds.right) strip.scrollLeft += Math.ceil(selected.right - bounds.right);
      else if (selected.left < bounds.left) strip.scrollLeft -= Math.ceil(bounds.left - selected.left);
    };
    reveal();
    const observer = new ResizeObserver(reveal);
    observer.observe(strip);
    observer.observe(tab);
    return () => observer.disconnect();
  }, [view]);

  function choose(view: View, updates: Record<string, string | undefined> = {}) {
    setParams(changeQuery({ view, ...updates }));
  }

  function keyboard(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    let next: number;
    switch (event.key) {
      case "ArrowLeft": next = (index + tabs.length - 1) % tabs.length; break;
      case "ArrowRight": next = (index + 1) % tabs.length; break;
      case "Home": next = 0; break;
      case "End": next = tabs.length - 1; break;
      default: return;
    }
    event.preventDefault();
    tabRefs.current[next]?.focus();
    choose(tabs[next][0]);
  }

  function closeEditor() {
    setEditor(undefined);
    setEditorDirty(false);
    onDirty(false);
  }

  function editorState(value: Dirty) {
    if (typeof value === "boolean") setEditorDirty(value);
    onDirty(value);
  }

  function openStack(report: StackReport, requestId: string) {
    setReceipt({ ...report, requestId });
    closeEditor();
    reload(n => n + 1);
    choose("overview", { stack: requestId, component: undefined });
  }

  function openImage(id?: string) {
    focusImage.current = true;
    if (id) setRecent(rememberReceipt(namespace, id));
    choose("updates", { update: id });
  }

  function selectComponent(component: string) {
    setParams(changeQuery({ component }));
  }

  const heading = current?.draft?.name ?? "Application stacks";
  const imagePanel = <ImageUpdates base={root + "/image-updates"} namespace={namespace} writable={writable} active={view === "updates"}
    selectedStack={selectedStack} focus={componentId} select={selectComponent} stackOnly={stackOnly} operation={updateId}
    heading={imageHeading} openOperation={openImage} leaveOperation={() => openImage()} revision={revision}
    onDirty={value => onDirty(value === false ? editorDirty : value)} />;
  return <section className="lifecycle">
    <header className="lifecycle-heading">
      <div>
        <h1>{heading}</h1>
        <ResourceContext icon={<Layers3 size={16} />} kind={current?.draft ? "Application stack" : "Application stacks"}
          namespace={namespace}>{current && <StepStatus state={current.phase} />}</ResourceContext>
      </div>
      {view === "overview" && !editor && <div className="lifecycle-actions lifecycle-heading-actions">
        <button onClick={() => setEditor({ mode: "yaml-import" })}><FileCode2 size={16} /> Import YAML</button>
        <button onClick={() => setEditor({ mode: "visual" })}><Plus size={16} /> New stack</button>
        <button className="primary" onClick={() => setEditor({ mode: "compose" })}><FileCode2 size={16} /> Import Compose</button>
      </div>}
      {view === "updates" && stackOnly && <button onClick={() => choose("updates", { images: undefined })}>Show namespace images</button>}
    </header>
    <div className="lifecycle-tabs" role="tablist" aria-label="Application lifecycle views">
      {tabs.map(([name, label, Icon], index) => <button type="button" key={name} id={id + "-tab-" + name}
        role="tab" aria-controls={id + "-" + name} ref={element => { tabRefs.current[index] = element; }}
        aria-selected={view === name} tabIndex={view === name ? 0 : -1} onClick={() => choose(name)} onKeyDown={event => keyboard(event, index)}>
        <Icon size={17} aria-hidden="true" />{label}
      </button>)}
    </div>
    <div role="tabpanel" id={id + "-overview"} aria-labelledby={id + "-tab-overview"} hidden={view !== "overview"}>
      {editor ? <StackEditor key={editor.mode + (editor.initial?.requestId ?? "")} base={stackBase} namespace={namespace} writable={canWrite}
        mode={editor.mode} initial={editor.initial} initialComponent={editor.component} close={closeEditor} open={openStack} onDirty={editorState} /> : <>
        {stack.error && <LifecycleProblem>{stack.error} <button onClick={() => reload(n => n + 1)}>Refresh stacks</button></LifecycleProblem>}
        {!stack.data && stack.busy && <p role="status">Reading application stacks…</p>}
        {operation.error && <LifecycleProblem>{operation.error} <button onClick={() => refreshDetails(n => n + 1)}>Refresh stack operation</button></LifecycleProblem>}
        {stack.data && <Inventory list={list} selected={selectedId} choose={record => choose("overview", { stack: record, component: undefined })} />}
        {current && <>
          <div className="lifecycle-master">
            <section className="panel lifecycle-panel">
              <h2><Boxes size={19} /> Components</h2>
              <ul className="lifecycle-selection">
                {current.draft?.components.map(row => <li key={row.id}><button aria-pressed={component?.id === row.id} onClick={() => selectComponent(row.id)}>
                  <span><strong>{row.name}</strong><small>{row.kind} · {row.container}</small></span>
                  <ChevronRight size={16} aria-hidden="true" />
                </button></li>)}
              </ul>
            </section>
            {component && <ComponentInspector component={component} report={current} updates={() => choose("updates", { stack: selectedId, images: "stack", update: undefined })}
              canEdit={!!current.draft && canWrite && current.phase === "complete"} edit={() => setEditor({ mode: "visual", initial: current, component: component.id })} />}
          </div>
          {!!current.draft?.volumes.length && <section className="panel lifecycle-panel">
            <h2><Archive size={18} /> Storage</h2>
            <dl className="lifecycle-facts">{current.draft.volumes.map(volume => <div key={volume.slot}>
              <dt>{volume.slot}</dt><dd>{volume.claim || "Unbound"}{volume.claim ? " · Retained on retirement" : ""}</dd>
            </div>)}</dl>
          </section>}
          <section className="panel lifecycle-panel" aria-labelledby={id + "-progress"}>
            <div className="lifecycle-section-heading">
              <div><h2 tabIndex={-1} ref={progress} id={id + "-progress"}>Stack operation</h2><code>{current.requestId}</code></div>
              <button disabled={operation.busy} onClick={() => refreshDetails(n => n + 1)}><RefreshCw size={16} /> Refresh operation</button>
            </div>
            <p role="status"><StepStatus state={current.phase} /></p>
            <LifecycleNotice report={current} />
            <StackSteps report={current} select={selectComponent} />
            {view === "overview" && <StackActions key={selectedId} selectedId={selectedId} current={current} namespace={namespace}
              stackBase={stackBase} canWrite={canWrite} unavailable={!!operation.error || operation.busy} recoverable={recoverable}
              refresh={() => refreshDetails(n => n + 1)}
              onDirty={onDirty} openStack={openStack} />}
          </section>
        </>}
      </>}
    </div>
    <div role="tabpanel" id={id + "-updates"} aria-labelledby={id + "-tab-updates"} hidden={view !== "updates"}>{imagePanel}</div>
    <div role="tabpanel" id={id + "-path"} aria-labelledby={id + "-tab-path"} hidden={view !== "path"}>
      <ServicePath report={current} current={component} select={selectComponent} />
      {current && component && <ComponentInspector component={component} report={current} updates={() => choose("updates", { stack: selectedId, images: "stack", update: undefined })}
        canEdit={false} edit={() => {}} />}
    </div>
    <div role="tabpanel" id={id + "-history"} aria-labelledby={id + "-tab-history"} hidden={view !== "history"}>
      <section className="panel lifecycle-panel">
        <h2>Stack operations</h2>
        {stack.error && <LifecycleProblem>{stack.error}</LifecycleProblem>}
        {stack.busy && !stack.data && <p role="status">Reading stack history…</p>}
        {stack.data && !list.length && <p>No stack operations recorded.</p>}
        <ul className="lifecycle-selection">{list.filter(row => row.requestId).map(row => <li key={row.requestId}>
          <button onClick={() => choose("overview", { stack: row.requestId, component: undefined })}>
            <span><strong>{row.draft?.name || "Stack"}</strong><small>{row.requestId}</small></span><StepStatus state={row.phase} /><ChevronRight size={16} />
          </button>
        </li>)}</ul>
      </section>
      <section className="panel lifecycle-panel">
        <h2>Recent image updates</h2>
        {!recent.length && <p>No image updates opened in this browser tab.</p>}
        <ul className="lifecycle-selection">{recent.map(receiptId => <li key={receiptId}><button onClick={() => openImage(receiptId)}>{receiptId}<ChevronRight size={16} /></button></li>)}</ul>
        <form className="lifecycle-actions lifecycle-receipt-form" onSubmit={e => { e.preventDefault(); if (imageId.trim()) openImage(imageId.trim()); }}>
          <label>Image request ID<input value={imageId} maxLength={128} onChange={e => setImageId(e.target.value)} spellCheck={false} /></label>
          <button type="submit" disabled={!imageId.trim()}>Open image operation</button>
        </form>
      </section>
    </div>
  </section>;
}

// Keep the pending request, typed consent and any late error scoped to one
// selected operation. Switching operations unmounts and aborts the old review.
function StackActions({ selectedId, current, namespace, stackBase, canWrite, unavailable, recoverable, refresh, onDirty, openStack }: {
  selectedId: string;
  current: StackReport;
  namespace: string;
  stackBase: string;
  canWrite: boolean;
  unavailable: boolean;
  recoverable: boolean;
  refresh: () => void;
  onDirty: Props["onDirty"];
  openStack: (report: StackReport, requestId: string) => void;
}) {
  const request = useLifecycleSubmit();
  const [intent, setIntent] = useState<StackIntent>();
  const retiring = intent?.body.action === "retire" ||
    intent?.result.steps?.some(step => ["awaiting-removal", "removing", "removed"].includes(step.state));

  function review(action: string) {
    if (!selectedId || !canWrite) return;
    const body = { action, operationId: selectedId };
    void request.run(async signal => {
      const result = await lifecyclePost<StackReport>(stackBase + "/review", body, signal);
      if (signal.aborted) return;
      if (result.namespace !== namespace || !result.draft || result.draft.name !== current.draft?.name ||
          (result.requestId && result.requestId !== selectedId) || result.confirmation !== namespace + "/" + result.draft.name)
        throw Error("This review does not match the selected stack. Refresh the operation and review again.");
      setIntent({ result, body, id: crypto.randomUUID() });
    });
  }

  function apply(confirmation: string) {
    if (!intent) return;
    const { result, id, body } = intent;
    onDirty("busy");
    void request.run(async signal => {
      try {
        let report: StackReport;
        try {
          report = await lifecyclePost<StackReport>(stackBase + "/apply", { ...body, reviewId: result.reviewId, requestId: id, confirmation }, signal);
        } catch (error) {
          if (error instanceof LifecycleConflict && !signal.aborted) {
            setIntent(undefined);
            refresh();
          }
          if (!(error instanceof ExchangeUnavailable)) throw error;
          const last = await lifecycleRead<StackReport>(operationPath(stackBase, id), signal).catch(() => undefined);
          if (!last) throw Error("The operation could not be read. Check stack history or retry this confirmation to recover the same request.");
          report = last;
        }
        if (report.namespace !== namespace) throw Error("This operation belongs to another namespace.");
        onDirty("saved");
        setIntent(undefined);
        openStack(report, report.requestId || id);
      } catch (error) {
        if (!signal.aborted) onDirty(false);
        throw error;
      }
    });
  }

  return <>
    {request.error && !intent && <LifecycleProblem>{request.error}</LifecycleProblem>}
    <div className="lifecycle-actions">
      {current.draft && <button disabled={request.busy} onClick={() => void request.run(signal => exportStack(stackBase, current.draft!, signal))}>Download redacted template</button>}
      {canWrite && current.phase !== "retired" && <button disabled={request.busy || unavailable} onClick={() => review("retire")}>Review retirement</button>}
      {canWrite && recoverable && <button className="primary" disabled={request.busy || unavailable} onClick={() => review("resume")}>Review resume</button>}
    </div>
    {intent && <LifecycleReview title={intent.body.action === "retire" ? "Review retirement" : retiring ? "Review retirement resume" : "Review resume"}
      applyLabel={intent.body.action === "retire" ? "Retire stack" : "Resume stack"} apply={apply} canApply={canWrite && !unavailable}
      close={() => { setIntent(undefined); request.clearError(); }} busy={request.busy} error={request.error} report={intent.result}>
      <p><strong>{intent.result.draft?.name}</strong> in namespace <strong>{namespace}</strong>.</p>
      {retiring && <p>Retirement removes stack-owned Deployments and Services. Claims are retained.</p>}
      <StackSteps report={intent.result} />
    </LifecycleReview>}
  </>;
}
