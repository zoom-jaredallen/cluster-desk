import { useEffect, useRef, useState, type Ref } from "react";
import { ChevronRight, Container, RefreshCw } from "lucide-react";
import type { ImageCandidate, ImageProfile, ImageProfiles, ImageTarget, ImageUpdateReport, ImageUpdateRequest } from "./api/generated";
import { ExchangeUnavailable } from "./json-request";
import { preferenceKey } from "./preference-key";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import { useVisibleRefresh } from "./use-visible-refresh";
import {
  LifecycleNotice, LifecycleProblem, LifecycleReview, StepStatus, lifecyclePost, lifecycleRead, lifecycleTime,
  operationPath, useLifecycleSubmit,
} from "./stack-progress";

const CHECK_LIMIT = 20;
const REVIEW_LIMIT = 10;
const keyOf = (row: ImageCandidate) => row.target.uid + "/" + row.target.container;
const identity = (row: ImageCandidate) => row.target.name + " / " + row.target.container;
const repoOf = (row: ImageCandidate) => row.target.repository || row.component.repository || "";
const choices = ["patch", "minor", "pinned", "explicit"] as const;
type Config = Pick<ImageTarget, "profile" | "policy" | "reference" | "prerelease" | "route">;
type Intent = { result: ImageUpdateReport; body: ImageUpdateRequest; id: string };

function preference(namespace: string, row: ImageCandidate) {
  return preferenceKey("image-policy." + namespace + "." + keyOf(row));
}

function imagePolicy(namespace: string, row: ImageCandidate): Config {
  try {
    const value = localStorage.getItem(preference(namespace, row));
    if (choices.some(choice => choice === value)) return { policy: value! };
  } catch { /* Browsing policies can disable storage. */ }
  return { policy: row.target.policy || "patch" };
}

function canonicalHost(host: string) {
  const value = host.toLowerCase();
  return value === "registry-1.docker.io" || value === "index.docker.io" ? "docker.io" : value;
}

function matches(row: ImageCandidate, profile: ImageProfile) {
  const [first, ...rest] = row.component.image.split("/");
  const host = canonicalHost(rest.length && (/[.:]/.test(first) || first === "localhost") ? first : "docker.io");
  const repo = repoOf(row);
  return row.target.profile === profile.id ||
    (host === canonicalHost(profile.host) && (repo === profile.repository || repo.startsWith(profile.repository + "/")));
}

function linkToOwner(url: string) {
  if (/^#\/[a-z][a-z-]*(?:\?|$)/.test(url)) return url;
  try {
    const path = new URL(url);
    if (path.protocol === "https:" && !path.username && !path.password) return path.href;
  } catch { /* A malformed owner link is unavailable. */ }
}

function ImageEvidence({ row, config, configure, profiles }: {
  row: ImageCandidate;
  config?: Config;
  configure?: (changes: Config) => void;
  profiles?: ImageProfile[];
}) {
  const verified = row.state === "verified";
  const applied = verified || row.admitted;
  const owner = row.owner || row.component.owner;
  const link = row.link && linkToOwner(row.link);
  const available = row.platforms?.map(platform => platform.toUpperCase()).join(" · ");
  const required = row.requiredPlatforms?.map(platform => platform.toUpperCase()).join(" · ");
  const registries = profiles?.filter(profile => matches(row, profile)) ?? [];
  return <section className="panel lifecycle-panel">
    <div className="lifecycle-section-heading"><h2><Container size={19} /> {row.target.name} / {row.target.container}</h2><StepStatus state={row.state} /></div>
    <dl className="lifecycle-facts">
      <div><dt>{applied ? "Previous image" : "Running image"}</dt><dd><code>{row.previousImage || row.component.image}</code></dd></div>
      {row.currentDigest && <div><dt>{applied ? "Previous digest" : "Observed digest"}</dt><dd><code>{row.currentDigest}</code></dd></div>}
      {(row.candidateImage || row.candidateDigest) && <div><dt>{verified ? "Verified image" : applied ? "Admitted image" : "Proposed image"}</dt><dd><code>{row.candidateImage || row.candidateDigest}</code></dd></div>}
      <div><dt>Linux platforms</dt><dd>{available || "Unknown"}{required ? " · Required " + required : ""}</dd></div>
      {row.target.route && <div><dt>Service to verify</dt><dd>{row.target.route}</dd></div>}
      <div><dt>Managed by</dt><dd>{owner || "Unknown"}{link && <> · <a href={link}>Open owner</a></>}</dd></div>
      <div><dt>Checked</dt><dd>{row.checkedAt ? lifecycleTime(row.checkedAt) : "Awaiting a check"}</dd></div>
      {row.change && row.change !== "none" && <div><dt>Change</dt><dd>{row.change.replaceAll("-", " ")}</dd></div>}
      {row.provenance && <div><dt>Source</dt><dd>{row.provenance}</dd></div>}
      {row.recoveryDigest && <div><dt>Recovery digest</dt><dd><code>{row.recoveryDigest}</code></dd></div>}
      {row.retryAt && <div><dt>Retry after</dt><dd>{lifecycleTime(row.retryAt)}</dd></div>}
    </dl>
    {row.reason && <p>{row.reason}</p>}
    {!!row.blockers?.length && <ul className="lifecycle-blockers">{row.blockers.map((message, i) => <li key={i}>{message}</li>)}</ul>}
    {configure && config && <fieldset className="lifecycle-fieldset">
      <legend>Image check settings</legend>
      <div className="lifecycle-fields">
        <label>Registry profile<select value={config.profile || ""} onChange={e => configure({ profile: e.target.value })}>
          <option value="">Choose approved profile</option>
          {registries.map(profile => <option key={profile.id} value={profile.id}>{profile.id} · {profile.host}/{profile.repository}</option>)}
        </select></label>
        <label>Version policy<select value={config.policy || "patch"} onChange={e => configure({ policy: e.target.value })}>
          <option value="patch">Patch only</option><option value="minor">Minor and patch</option>
          <option value="pinned">Keep current version</option><option value="explicit">Choose a tag or digest</option>
        </select></label>
        {config.policy === "explicit" && <label>Target tag or digest<input value={config.reference ?? ""} onChange={e => configure({ reference: e.target.value })} /></label>}
        <label>Service to verify (optional)<input value={config.route ?? ""} onChange={e => configure({ route: e.target.value })} /></label>
        <label className="lifecycle-check"><input type="checkbox" checked={!!config.prerelease} disabled={config.policy === "pinned"} onChange={e => configure({ prerelease: e.target.checked })} /> Include prereleases</label>
      </div>
      <p className="muted">When specified, rollout verification checks the selected Service and its ready endpoints.</p>
      {!registries.length && <p className="muted">No matching approved registry profile is available for this repository.</p>}
      {!!row.availableTags?.length && <details><summary>Observed tags ({row.availableTags.length})</summary><ul>{row.availableTags.map(tag => <li key={tag}>{tag}</li>)}</ul></details>}
    </fieldset>}
  </section>;
}

type ImageProps = {
  heading: Ref<HTMLHeadingElement>;
  base: string;
  namespace: string;
  writable: boolean;
  active: boolean;
  selectedStack?: Map<string, string>;
  focus: string;
  select: (id: string) => void;
  stackOnly: boolean;
  operation: string;
  openOperation: (id: string) => void;
  leaveOperation: () => void;
  revision: number;
  onDirty: (value: boolean | "busy" | "saved") => void;
};

// Keep preferences and the last acknowledged write across navigation. The
// inventory snapshot, continuation reads and review choices belong to one view.
export function ImageUpdates(props: ImageProps) {
  const [receipt, setReceipt] = useState<ImageUpdateReport>();
  const [config, setConfig] = useState<Record<string, Config>>({});
  return props.active ? <ImageView key={props.operation} {...props}
    receipt={receipt} setReceipt={setReceipt} config={config} setConfig={setConfig} /> : null;
}

function ImageView({
  base, namespace, writable, selectedStack, focus, select, stackOnly, operation, openOperation, leaveOperation, revision, onDirty,
  heading, receipt, setReceipt, config, setConfig,
}: ImageProps & {
  receipt?: ImageUpdateReport;
  setReceipt: (report: ImageUpdateReport) => void;
  config: Record<string, Config>;
  setConfig: (update: (old: Record<string, Config>) => Record<string, Config>) => void;
}) {
  const [refresh, setRefresh] = useState(0);
  const [pulse, setPulse] = useState(0);
  const [pages, setExtra] = useState<{ source?: ImageUpdateReport; items: ImageCandidate[]; continuation?: string }>();
  const [checked, setChecked] = useState<Record<string, ImageCandidate>>({});
  const [selected, setSelected] = useState<string[]>([]);
  const [review, setReview] = useState<Intent>();
  const [reverse, setReverse] = useState<string[]>([]);
  const reviewOpener = useRef<HTMLElement | null>(null);
  const request = useLifecycleSubmit();
  const lookup = useData<ImageUpdateReport>(!operation ? base : "", refresh + revision, undefined, 15000);
  const profiles = useData<ImageProfiles>(!operation && !!lookup.data?.items?.length ? lifecyclePath(namespace) : "", revision + refresh, undefined, 15000);
  const result = useData<ImageUpdateReport>(operation ? operationPath(base, operation) : "", pulse + revision, undefined, 15000);
  const running = result.data?.phase || (receipt?.requestId === operation ? receipt.phase : "");
  useVisibleRefresh(operation && ["pending", "running"].includes(running || "") ? 8000 : 0, () => setPulse(n => n + 1));
  const observed = result.data?.namespace === namespace ? result.data : undefined;
  const currentReceipt = observed || (receipt?.requestId === operation ? receipt : undefined);
  const extra = pages?.source === lookup.data ? pages : undefined;
  const rows = lookup.data?.namespace === namespace ? [...lookup.data.items, ...(extra?.items ?? [])] : [];
  const directory = Array.from(new Map(rows.map(row => [keyOf(row), checked[keyOf(row)] ?? row])).values());
  const continuation = extra ? extra.continuation : lookup.data?.continuation;
  const componentOf = (row: ImageCandidate) => {
    const id = selectedStack?.get(keyOf(row));
    return id || keyOf(row);
  };
  const scoped = directory.filter(row => !stackOnly || selectedStack?.has(keyOf(row)));
  const activeScope = stackOnly ? [...(selectedStack?.keys() ?? [])].join(",") : "*";
  useEffect(() => { setSelected([]); }, [activeScope]);
  useEffect(() => {
    setExtra(undefined);
    setChecked({});
    setSelected([]);
  }, [revision]);
  const table = useRows<ImageCandidate>({
    name: "Image inventory",
    placeholder: "Find an image",
    searchLabel: "Find an image",
    initialSize: 10,
    rows: scoped,
    extra: row => [row.currentDigest, row.candidateDigest, row.component.image, row.candidateImage, row.target.container],
    columns: [
      { key: "component", label: "Component", value: row => row.target.name, render: row => (
        <button className="lifecycle-text-button" aria-pressed={componentOf(row) === focus} onClick={() => select(componentOf(row))}>
          <span><strong>{row.target.name}</strong><small>{row.target.container}</small></span><ChevronRight size={15} aria-hidden="true" />
        </button>
      ) },
      { key: "running", label: "Running", value: row => row.currentTag || row.currentDigest,
        render: row => row.currentTag || row.currentDigest?.slice(0, 19) || "Observed image" },
      { key: "compared", label: "Compared", value: row => row.candidateTag || row.candidateDigest,
        render: row => row.candidateTag || row.candidateDigest?.slice(0, 19) || "—" },
      { key: "platforms", label: "Linux platforms", value: row => row.platforms?.map(value => value.toUpperCase()).join(" · ") || "Unknown" },
      { key: "status", label: "Status", value: row => row.state, render: row => (
        <><StepStatus state={row.state} />{row.blockers?.[0] && <small>{row.blockers[0]}</small>}</>
      ) },
    ],
    groups: [
      { key: "registry", label: "Registry profile", all: "All profiles", value: row => row.target.profile || "Unassigned" },
      { key: "repository", label: "Repository", all: "All repositories", value: row => repoOf(row) || "Unassigned" },
    ],
  });
  const picked = scoped.find(row => componentOf(row) === focus) ?? table.shown[0];
  const pickedRows = selected.flatMap(id => { const row = scoped.find(item => keyOf(item) === id); return row ? [row] : []; });
  const ready = pickedRows.filter(row => row.state === "available");
  const registryProfiles = profiles.data?.items ?? [];
  const canWrite = writable && !!(lookup.data?.writable || currentReceipt?.writable);

  function effective(row: ImageCandidate): Config {
    const eligibleProfiles = row.target.profile ? [] : registryProfiles.filter(profile => matches(row, profile));
    return {
      profile: row.target.profile || (eligibleProfiles.length === 1 ? eligibleProfiles[0].id : undefined),
      prerelease: row.target.prerelease,
      route: row.target.route,
      ...imagePolicy(namespace, row),
      ...config[keyOf(row)],
    };
  }

  function target(row: ImageCandidate): ImageTarget {
    const choice = effective(row);
    return {
      ...row.target,
      ...choice,
      reference: choice.policy === "explicit" ? choice.reference?.trim() : undefined,
      prerelease: choice.policy !== "pinned" && !!choice.prerelease,
    };
  }

  function configure(row: ImageCandidate, changes: Config) {
    const id = keyOf(row);
    setConfig(old => ({ ...old, [id]: { ...effective(row), ...changes } }));
    setChecked(old => {
      const next = { ...old };
      delete next[id];
      return next;
    });
    if (changes.policy) {
      try { localStorage.setItem(preference(namespace, row), changes.policy); } catch { /* Optional preference. */ }
    }
  }

  function selectRow(id: string) {
    setSelected(old => old.includes(id) ? old.filter(value => value !== id) : old.length < CHECK_LIMIT ? [...old, id] : old);
  }

  function check() {
    void request.run(async signal => {
      const targets = pickedRows.map(target);
      const incomplete = targets.find(item => !item.profile || (item.policy === "explicit" && !item.reference));
      if (incomplete) throw Error("Choose an approved registry profile and any required tag or digest for " + incomplete.name + " / " + incomplete.container + ".");
      const report = await lifecyclePost<ImageUpdateReport>(base + "/check", { targets }, signal);
      if (report.namespace !== namespace) throw Error("The check returned a different namespace.");
      setChecked(old => {
        const next = { ...old };
        for (const row of pickedRows) delete next[keyOf(row)];
        for (const row of report.items) next[keyOf(row)] = row;
        return next;
      });
    });
  }

  function preview(body: ImageUpdateRequest) {
    reviewOpener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    void request.run(async signal => {
      const result = await lifecyclePost<ImageUpdateReport>(base + "/review", body, signal);
      if (result.namespace !== namespace) throw Error("The review returned a different namespace.");
      setReview({ result, body, id: crypto.randomUUID() });
    });
  }

  function apply(confirmation: string) {
    if (!review) return;
    const { id, body, result: pending } = review;
    onDirty("busy");
    void request.run(async signal => {
      try {
        let next: ImageUpdateReport;
        try {
          next = await lifecyclePost<ImageUpdateReport>(base + "/apply", { ...body, requestId: id, reviewId: pending.reviewId, confirmation }, signal);
        } catch (reason) {
          if (!(reason instanceof ExchangeUnavailable)) throw reason;
          const recovered = await lifecycleRead<ImageUpdateReport>(operationPath(base, id), signal).catch(() => undefined);
          if (!recovered) throw Error("The operation is unavailable. Reopen request " + id + " from History or retry this confirmation to recover the same request.");
          next = recovered;
        }
        if (next.namespace !== namespace) throw Error("The operation returned a different namespace.");
        const operationId = next.requestId || id;
        setReceipt({ ...next, requestId: operationId });
        setReview(undefined);
        setReverse([]);
        onDirty(false);
        openOperation(operationId);
      } catch (error) {
        if (!signal.aborted) onDirty(false);
        throw error;
      }
    });
  }

  function loadMore() {
    void request.run(async signal => {
      const next = await lifecycleRead<ImageUpdateReport>(base + "?continue=" + encodeURIComponent(continuation ?? ""), signal);
      if (next.namespace !== namespace) throw Error("The next page returned a different namespace.");
      setExtra({ source: lookup.data, items: [...(extra?.items ?? []), ...next.items], continuation: next.continuation });
    });
  }

  function reload() {
    setExtra(undefined);
    setChecked({});
    setSelected([]);
    request.clearError();
    setRefresh(n => n + 1);
  }

  const reviewTitle = review?.body.action === "reverse" ? "Review image restoration"
    : review?.body.action === "retry" ? "Review image retry"
      : review?.body.action === "skip" ? "Review skipping remaining images" : "Review image updates";
  const applyTitle = review?.body.action === "reverse" ? "Restore previous images"
    : review?.body.action === "retry" ? "Retry image updates"
      : review?.body.action === "skip" ? "Skip remaining images" : "Apply image updates";
  const operationRow = currentReceipt?.items.find(row => componentOf(row) === focus) ?? currentReceipt?.items[0];
  const restorable = currentReceipt?.items.filter(row => (row.state === "verified" || row.admitted) && row.recoveryDigest) ?? [];
  const restoreTargets = restorable.filter(row => reverse.includes(keyOf(row))).map(row => row.target);
  useEffect(() => { setReverse([]); }, [currentReceipt]);
  const attemptedRecovery = !restorable.length && currentReceipt?.items.some(row =>
    row.admitted === undefined && ["blocked", "rolling-out"].includes(row.state) && row.recoveryDigest,
  );

  return <>
    {request.error && !review && <LifecycleProblem>{request.error}</LifecycleProblem>}
    {operation ? <>
      <section className="panel lifecycle-panel">
        <div className="lifecycle-section-heading">
          <div><h2 tabIndex={-1} ref={heading}>Image update operation</h2><code>{operation}</code></div>
          <div className="lifecycle-actions">
            <button onClick={leaveOperation}>Back to image inventory</button>
            <button onClick={() => setPulse(n => n + 1)} disabled={result.busy}><RefreshCw size={16} /> Refresh operation</button>
          </div>
        </div>
        {result.error && <LifecycleProblem>{result.error}</LifecycleProblem>}
        {!currentReceipt && result.busy && <p role="status">Reading operation…</p>}
        {currentReceipt && <>
          <p role="status"><StepStatus state={currentReceipt.phase} /></p>
          <LifecycleNotice report={currentReceipt} />
          <ul className="lifecycle-selection">
            {currentReceipt.items.map(row => <li className="lifecycle-result-row" key={keyOf(row)}>
              <button aria-pressed={operationRow && keyOf(operationRow) === keyOf(row)} onClick={() => select(componentOf(row))}>
                <span><strong>{identity(row)}</strong>{row.reason && <small>{row.reason}</small>}</span><StepStatus state={row.state} />
              </button>
            </li>)}
          </ul>
          {currentReceipt.continuation && <button onClick={() => openOperation(currentReceipt.continuation!)}>Open continuation</button>}
          {!currentReceipt.continuation && canWrite && <div className="lifecycle-actions">
            {["blocked", "running", "pending", "failed"].includes(currentReceipt.phase) && <>
              <button disabled={request.busy || !!result.error} onClick={() => preview({ action: "retry", operationId: operation })}>Review retry</button>
              <button disabled={request.busy || !!result.error} onClick={() => preview({ action: "skip", operationId: operation })}>Review skipping remaining</button>
            </>}
          </div>}
          {!currentReceipt.continuation && canWrite && attemptedRecovery && <div className="lifecycle-actions">
            <button disabled={request.busy || !!result.error} onClick={() => preview({ action: "reverse", operationId: operation })}>Check restoration eligibility</button>
          </div>}
          {!currentReceipt.continuation && canWrite && !!restorable.length && <fieldset className="lifecycle-fieldset">
            <legend>Restore previous images</legend>
            <p>Restoring an image leaves persistent data at its current version. Review data recovery separately after a migration.</p>
            {restorable.map(row => <label className="lifecycle-check" key={keyOf(row)}>
              <input type="checkbox" checked={reverse.includes(keyOf(row))}
                onChange={e => setReverse(e.target.checked ? [...reverse, keyOf(row)] : reverse.filter(id => id !== keyOf(row)))} disabled={request.busy || result.busy} /> {identity(row)}
            </label>)}
            <button disabled={request.busy || result.busy || !!result.error || !restoreTargets.length}
              onClick={() => restoreTargets.length && preview({ action: "reverse", operationId: operation, targets: restoreTargets })}>
              Review image restoration
            </button>
          </fieldset>}
        </>}
      </section>
      {operationRow && <ImageEvidence row={operationRow} />}
    </> : <>
      <section className="panel lifecycle-panel lifecycle-queue">
        <div className="lifecycle-section-heading"><h2 tabIndex={-1} ref={heading}>Image updates</h2>
          <button type="button" onClick={reload} disabled={lookup.busy || request.busy}><RefreshCw size={16} /> Refresh image inventory</button>
        </div>
        {!lookup.data && lookup.busy && <p role="status">Reading container images…</p>}
        {lookup.error && <LifecycleProblem>{lookup.error}</LifecycleProblem>}
        {profiles.error && <LifecycleProblem>Approved registry profiles are unavailable. {profiles.error}</LifecycleProblem>}
        {lookup.data && !directory.length && <p>No Deployment containers found in this namespace.</p>}
        {(directory.length > 0 || continuation) && <>
          {stackOnly && <p className="muted">Showing containers whose Deployment identities match the selected stack receipt.</p>}
          {!canWrite && <p className="muted">Image updates are unavailable in this namespace. You can check images through an approved registry.</p>}
          <div className="lifecycle-command-strip">
            <span role="status">{pickedRows.length} selected · {ready.length} available</span>
            <div className="lifecycle-actions">
              <button disabled={!pickedRows.length || request.busy || lookup.busy} onClick={check}><RefreshCw size={16} /> Check selected images</button>
              {canWrite && <button className="primary" disabled={!ready.length || ready.length > REVIEW_LIMIT || request.busy || lookup.busy}
                onClick={() => preview({ targets: ready.map(target) })}>Review selected updates</button>}
            </div>
            {ready.length > REVIEW_LIMIT && <p>Review up to {REVIEW_LIMIT} images at a time. Remove some selections to continue.</p>}
          </div>
          <RowTable view={table} rowKey={keyOf} empty={continuation ? "Load more to continue searching." : "No matching images."}
            activateRow={row => select(componentOf(row))} selection={{
              head: <span className="sort-prefix">Select container</span>,
              cell: row => {
                const id = keyOf(row);
                const included = selected.includes(id);
                return <input type="checkbox" checked={included} disabled={request.busy || (!included && selected.length >= CHECK_LIMIT)}
                  aria-label={"Select " + identity(row)} onChange={() => selectRow(id)} />;
              },
            }} />
          {continuation && <button disabled={request.busy || lookup.busy} onClick={loadMore}>Load more images</button>}
        </>}
      </section>
      {picked && <ImageEvidence row={picked} profiles={registryProfiles} config={effective(picked)} configure={request.busy ? undefined : changes => configure(picked, changes)} />}
    </>}
    {review && <LifecycleReview title={reviewTitle} applyLabel={applyTitle} apply={apply} canApply={canWrite} report={review.result}
      close={() => {
        setReview(undefined);
        request.clearError();
        window.requestAnimationFrame(() => reviewOpener.current?.focus());
      }} busy={request.busy} error={request.error}>
      <p>Namespace <strong>{namespace}</strong>. Check each container and its recovery digest before applying.</p>
      <ol className="lifecycle-review-images">{review.result.items.map(row => <li key={keyOf(row)}><ImageEvidence row={row} /></li>)}</ol>
    </LifecycleReview>}
  </>;
}

const lifecyclePath = (namespace: string) => "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/image-registries";
