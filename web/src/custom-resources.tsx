import { Box, GitBranch, RefreshCw, TriangleAlert } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type {
  CustomResourceDetail, CustomResourceInstance, CustomResourceList,
  CustomResourceType, CustomResourceTypes,
} from "./api/generated";
import { Status } from "./components";
import { appendInstances, conditionLabel, definitionKey, resourceSelection } from "./custom-resource-model";
import { requestJSON } from "./json-request";
import { validNamespace } from "./model";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import "./custom-resources.css";

type Props = { namespace: string; revision: number; embedded?: boolean };
type Identity = Pick<CustomResourceInstance, "name" | "uid">;
const readQuery = () => new URLSearchParams(location.hash.split("?")[1]);

function age(timestamp: string) {
  const min = Math.floor((Date.now() - Date.parse(timestamp)) / 60000);
  if (!Number.isFinite(min)) return "Unknown";
  if (min < 1) return "<1 min";
  if (min < 60) return min + " min";
  if (min < 1440) return Math.floor(min / 60) + " h";
  return Math.floor(min / 1440) + " d";
}

function Viewer({ name, namespace }: { name: string; namespace: string }) {
  return <a href={"#/module/" + encodeURIComponent(name) + "?" + new URLSearchParams({namespace})}>
    <GitBranch size={16} aria-hidden />Open {name}
  </a>;
}

function Definition({ type }: { type: CustomResourceType }) {
  return <section className="panel cr-facts">
    <h2><Box size={18} aria-hidden />{type.kind} definition</h2>
    <dl>
      <dt>API group</dt><dd>{type.group}</dd>
      <dt>Scope</dt><dd>{type.scope}</dd>
      <dt>Source</dt><dd>{type.confirmed ? "Confirmed CRD" : "Approved API mapping"}</dd>
      <dt>Preferred version</dt><dd>{type.preferredVersion}</dd>
      <dt>Served versions</dt><dd>{type.versions.join(", ")}</dd>
    </dl>
    <p>{type.conditions ? "Shows identity, age and approved conditions." : "Metadata only. Readiness is unknown."}</p>
  </section>;
}

function InstanceFacts({ item, type }: { item: CustomResourceInstance; type: CustomResourceType }) {
  const primary = item.conditions.find(condition => condition.type === "Ready") ?? item.conditions[0];
  const ordered = primary ? [primary, ...item.conditions.filter(c => c !== primary)] : [];
  return <>
    {ordered.length === 0 && <p>Readiness is unknown. Only metadata is available.</p>}
    {ordered.map(condition => <div key={condition.type}>
      <Status value={condition === primary ? conditionLabel(item) : condition.type + " · " + condition.status} />
      {condition.transitionTime && <p>Last transition · <time dateTime={condition.transitionTime}
        title={condition.transitionTime}>{age(condition.transitionTime)} ago</time></p>}
    </div>)}
    <dl>
      <dt>API group</dt><dd>{type.group}</dd>
      <dt>Version</dt><dd>{item.version}</dd>
      <dt>Age</dt><dd><time dateTime={item.createdAt} title={item.createdAt}>{age(item.createdAt)}</time></dd>
      <dt>UID</dt><dd><code>{item.uid}</code></dd>
    </dl>
  </>;
}

type BrowseProps = {
  type: CustomResourceType;
  version: string;
  namespace: string;
  item?: Identity;
  warnings: string[];
  select: (version: string, item?: Identity, reset?: boolean) => void;
  refresh: () => void;
};

function Instances({ type, version, namespace, item, warnings, select, refresh }: BrowseProps) {
  const base = "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/custom-resources/" + encodeURIComponent(type.typeId);
  const [snapshot, setSnapshot] = useState<CustomResourceList>();
  const [cursor, setCursor] = useState("");
  const [failure, setFailure] = useState("");
  const [pageCount, setPageCount] = useState(0);
  const [notice, setNotice] = useState("");
  const content = useRef<HTMLDivElement>(null);
  const listTitle = useRef<HTMLHeadingElement>(null);
  const detailTitle = useRef<HTMLHeadingElement>(null);
  const previous = useRef<string | undefined>(undefined);
  const busy = !failure && (!snapshot || !!cursor && snapshot.nextCursor === cursor);
  const detail = useData<CustomResourceDetail>(item ? base + "/" + encodeURIComponent(item.name)
    + "?" + new URLSearchParams({ version, uid: item.uid }) : "", 0);
  const live = detail.data?.item;
  const matches = live && item && live.name === item.name && live.uid === item.uid && live.version === version;

  useEffect(() => {
    const abort = new AbortController();
    const params = new URLSearchParams({ version, limit: "100" });
    if (cursor) params.set("cursor", cursor);
    requestJSON<CustomResourceList>(base + "?" + params, {
      method: "GET", signal: abort.signal,
      failure: (status, message) => Object.assign(new Error(message || "Resource read failed."), { status }),
    }).then((page) => {
      if (abort.signal.aborted) return;
      const next = appendInstances(snapshot, page, version);
      if (!next) throw new Error("The resource list changed. Return to the first page.");
      setSnapshot(next);
      setPageCount((count) => count + 1);
    }).catch((error) => {
      if (abort.signal.aborted) return;
      if ([401, 403, 404, 409].includes(error.status)) {
        setSnapshot(undefined);
        select(version);
      }
      setFailure(error.message);
    });
    return () => abort.abort();
  }, [base, version, cursor]);

  useEffect(() => {
    if (!item) return;
    if (detail.status === 404 || detail.status === 409 || detail.status === 403 || live && !matches) {
      setNotice(detail.error || "This resource changed. Refresh the list before inspecting it.");
      select(version);
    }
  }, [detail.status, live, matches, item?.uid]);

  useLayoutEffect(() => {
    if (item) detailTitle.current?.focus();
    else if (previous.current) {
      const button = [...(content.current?.querySelectorAll<HTMLButtonElement>("[data-cr-uid]") ?? [])]
        .find((el) => el.dataset.crUid === previous.current);
      (button ?? listTitle.current)?.focus();
    }
    previous.current = item?.uid;
  }, [item?.uid]);

  function open(row: CustomResourceInstance) {
    setNotice("");
    select(version, row);
  }
  function more() {
    if (snapshot?.nextCursor && !busy && !failure) setCursor(snapshot.nextCursor);
  }
  const view = useRows<CustomResourceInstance>({
    name: "Custom resource instances", rows: snapshot?.items ?? [],
    share: true, sharePage: true, queryPrefix: "cr", searchLabel: "Search instances",
    placeholder: "Search by name", loadMore: snapshot?.nextCursor && !failure ? more : undefined,
    columns: [
      { key: "name", label: "Name", value: (row) => row.name,
        render: (row) => <button className="text" data-cr-uid={row.uid} aria-pressed={item?.uid === row.uid}
          onClick={() => open(row)}>{row.name}</button> },
      { key: "age", label: "Age", searchable: false, value: (row) => age(row.createdAt), sort: (row) => -Date.parse(row.createdAt),
        render: (row) => <time dateTime={row.createdAt} title={row.createdAt}>{age(row.createdAt)}</time> },
      { key: "condition", label: "Condition", searchable: false, value: conditionLabel,
        render: (row) => <Status value={conditionLabel(row)} /> },
    ],
  });
  // Stop when the requested page is available. Filtering and sorting need
  // complete coverage, with the same five-request limit for automatic reads.
  const automatic = !!snapshot?.nextCursor && pageCount < 5 && (view.needsAll || !!view.missingPage);
  useEffect(() => {
    if (automatic && !busy && !failure) more();
  }, [automatic, pageCount, busy, failure]);

  function restart() {
    select(version, undefined, true);
    refresh();
  }

  return <>
    {notice && <div className="cr-notice" role="alert">
      <strong>Selection cleared</strong>{notice}<button onClick={() => setNotice("")}>Dismiss</button>
    </div>}
    <div ref={content} className={"cr-columns" + (item ? " cr-chosen" : "")}
      onKeyDown={(event) => { if (event.key === "Escape" && item) select(version); }}>
      <section className="panel cr-instances">
        <div className="panel-head">
          <h2 tabIndex={-1} ref={listTitle}>Instances{snapshot?.total !== undefined && <small> · {snapshot.total}</small>}</h2>
          <label>Version<select aria-label="Version" value={version} onChange={(event) => select(event.target.value, undefined, true)}>
            {type.versions.map((v) => <option key={v} value={v}>{v}{v === type.preferredVersion && " · Preferred"}</option>)}
          </select></label>
        </div>
        {failure && <div className="cr-notice" role="alert">
          {failure}{snapshot && <span>Showing previously loaded instances.</span>}
          <button onClick={restart}>Return to first page</button>
        </div>}
        {snapshot && view.missingPage && !busy && !failure && !automatic && <div className="cr-notice" role="alert">
          {snapshot.nextCursor ? <>
            Page {view.missingPage} is beyond the {snapshot.items.length} loaded instances.
            <button onClick={more}>Load more</button>
          </> : <>
            Page {view.missingPage} is unavailable in these results.
            <button onClick={restart}>Return to first page</button>
          </>}
        </div>}
        {busy && <p className="cr-progress" role="status">{snapshot ? "Loading more instances…" : "Loading instances…"}</p>}
        {snapshot && <RowTable view={view} rowKey={(row) => row.uid} activateRow={open}
          empty={view.active ? "No matches in the loaded instances." : "No instances in " + namespace + "."} />}
        {snapshot?.nextCursor && !busy && !failure && !view.missingPage && (pageCount >= 5 || !view.shown.length) &&
          <div className="cr-notice"><span>Results cover {snapshot.items.length} loaded instances.</span>
            <button onClick={more}>Load more</button></div>}
      </section>
      <div className="cr-side">
        {item ? <section className="panel cr-facts" aria-label="Instance details">
          <h2 tabIndex={-1} ref={detailTitle}>{item.name}</h2>
          {detail.busy && <p role="status">Checking identity…</p>}
          {detail.error && <p role="alert">{detail.error}</p>}
          {matches && <InstanceFacts type={type} item={live} />}
          {matches && detail.data?.viewer && detail.data.viewer !== type.viewer &&
            <Viewer name={detail.data.viewer} namespace={namespace} />}
          <button onClick={() => select(version)}><span className="cr-close">Close details</span>
            <span className="cr-back">Back to instances</span></button>
        </section> : <Definition type={type} />}
        {warnings.length > 0 && <div role="status" className="cr-coverage">
          <TriangleAlert size={16} aria-hidden /><div>{warnings.map((warning) => <p key={warning}>{warning}</p>)}</div>
          <button className="text" onClick={refresh}>Retry</button>
        </div>}
      </div>
    </div>
  </>;
}

export function CustomResources({ namespace, revision, embedded }: Props) {
  const [retry, setRetry] = useState(0);
  const [params, setParams] = useState(readQuery);
  const [draft, setDraft] = useState("");
  const [cleared, setCleared] = useState(false);
  const refresh = () => setRetry((n) => n + 1);
  const directory = useData<CustomResourceTypes>(namespace
    ? "/api/v1/operations/custom-resource-types?" + new URLSearchParams({ namespace }) : "", revision + retry);
  const types = directory.data?.items ?? [];
  const { type, version, item, changed } = resourceSelection(types, namespace, params);

  useEffect(() => {
    const restore = () => setParams(readQuery());
    window.addEventListener("hashchange", restore);
    return () => window.removeEventListener("hashchange", restore);
  }, []);

  function choose(target: CustomResourceType, version: string, row?: Identity, reset?: boolean) {
    const q = readQuery();
    q.set("crScope", namespace);
    q.set("crType", definitionKey(target));
    q.set("crVersion", version);
    q.delete("crName");
    q.delete("crUID");
    if (row) {
      q.set("crName", row.name);
      q.set("crUID", row.uid);
    }
    if (reset) {
      q.delete("cr-q");
      q.delete("cr-page");
    }
    history.replaceState(history.state, "", location.hash.split("?")[0] + "?" + q);
    setParams(q);
  }
  useEffect(() => {
    if (type && changed && !directory.busy) {
      setCleared(true);
      choose(type, version, undefined, true);
    }
  }, [type, changed, directory.busy]);

  if (!namespace) return <form className="panel cr-picker" onSubmit={(event) => {
    event.preventDefault();
    if (draft && validNamespace(draft)) location.hash = "#/custom-resources?" + new URLSearchParams({ namespace: draft });
  }}>
    <label>Namespace<input required maxLength={63} value={draft} placeholder="Namespace name"
      onChange={(event) => setDraft(event.target.value)} /></label>
    <button className="primary" disabled={!draft || !validNamespace(draft)}>View resources</button>
    {draft && !validNamespace(draft) && <p role="alert">Enter a valid namespace name.</p>}
  </form>;

  return <section className="custom-resources" aria-label="Custom resources">
    <div className="cr-toolbar">
      {type && <h2>{type.resource.charAt(0).toUpperCase() + type.resource.slice(1)}</h2>}
      <Status value="Read only" />
      {!embedded && <span>{namespace}</span>}
      {types.length > 1 && <label>Definition<select aria-label="Definition" value={definitionKey(type)}
        onChange={(event) => {
          const next = types.find((d) => definitionKey(d) === event.target.value);
          if (next) choose(next, next.preferredVersion, undefined, true);
        }}>
        {types.map((d) => <option key={d.typeId} value={definitionKey(d)}>{d.kind} · {d.group}</option>)}
      </select></label>}
      <div className="cr-actions">
        {type?.viewer && <Viewer name={type.viewer} namespace={namespace} />}
        <button className="icon-button" aria-label="Refresh discovery" title="Refresh discovery"
          disabled={directory.busy} onClick={refresh}><RefreshCw size={16} /></button>
      </div>
    </div>
    {directory.busy && <p role="status">Checking approved APIs…</p>}
    {directory.error && <p role="alert">{directory.error}</p>}
    {directory.data && !type && <div className="panel cr-facts" role="status">
      <h2>No accessible definitions in {namespace}</h2>
      {directory.data.warnings.map((warning) => <p key={warning}>{warning}</p>)}
      <p>Check the approved API list and the permissions to get and list instances.</p>
    </div>}
    {type && cleared && <div className="cr-notice" role="alert">The previous definition or version is no longer available. Selection cleared.
      <button onClick={() => setCleared(false)}>Dismiss</button></div>}
    {/* Mount only after choose has removed obsolete table state from the URL. */}
    {type && !changed && <Instances key={[namespace, type.typeId, version, directory.sampled?.getTime()].join("/")}
      namespace={namespace} type={type} version={version} item={item} refresh={refresh}
      warnings={directory.data?.warnings ?? []} select={(v, row, reset) => choose(type, v, row, reset)} />}
  </section>;
}
