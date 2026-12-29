import { ArchiveRestore, Boxes, Clock3, GitCompareArrows, History, Network, RefreshCw, Search, Server, TriangleAlert } from "lucide-react";
import { useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import type { FleetSite } from "./api/generated";
import { Badge, Meter, Pair, Status } from "./components";
import ClusterSwitcher from "./cluster-switcher";
import { appKey, deploymentLink, fleetPeerLimit, peerConsole, readableSite, siteLabel, siteState, useFleetReport, type FleetTarget } from "./fleet-data";
import { FleetSearch } from "./fleet-search";
import { PromotionHistory, usePromotionLedger, type PromotionEvidence, type PromotionLedger } from "./promotion-history";
import { PromotionReview } from "./promotion-review";
import "./fleet-overview.css";

const tabs = [
  ["overview", "Clusters", Network],
  ["compare", "Compare", GitCompareArrows],
  ["recovery", "Recovery", ArchiveRestore],
  ["history", "History", History],
] as const;
type View = typeof tabs[number][0];
const missing = "—";

function observation(value?: string) {
  if (!value) return missing;
  const date = new Date(value);
  return !Number.isNaN(date.getTime())
    ? <time title={date.toLocaleString()} dateTime={value}>
        {date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}
      </time>
    : missing;
}

export default function FleetWorkspace({
  namespace, sessionKey, revision: shellRevision = 0,
}: {
  namespace: string;
  sessionKey?: string;
  revision?: number;
}) {
  const id = useId();
  const [scope, setScope] = useState("");
  const [inspected, inspect] = useState("");
  const [allSearch, searchAll] = useState(false);
  const [applied, setApplied] = useState<{ scope: string; q: string; namespace: string }>();
  const [searchFocus, focusSearch] = useState(false);
  const [refreshCount, setRevision] = useState(0);
  const revision = shellRevision + refreshCount;
  const [view, setView] = useState<View>("overview");
  const [target, setTarget] = useState<FleetTarget>();
  const [recovery, setRecovery] = useState<PromotionEvidence>();
  const [focusChoice, setFocusChoice] = useState(false);
  const detail = useRef<HTMLHeadingElement>(null);
  const destination = useRef<HTMLHeadingElement>(null);
  const focusDestination = useRef(false);
  const searchHeading = useRef<HTMLHeadingElement>(null);
  const tabRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const peers = useFleetReport("peers", revision, true);
  const localId = peers.data?.localId ?? "";
  const registered = peers.data?.sites ?? [];
  const validScope = registered.some(site => site.id === scope) ? scope : "";
  const remoteIds = registered.filter(site => site.id !== localId && (!validScope || site.id === validScope)).map(site => site.id);
  const local = useFleetReport("summary", revision, !!localId && (!validScope || validScope === localId), { peers: [localId] });
  const remote = useFleetReport("summary", revision, !!remoteIds.length, { peers: remoteIds });
  const ledger = usePromotionLedger(sessionKey);
  const lastSite = registered.find(site => site.id === (inspected || validScope || localId));
  const observed = [...local.data?.sites ?? [], ...remote.data?.sites ?? []];
  const visible = registered.filter(site => !validScope || site.id === validScope).map(site => (
    observed.find(value => value.id === site.id) ??
    ((site.id === localId ? local.error : remote.error)
      ? { ...site, state: "unavailable" }
      : site)
  ));
  const selected = visible.find(site => site.id === lastSite?.id) ?? visible[0];
  const searchSites = allSearch ? visible : selected ? [selected] : [];
  const searchKey = JSON.stringify(searchSites.map(site => site.id));
  const query = applied?.scope === searchKey ? applied : undefined;
  const partial = local.data?.partial || remote.data?.partial ||
    !!local.error || !!remote.error || remoteIds.length > fleetPeerLimit ||
    visible.some(site => !readableSite(site) && site.state !== "unknown");
  const reporting = visible.filter(readableSite).length;
  const targetStillRegistered = target && registered.some(site => site.id === target.site.id && site.state !== "changed");

  useEffect(() => {
    if (!peers.data || !scope || validScope) return;
    setScope("");
    setTarget(undefined);
    setView("overview");
  }, [peers.data, scope, validScope]);

  useEffect(() => {
    if (focusChoice) detail.current?.focus();
  }, [focusChoice, selected?.id]);

  useEffect(() => {
    setTarget(undefined);
    setRecovery(undefined);
  }, [shellRevision]);

  function selectScope(next: string) {
    setScope(next);
    setApplied(undefined);
    inspect(next);
    setTarget(undefined);
    setRecovery(undefined);
    setView("overview");
    searchAll(false);
    focusSearch(false);
    setFocusChoice(false);
  }
  function refresh() {
    setRevision(n => n + 1);
    setTarget(undefined);
    setRecovery(undefined);
    if (view === "compare" || view === "recovery") setView("overview");
  }
  function choose(next: View) {
    setView(next);
    setRecovery(undefined);
    if (next === "overview" || next === "compare") setTarget(undefined);
  }
  useLayoutEffect(() => {
    if (focusDestination.current) {
      destination.current?.focus();
      focusDestination.current = false;
    }
  }, [target, recovery, view]);
  function chooseTarget() {
    focusDestination.current = true;
    setRecovery(undefined);
    setTarget(undefined);
  }
  function showHistory() {
    choose("history");
    tabRefs.current[tabs.findIndex(([value]) => value === "history")]?.focus();
  }
  function compare(candidate: FleetTarget) {
    focusDestination.current = candidate.site.id !== localId;
    setRecovery(undefined);
    setTarget(candidate);
    setView("recovery");
  }
  function find() {
    setView("overview");
    setTarget(undefined);
    setRecovery(undefined);
    if (!allSearch && visible.length > 1) setApplied(undefined);
    searchAll(true);
    focusSearch(true);
    if (view === "overview" && allSearch) searchHeading.current?.focus();
  }

  return <div className="fleet-workspace">
    <header className="fleet-toolbar">
      <h1>Clusters</h1>
      <div className="fleet-toolbar-actions">
        <ClusterSwitcher sites={registered} localId={localId} value={validScope} onChange={selectScope} />
        <button type="button" onClick={find} disabled={!registered.length}><Search size={16} aria-hidden /> Find application</button>
        <button type="button" onClick={refresh} aria-label="Refresh installations"><RefreshCw size={16} aria-hidden /> Refresh</button>
      </div>
    </header>
    <div className="fleet-tabs" role="tablist" aria-label="Cluster views">
      {tabs.map(([value, label, Icon], index) => <button key={value}
        role="tab" type="button" id={id + "-tab-" + value} aria-controls={id + "-" + value}
        aria-selected={view === value} tabIndex={view === value ? 0 : -1}
        ref={el => { tabRefs.current[index] = el; }}
        onClick={() => choose(value)}
        onKeyDown={event => {
          const next = {
            ArrowLeft: (index + tabs.length - 1) % tabs.length,
            ArrowRight: (index + 1) % tabs.length,
            Home: 0, End: tabs.length - 1,
          }[event.key];
          if (next === undefined) return;
          event.preventDefault();
          choose(tabs[next][0]);
          tabRefs.current[next]?.focus();
        }}>
        <Icon size={17} aria-hidden /> {label}
      </button>)}
    </div>
    {tabs.map(([value]) => <div key={value} role="tabpanel" id={id + "-" + value} aria-labelledby={id + "-tab-" + value}
      hidden={view !== value}>
      {view !== value ? null : value === "overview" ? <>
        {peers.error && <div className="error" role="alert"><p>{peers.error}</p><button onClick={refresh}>Retry installations</button></div>}
        {peers.busy && <p className="fleet-muted" role="status">Loading installations…</p>}
        {visible.length > 0 && <section className="panel fleet-panel fleet-installations" aria-label="Installation health">
          <div className="fleet-line">
            <h2>Installations</h2>
            {reporting > 0 && !local.busy && !remote.busy && <span className="fleet-muted">{reporting} of {visible.length} reporting</span>}
          </div>
          <Installations sites={visible} selected={selected?.id} localId={localId} select={site => {
            inspect(site);
            if (allSearch || selected?.id !== site) setApplied(undefined);
            searchAll(false);
            focusSearch(false);
            setFocusChoice(true);
            if (selected?.id === site) detail.current?.focus();
          }} />
          <div className="fleet-coverage" role="status">
            {partial ? <><TriangleAlert size={16} aria-hidden /><span><strong>Partial coverage</strong> Availability and capacity cover only the observations shown.</span></>
              : local.busy || remote.busy ? <><Clock3 size={16} aria-hidden /><span>Checking installation health…</span></>
              : registered.length === 1 ? <span>Only this installation is configured.</span>
              : <><Clock3 size={16} aria-hidden /><span>Observations reflect the current access at each installation.</span></>}
          </div>
          {remoteIds.length > fleetPeerLimit && <p className="fleet-muted">
            Observations cover the first {fleetPeerLimit} peers. Select a single installation to check the others.
          </p>}
        </section>}
        {selected && <div className="fleet-split fleet-overview-split">
          <section className="panel fleet-panel fleet-installation">
            <div className="fleet-line">
              <h2 tabIndex={-1} ref={detail}>{selected.label}</h2>
              <Status value={siteState(selected)} />
            </div>
            <div className="fleet-facts">
              <Pair name="Installation ID">{selected.id}</Pair>
              <Pair name="Origin">{selected.origin || "Current console"}</Pair>
              <Pair name="Observed">{readableSite(selected) ? observation(selected.observedAt) : missing}</Pair>
              <Pair name="Available CPU">{readableSite(selected) && selected.freeMilliCPU !== undefined
                ? (selected.freeMilliCPU / 1000).toLocaleString(undefined, { maximumFractionDigits: 3 }) + " cores" : missing}</Pair>
            </div>
            {selected.message && <p className="fleet-muted">{selected.message}</p>}
            <PeerLink site={selected} localId={localId} />
          </section>
          <section className="panel fleet-panel fleet-application-panel">
            <div className="fleet-line">
              <h2 tabIndex={-1} ref={searchHeading}>{allSearch ? "Find an application" : "Applications"}</h2>
              {!allSearch && visible.length > 1 && <button type="button" onClick={find}>Search all installations</button>}
            </div>
            <FleetSearch key={searchKey} sites={searchSites} localId={localId}
              initialQuery={query?.q} namespace={query?.namespace ?? namespace}
              onSearch={values => setApplied({ scope: searchKey, ...values })}
              revision={revision} focus={searchFocus} actions={candidate => <>
                <button type="button" onClick={() => compare(candidate)}
                  aria-label={"Compare " + candidate.app.name + " · " + candidate.app.container}>Compare release</button>
                {candidate.site.id === localId && <a href={deploymentLink(candidate.app)}
                  aria-label={"Open " + candidate.app.name + " deployment"}>Open Deployment</a>}
              </>} />
          </section>
        </div>}
      </> : value === "compare" || value === "recovery" ? (
        recovery ? (
          <RecoveryDestination key={recovery.requestId} receipt={recovery} localId={localId}
            revision={revision} sites={registered} ledger={ledger}
            chooseTarget={chooseTarget} showHistory={showHistory} />
        ) : target && targetStillRegistered ? target.site.id === localId
          ? <PromotionReview key={appKey(target)} target={target} revision={revision} sites={registered} ledger={ledger}
              chooseTarget={chooseTarget} showHistory={showHistory} />
          : <section className="panel fleet-panel fleet-remote-destination">
              <h2 tabIndex={-1} ref={destination}>Continue on {target.site.label}</h2>
              <p><strong>{target.site.id}</strong> · {target.app.namespace} / {target.app.name} · {target.app.container}</p>
              <p>Sign in to the destination console and select this Deployment there to review a promotion.</p>
              <div className="fleet-line">
                <button type="button" tabIndex={0} onClick={chooseTarget}>Choose another destination</button>
                <PeerLink site={target.site} localId={localId} />
              </div>
            </section>
          : <section className="panel fleet-panel">
              <h2 tabIndex={-1} ref={destination}>Choose a destination</h2>
              <p className="fleet-muted">Select the Deployment and container you want to change.</p>
              <FleetSearch sites={visible} localId={localId} revision={revision} namespace={namespace} actions={candidate =>
                <button type="button" onClick={() => compare(candidate)}>Select {candidate.app.name} · {candidate.app.container}</button>
              } />
            </section>
        ) : <PromotionHistory revision={revision} localId={localId} namespace={target?.app.namespace || namespace} ledger={ledger}
          reopen={record => { setRecovery(record); setTarget(undefined); setScope(localId); setView("recovery"); }} />
      }
    </div>)}
  </div>;
}

function RecoveryDestination({
  receipt, localId, revision, sites, ledger, chooseTarget, showHistory,
}: {
  receipt: PromotionEvidence;
  localId: string;
  revision: number;
  sites: FleetSite[];
  ledger: PromotionLedger;
  chooseTarget: () => void;
  showHistory: () => void;
}) {
  const [pages, setPages] = useState<string[]>([]);
  const [attempt, retry] = useState(0);
  const heading = useRef<HTMLHeadingElement>(null);
  useLayoutEffect(() => { heading.current?.focus(); }, []);
  const enabled = !!localId && localId === receipt.destinationId;
  const search = useFleetReport("search", revision + attempt, enabled, {
    peers: [localId], namespace: receipt.namespace, q: receipt.uid, cursor: pages.at(-1),
  });
  const site = search.data?.localId === localId
    ? search.data.sites.find(result => result.id === localId && readableSite(result))
    : undefined;
  const app = site?.applications?.find(app =>
    app.uid === receipt.uid && app.namespace === receipt.namespace &&
    app.name === receipt.name && app.container === receipt.container
  );
  const next = site?.cursor;
  const canContinue = !!next && !pages.includes(next);

  if (site && app) return <PromotionReview initialReceipt={receipt} target={{ site, app }}
    revision={revision} sites={sites} ledger={ledger} chooseTarget={chooseTarget} showHistory={showHistory} />;

  return <section className="panel fleet-panel">
    <h2 tabIndex={-1} ref={heading}>Restore destination</h2>
    {search.busy ? <p role="status">Verifying the Deployment identity…</p>
      : canContinue ? <p>Page {pages.length + 1} did not contain this Deployment UID. Continue to the next results.</p>
      : <p className="error" role="alert">{search.error || "The Deployment in this receipt is unavailable."}</p>}
    <div className="fleet-line">
      <button type="button" tabIndex={0} onClick={showHistory}>Back to history</button>
      {!search.busy && enabled && (canContinue
        ? <button type="button" onClick={() => {
            heading.current?.focus();
            setPages([...pages, next]);
          }}>Next results</button>
        : <button type="button" onClick={() => {
            heading.current?.focus();
            setPages([]);
            retry(n => n + 1);
          }}>Restart lookup</button>
      )}
    </div>
  </section>;
}

function PeerLink({ site, localId }: { site: FleetSite; localId: string }) {
  const url = peerConsole(site, localId);
  return url && <a className="fleet-link" href={url} target="_blank" rel="noopener noreferrer">Open peer console</a>;
}

function Installations({
  sites, selected, localId, select,
}: {
  sites: FleetSite[];
  selected?: string;
  localId: string;
  select: (id: string) => void;
}) {
  return <table className="fleet-installation-table" role="table" aria-label="Installations">
    <thead role="rowgroup"><tr role="row">
      <th scope="col">Installation</th><th scope="col">Health</th><th scope="col">Platform</th>
      <th scope="col">Ready nodes</th><th scope="col">CPU usage</th><th scope="col">Last contact</th>
    </tr></thead>
    <tbody role="rowgroup">
      {sites.map(site => {
        const Icon = site.id === localId ? Boxes : Server;
        const readable = readableSite(site);
        return <tr role="row" key={site.id} className={selected === site.id ? "fleet-selected-row" : undefined}>
          <th scope="row">
            <button type="button" aria-pressed={site.id === selected}
              aria-label={"Inspect " + siteLabel(site)} onClick={() => select(site.id)}>
              <Icon size={22} aria-hidden /><span><strong>{site.label}</strong>
              <small>{site.id}{site.id === localId && " · Current console"}</small></span>
            </button>
          </th>
          <td role="cell" data-label="Health"><Status value={siteState(site)} /></td>
          <td role="cell" data-label="Platform">{readable && site.architectures?.length
            ? <div className="fleet-architectures">{site.architectures.map(value => <Badge key={value} value={value} />)}</div> : missing}
            {readable && site.version && <small>{site.version}</small>}
          </td>
          <td role="cell" data-label="Ready nodes">{readable && site.readyNodes !== undefined && site.nodes !== undefined
            ? site.readyNodes + " of " + site.nodes : missing}</td>
          <td role="cell" data-label="CPU usage">{readable && site.cpuPercent !== undefined
            ? <>{Math.round(site.cpuPercent)}%<Meter used={site.cpuPercent} total={100} /></> : missing}</td>
          <td role="cell" data-label="Last contact">{readable ? observation(site.observedAt) : missing}</td>
        </tr>;
      })}
    </tbody>
  </table>;
}
