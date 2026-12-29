import { ChevronLeft, ChevronRight, Search } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import type { FleetSite } from "./api/generated";
import type { FleetTarget } from "./fleet-data";
import { appKey, fleetPeerLimit, readableSite, siteLabel, siteState, useFleetReport } from "./fleet-data";
import { Status } from "./components";

type SearchProps = {
  sites: FleetSite[];
  localId: string;
  revision: number;
  namespace: string;
  initialQuery?: string;
  onSearch?: (query: { q: string; namespace: string }) => void;
  focus?: boolean;
  actions: (target: FleetTarget) => ReactNode;
  eligible?: (target: FleetTarget) => boolean;
};

export function FleetSearch({ sites, localId, revision, namespace, initialQuery = "", onSearch, focus, actions, eligible }: SearchProps) {
  const [draft, setDraft] = useState({ q: initialQuery, namespace });
  const [search, setSearch] = useState(draft);
  const [attempt, retry] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const readRevision = revision + attempt;
  const local = sites.find(site => site.id === localId);
  const peers = sites.filter(site => site.id !== localId).map(site => site.id);
  const here = useFleetReport("search", readRevision, !!local, { ...search, peers: [localId] });
  const remote = useFleetReport("search", readRevision, !!peers.length, { ...search, peers });
  const pending = here.busy || remote.busy;
  const partial = here.data?.partial || remote.data?.partial || here.error || remote.error;
  const results = [...here.data?.sites ?? [], ...remote.data?.sites ?? []];
  const searched = !!(search.q || search.namespace);

  useEffect(() => {
    if (focus) input.current?.focus();
  }, [focus]);

  function runSearch() {
    const values = { q: draft.q.trim(), namespace: draft.namespace.trim() };
    setSearch(values);
    onSearch?.(values);
    retry(n => n + 1);
  }

  return <>
    <form className="fleet-search-form" onSubmit={event => { event.preventDefault(); runSearch(); }}>
      <label className="fleet-field">
        <span>Find application</span>
        <input type="search" ref={input} maxLength={256} value={draft.q}
          placeholder="Name or Deployment UID"
          onChange={event => setDraft({ ...draft, q: event.target.value })} />
      </label>
      <label className="fleet-field">
        <span>Namespace</span>
        <input value={draft.namespace} placeholder="All accessible" maxLength={63}
          onChange={event => setDraft({ ...draft, namespace: event.target.value })} />
      </label>
      <button type="submit"><Search size={16} aria-hidden /> Search</button>
    </form>
    {pending && <p className="fleet-muted" role="status">Checking applications…</p>}
    {(here.error || remote.error) && <div className="error" role="alert">
      <p>{[here.error, remote.error].filter(Boolean).join(" · ")}</p>
      <button onClick={() => retry(n => n + 1)}>Retry search</button>
    </div>}
    {partial && <p className="fleet-muted" role="status">Some installations could only return partial search results.</p>}
    {peers.length > fleetPeerLimit && <p className="fleet-muted">
      Results cover the first {fleetPeerLimit} peers. Select a single installation to search the others.
    </p>}
    {results.map(site => (
      <ApplicationResults key={JSON.stringify([search, readRevision, site.id])}
        site={site} revision={readRevision} search={search} searched={searched}
        actions={actions} eligible={eligible} />
    ))}
  </>;
}

function ApplicationResults({
  site, revision, search, searched, actions, eligible,
}: {
  site: FleetSite;
  revision: number;
  search: { q: string; namespace: string };
  searched: boolean;
  actions: SearchProps["actions"];
  eligible?: SearchProps["eligible"];
}) {
  const [pages, setPages] = useState<string[]>([]);
  const cursor = pages.at(-1);
  const page = useFleetReport("search", revision, !!cursor, { ...search, peers: [site.id], cursor });
  const current = cursor ? page.data?.sites.find(result => result.id === site.id) : site;
  const items = current && readableSite(current)
    ? (current.applications ?? []).map(app => ({ site: current, app })).filter(target => eligible?.(target) ?? true)
    : [];
  const heading = useRef<HTMLHeadingElement>(null);
  function move(next: string[]) {
    setPages(next);
    heading.current?.focus();
  }
  return <section className="fleet-results" aria-label={siteLabel(site)}>
    <h3 ref={heading} tabIndex={-1}>{siteLabel(site)}</h3>
    {page.busy && <p className="fleet-muted" role="status">Reading more results…</p>}
    {page.error && <p className="error" role="alert">{page.error}</p>}
    {current && !readableSite(current) && <p className="fleet-muted">
      <Status value={siteState(current)} /> {current.message}
    </p>}
    {cursor && current && readableSite(current) && (page.data?.partial || current.partial) &&
      <p className="fleet-muted" role="status">This page contains partial search results. {current.message}</p>}
    {current && readableSite(current) && items.length === 0 && <p className="fleet-muted">
      {searched ? "No matching Deployments on this page." : "No accessible Deployments on this page."}
    </p>}
    {items.length > 0 && <ul className="fleet-applications">
      {items.map(target => <li key={appKey(target)}>
        <div className="fleet-app-title">
          <strong>{target.app.name}</strong>
          <small>{target.app.namespace} · {target.app.container}</small>
        </div>
        <span className={"fleet-readiness " + (target.app.healthy ? "fleet-healthy" : "fleet-degraded")}>
          {target.app.ready} of {target.app.replicas} ready
        </span>
        <div className="fleet-app-actions">{actions(target)}</div>
      </li>)}
    </ul>}
    {(pages.length > 0 || current?.cursor) && <div className="fleet-page-actions">
      <button type="button" onClick={() => move(pages.slice(0, -1))} disabled={!pages.length}>
        <ChevronLeft size={16} aria-hidden /> Previous results
      </button>
      <span>Page {pages.length + 1}</span>
      <button type="button" onClick={() => current?.cursor && move([...pages, current.cursor])}
        disabled={!current?.cursor || current.cursor === cursor}>
        Next results <ChevronRight size={16} aria-hidden />
      </button>
    </div>}
  </section>;
}
