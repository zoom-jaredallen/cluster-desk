import { Box, ChevronRight, CircleCheck, House, ListChecks, SlidersHorizontal, TriangleAlert } from "lucide-react";
import { Suspense, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import type {
  ManagedItem, NamespaceProfileList, NamespaceSetupRequest as Request, NamespaceSetupResult as Result,
} from "./api/generated";
import { Pair } from "./components";
import { ExchangeUnavailable, requestJSON } from "./json-request";
import { validNamespace } from "./model";
import { useData } from "./use-data";
import { compareRows, confirmedRequest, resumeRequest } from "./namespace-profile-model";
import { blockedBalancer, invalidQuota, LimitSheet } from "./namespace-profile-sheet";
import "./namespace-profiles.css";

const sections = { Overview: House, Limits: SlidersHorizontal, Resources: Box, Activity: ListChecks };
type Section = keyof typeof sections;
type Review = { result: Result; body?: Request };
const base = "/api/v1/namespace-setups/";
const label = (r: Result) => r.profileId + " " + r.version;
const receiptKey = (scope: string, name: string) => "namespace-setup/" + scope + "/" + name;

const validReceipt = (id: string) => /^[0-9a-f]{32}$/.test(id);
function savedReceipt(key: string) {
  try {
    const id = sessionStorage.getItem(key) ?? "";
    return validReceipt(id) ? id : "";
  } catch { return ""; }
}
function saveReceipt(key: string, id: string) {
  try {
    if (id) sessionStorage.setItem(key, id);
    else sessionStorage.removeItem(key);
  } catch { /* The active workspace still holds the receipt. */ }
}

class SetupError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message || "Unable to check namespace setup. Refresh and check permissions.");
    this.status = status;
  }
}

async function exchange(path: string, body?: Request, signal?: AbortSignal) {
  const result = await requestJSON<Result>(base + path, {
    method: body ? "POST" : "GET", body, signal,
    failure: (status, message) => new SetupError(status, message),
  });
  if (!result.state || !result.namespace || !result.requestId || !Array.isArray(result.rows) || !Array.isArray(result.steps) ||
    (body && (result.namespace !== body.namespace || result.profileId !== body.profileId ||
      result.version !== body.version || (body.uid && result.uid !== body.uid)))) {
    throw new ExchangeUnavailable("Setup result could not be verified. Check the saved state.");
  }
  return result;
}

const titles: Record<string, string> = {
  created: "Namespace created", incomplete: "Setup incomplete", verified: "Setup verified",
  unconfirmed: "Setup unconfirmed", drift: "Policies changed", restored: "Prior limits restored",
  blocked: "Setup blocked",
};

function Steps({ result }: { result: Result }) {
  return <dl className="np-steps">{result.steps.map(step => <div key={step.kind}>
    <dt>{step.kind}</dt><dd><strong>{step.state}</strong>{step.message && <small>{step.message}</small>}</dd>
  </div>)}</dl>;
}

function SetupRequest({ id }: { id: string }) {
  const [message, announce] = useState("");
  async function copy() {
    try {
      await navigator.clipboard.writeText(id);
      announce("Request ID copied.");
    } catch {
      announce("Select the request ID and copy it manually.");
    }
  }
  return <details className="np-defaults np-request">
    <summary><ChevronRight size={16} aria-hidden /><strong>Setup request</strong></summary>
    <div>
      <p>Use this ID in Activity to find the setup in another browser tab.</p>
      <div className="np-line"><code>{id}</code><button onClick={copy}>Copy request ID</button></div>
      <small role="status">{message}</small>
    </div>
  </details>;
}

function FindSetup({ busy, find }: { busy: boolean; find: (id: string) => void }) {
  const [value, update] = useState("");
  const id = value.trim();
  const valid = validReceipt(id);
  return <form className="np-find" onSubmit={event => {
    event.preventDefault();
    if (!busy && valid) find(id);
  }}>
    <label className="field">Request ID
      <input autoComplete="off" spellCheck={false} maxLength={64} value={value}
        aria-invalid={!!id && !valid} aria-describedby="np-receipt-hint"
        onChange={event => update(event.target.value)} />
    </label>
    <button disabled={busy || !valid}>Find setup</button>
    <small id="np-receipt-hint">Paste the 32-character ID from Setup request for this namespace.</small>
  </form>;
}

function Activity({ result, busy, check, review, view, canWrite }: {
  result: Result; busy: boolean; check: () => void; review: (request: Request) => void;
  view: () => void; canWrite: boolean;
}) {
  const target = { namespace: result.namespace, uid: result.uid ?? "" };
  const resume = canWrite && resumeRequest(result, target);
  const restore = canWrite && resumeRequest(result, target, true);
  const done = ["verified", "restored"].includes(result.state);
  const defaults = result.steps.some(s => s.kind === "ResourceQuota" && s.state === "verified") &&
    result.steps.some(s => s.kind === "LimitRange" && s.state !== "verified");
  return <section className="panel np-record">
    <div className="np-line">
      <h2>{done ? <CircleCheck aria-hidden /> : <TriangleAlert aria-hidden />}{titles[result.state] ?? "Setup activity"}</h2>
      <button onClick={check} disabled={busy}>Check saved state</button>
    </div>
    <p role="status">{result.message}</p>
    <Pair name="Namespace">{result.namespace} · {result.uid || "Identity unconfirmed"}</Pair>
    <Pair name="Profile">{label(result)}</Pair>
    <Steps result={result} />
    <SetupRequest key={result.requestId} id={result.requestId} />
    <div className="np-actions">
      {restore && <button onClick={() => review(restore)} disabled={busy}>Review rollback</button>}
      <button disabled={busy} onClick={view}>View limits</button>
      {resume && <button className="primary" disabled={busy} onClick={() => review(resume)}>
        {defaults ? "Review defaults" : "Review limits"}
      </button>}
    </div>
  </section>;
}

type Props = {
  item?: ManagedItem; policyAccess?: boolean; receiptScope: string; revision: number; initial?: Result;
  renderResources?: (namespace: string) => ReactNode; children?: ReactNode;
  created: (record: Result) => void; cancel: () => void;
};
export function NamespaceProfiles({ item, policyAccess = true, receiptScope, revision, initial, renderResources, children, created, cancel }: Props) {
  const [section, select] = useState<Section>(initial ? "Activity" : item ? "Overview" : "Limits");
  const [draftName, setName] = useState("");
  const namespace = item?.name ?? draftName;
  const uid = item?.uid;
  const key = receiptKey(receiptScope, namespace);
  const [saved, setSaved] = useState(() => initial?.requestId || (item ? savedReceipt(key) : ""));
  const [record, setRecord] = useState<Result | undefined>(initial);
  const [lookup, setLookup] = useState("");
  const [compare, setCompare] = useState(false);
  const [profileId, setProfileId] = useState("");
  const [overrides, setOverrides] = useState<Record<string, string>>({});
  const [preview, setPreview] = useState<Result>();
  const [review, setReview] = useState<Review>();
  const [error, fail] = useState("");
  const [stale, markStale] = useState(false);
  const [busy, setBusy] = useState(false);
  const [reload, refresh] = useState(0);
  const active = section === "Limits" || section === "Activity";
  const allowed = !item || (policyAccess && !!uid && item.status === "Active" && item.owner === "Cluster Desk");
  const readId = lookup || (compare && section === "Limits" ? "" : saved);
  const external = item?.owner === "External" || item?.owner === "Flux";
  const editing = section === "Limits" && (!saved || compare) && (allowed || external) && !review;
  const profiles = useData<NamespaceProfileList>(editing ? "/api/v1/namespace-profiles" : "", revision + reload);
  const profile = profiles.data?.items.find(p => p.id === profileId) ?? profiles.data?.items[0];
  const draft = profile && { namespace, uid, profileId: profile.id, version: profile.version,
    ...(Object.keys(overrides).length && { overrides }) };
  const title = useRef<HTMLHeadingElement>(null);
  const inFlight = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => inFlight.current?.abort(), []);
  useLayoutEffect(() => {
    if (review || !item) title.current?.focus();
  }, [review, item?.uid]);

  function go(tab: Section) {
    inFlight.current?.abort();
    setBusy(false);
    setLookup("");
    select(tab);
    document.getElementById("namespace-" + tab)?.focus();
  }

  // Visiting Overview and Resources makes no profile requests. Only reads and dry runs
  // follow section changes. Confirmations always require an explicit user action.
  useEffect(() => {
    if (!active || review) return;
    const id = readId;
    if (!id && (!editing || !profile || !uid)) return;
    const controller = new AbortController();
    const { signal } = controller;
    setBusy(true);
    if (id) markStale(false);
    if (!id) setPreview(undefined);
    const read = id ? exchange(encodeURIComponent(id), undefined, signal)
      : exchange("review", { namespace, uid, profileId: profile!.id, version: profile!.version }, signal);
    void read.then(result => {
      if (signal.aborted) return;
      if (!id) { setPreview(result); return; }
      if (result.namespace !== namespace || result.requestId !== id || (uid && result.uid !== uid)) {
        throw new SetupError(409, lookup ? "This request does not match this namespace and UID." : "Namespace identity changed. Check the replacement.");
      }
      if (lookup) {
        saveReceipt(key, id);
        setSaved(id);
        setLookup("");
      }
      fail("");
      if (!item && result.uid) created(result);
      else setRecord(result);
    }).catch(e => {
      if (signal.aborted) return;
      if (lookup) {
        setLookup("");
        fail(e.message);
        return;
      }
      if (id) {
        setRecord(undefined);
        if (e instanceof SetupError && e.status === 409) markStale(true);
        if (e instanceof SetupError && e.status === 404) {
          saveReceipt(key, "");
          setSaved("");
          go("Limits");
        }
      }
      fail(e instanceof SetupError && e.status === 409
        ? "Setup no longer matches this namespace or profile. " + e.message : e.message);
    }).finally(() => { if (!signal.aborted) setBusy(false); });
    return () => { controller.abort(); setBusy(false); };
  }, [active, section, readId, editing, profile?.id, profile?.version, uid, namespace, revision, reload, review]);

  async function run(request: Request, apply = false) {
    if (busy || request.namespace !== namespace || request.uid !== uid || (!allowed && !external)) return;
    const id = apply && review?.result.requestId;
    if (apply && (!allowed || !request.confirm || !id)) return;
    setBusy(true);
    fail("");
    const controller = new AbortController();
    inFlight.current = controller;
    const { signal } = controller;
    if (id) saveReceipt(key, id);
    try {
      const result = await exchange(apply ? "apply" : "review", request, signal);
      if (signal.aborted) return;
      if (id) {
        if (result.requestId !== id || ["review", "create", "export"].includes(result.state)) throw new ExchangeUnavailable("Check the saved setup before continuing.");
        setReview(undefined);
        if (!item && result.uid) { created(result); return; }
        setSaved(id);
        setRecord(result);
        setCompare(false);
        go("Activity");
      } else if (result.state === "export" && result.manifest) {
        setReview({ result });
      } else {
        const body = allowed && confirmedRequest(request, result);
        if (!body) {
          if (!request.requestId) setPreview(result);
          if (request.requestId && result.state === "drift") setRecord(result);
          fail(result.message || "The server could not confirm these changes. Check ownership and permissions.");
          return;
        }
        setReview({ body, result });
      }
    } catch (e) {
      if (signal.aborted) return;
      if (id) {
        setReview(undefined);
        if (e instanceof SetupError && e.status < 500 && e.status !== 409) saveReceipt(key, saved);
        else {
          setSaved(id);
          setRecord(undefined);
          setCompare(false);
          go("Activity");
          refresh(n => n + 1);
        }
      }
      fail(e instanceof Error ? e.message : "Setup failed. Check the saved state.");
    } finally {
      if (!signal.aborted) setBusy(false);
    }
  }

  const tabs = (Object.keys(sections) as Section[]).filter(t => t !== "Resources" || renderResources);
  const rows = profile ? compareRows(profile, preview?.rows ?? [], overrides) : [];
  const invalid = rows.some(invalidQuota);
  const validName = !!namespace && validNamespace(namespace) && !namespace.startsWith("kube-") && namespace !== "default";
  const changes = rows.filter(row => row.configured !== row.proposed).length;
  const reset = () => { setOverrides({}); setCompare(true); fail(""); go("Limits"); };
  const check = () => { fail(""); refresh(n => n + 1); };
  const cancelReview = () => {
    setReview(undefined);
    fail("");
    requestAnimationFrame(() => document.getElementById("namespace-" + section)?.focus());
  };
  const progress = busy && <p role="status">Checking namespace setup…</p>;
  const warning = error && <p className="error" role="alert">{error}</p>;

  if (review) {
    const { result, body } = review;
    const exporting = !body;
    const rollback = body?.rollback;
    return <div className="np-workspace np-review">
      <h1 tabIndex={-1} ref={title}>{exporting ? "Review export for " : !item ? "Review creation of " :
        rollback ? "Review rollback for " : "Review changes to "}{namespace}</h1>
      <LimitSheet title={rollback ? "Prior limits" : "Proposed limits"} profile={label(result)} rows={result.rows} checking creating={!item}>
        {warning}
        <div className="np-decision">
          <div>
            {blockedBalancer(result.rows) && <strong>New LoadBalancer Services will be blocked by this quota.</strong>}
            <p>{exporting ? "Download for Git review. This does not apply policies or change access." :
              !item ? "Create only the namespace. No access is granted. Review policies separately after creation." :
              rollback ? "Restore prior values for future admissions. Keep the namespace, workloads and claims." :
              result.message}</p>
            {result.steps.filter(s => s.kind === "Registry" || s.state === "blocked").map(s =>
              <p key={s.kind}>{s.kind} · {s.message}</p>)}
          </div>
          <div className="np-actions">
            <button disabled={busy} onClick={cancelReview}>Cancel</button>
            {exporting ? <a className="primary" download={namespace + "-limits.yaml"}
              href={"data:application/yaml;charset=utf-8," + encodeURIComponent(result.manifest!)}>
              Download manifest</a> :
              <button className="primary" disabled={busy || !allowed} onClick={() => run(body, true)}>
                {busy ? "Submitting…" : (!item ? "Create " : rollback ? "Restore limits in " : "Apply to ") + namespace}
              </button>}
          </div>
        </div>
      </LimitSheet>
    </div>;
  }
  function content() {
    if (section === "Overview") return children;
    if (section === "Resources") return <Suspense fallback={<p role="status">Loading resources…</p>}>
      {renderResources?.(namespace)}</Suspense>;
    if (saved && (!compare || section === "Activity")) {
      if (!record) return <section className="panel np-record">
        <h2>{stale ? "Review expired" : "Setup unconfirmed"}</h2>
        <p>Check the saved state before trying again. A replacement namespace needs a separate review.</p>
        <div className="np-actions">
          <button disabled={busy} onClick={check}>Check saved state</button>
          {item && allowed && stale && <button disabled={busy} onClick={reset}>Compare replacement</button>}
          {!item && <button disabled={busy} onClick={cancel}>Back to Namespaces</button>}
        </div>
      </section>;
      if (section === "Activity") return <Activity result={record} busy={busy} check={check}
        review={r => run(r)} view={() => { setCompare(false); go("Limits"); }} canWrite={allowed} />;
      const done = ["verified", "restored"].includes(record.state);
      return <LimitSheet rows={record.rows} title={done ? "Current limits" : "Last confirmed limits"}
        profile={label(record)} observed>
        <div className="np-decision">
          <div><strong>{titles[record.state]}</strong><p>{record.message}</p></div>
          <div className="np-actions">
            {(done || record.state === "drift") && (allowed || external) &&
              <button onClick={reset}>Compare profile</button>}
            <button className="primary" onClick={() => go("Activity")}>{done ? "View record" : "Continue setup"}</button>
          </div>
        </div>
      </LimitSheet>;
    }
    if (section === "Activity" && item?.owner === "Cluster Desk" && uid) return <section className="panel np-record">
      <div className="np-line">
        <h2>No setup recorded in this tab</h2>
        {allowed && <button onClick={reset}>Compare profile</button>}
      </div>
      <FindSetup busy={busy} find={id => { fail(""); setLookup(id); }} />
    </section>;
    if (!allowed && !external) return <section className="panel np-record">
      <h2>Read only</h2><p>{item?.reason || (!policyAccess
        ? "Request workload enrolment and policy permissions before applying a profile."
        : "This namespace is outside profile management.")}</p>
    </section>;
    if (section === "Activity") return <section className="panel np-record">
      <h2>Managed externally</h2><button onClick={reset}>Compare profile</button>
    </section>;
    if (profiles.error) return <p role="alert">{profiles.error} <button onClick={check}>Retry</button></p>;
    if (!profile || !draft) return <p role="status">{profiles.busy ? "Loading profiles…" : "No approved profiles available."}</p>;
    return <>
      {!item && <label className="field np-name">Namespace name
        <input required maxLength={63} value={draftName} aria-invalid={!!draftName && !validName}
          onChange={e => { setName(e.target.value); fail(""); }} />
        <small>Use up to 63 lowercase letters, digits and internal hyphens. System names are protected.</small>
      </label>}
      {external && <p className="notice">Externally managed · Export for Git review. No policies will be applied here.</p>}
      <LimitSheet title={item ? "Namespace limits" : "Proposed limits"}
        profile={<select aria-label="Profile" value={profile.id} disabled={busy} onChange={e => {
          setProfileId(e.target.value); setOverrides({}); setPreview(undefined); fail("");
        }}>{profiles.data?.items.map(p => <option value={p.id} key={p.id}>{p.name} {p.version}</option>)}</select>}
        rows={rows} checked={!!preview && ["review", "verified", "export"].includes(preview.state)} creating={!item} edit={(key, value) => { setOverrides(old => ({ ...old, [key]: value })); fail(""); }}>
        {invalid && <p className="np-excluded np-warning" role="alert">
          Use non-negative quantities such as 2 CPU, 4Gi memory or 20Gi storage and whole load balancer counts.</p>}
        {preview && ["incomplete", "blocked", "verified"].includes(preview.state) && !Object.keys(overrides).length &&
          <p className="np-excluded np-warning">{preview.message}</p>}
        {!!profile.registryProfileIds?.length && <p className="np-excluded">
          Registry selection · {profile.registryProfileIds.join(", ")}. Verify separately. This does not enforce admission.</p>}
        <div className="np-decision">
          <div>
            {blockedBalancer(rows) && <strong>New LoadBalancer Services will be blocked.</strong>}
            <p>{item ? "Existing workloads keep running. Quota left excludes other policies and physical capacity." :
              "No access is granted. Review policies after creation."}</p>
          </div>
          <div className="np-actions">
            <button disabled={busy} onClick={() => {
              if (!item) { cancel(); return; }
              setOverrides({}); setCompare(false); fail(""); go("Overview");
            }}>Cancel</button>
            <button className="primary" disabled={busy || profiles.busy || invalid || !validName || (!changes && !external)}
              onClick={() => run(draft)}>{!item ? "Review creation" : external ? "Review export" :
                "Review " + changes + (changes === 1 ? " change" : " changes")}</button>
          </div>
        </div>
      </LimitSheet>
    </>;
  }
  return <div className="np-workspace">
    {item ? <>
      <div className="np-line">
        <div><h1>{namespace}</h1><p>{item.detail || "Namespace"} · {item.owner || "Owner unknown"}</p></div>
        <div className="np-actions">
          <a href={"#/limits?" + new URLSearchParams({ namespace, scope: namespace })}>Quotas and limits</a>
          {section === "Overview" && (allowed || external) &&
            <button className="primary" onClick={() => go("Limits")}>{saved ? "View limits" : "Compare profile"}</button>}
        </div>
      </div>
      <div className="np-tabs" role="tablist" aria-label="Namespace sections">
        {tabs.map((tab, index) => {
          const Icon = sections[tab];
          return <button key={tab} id={"namespace-" + tab} role="tab" aria-controls="namespace-section"
            aria-selected={section === tab} tabIndex={section === tab ? 0 : -1}
            onClick={() => go(tab)} onKeyDown={event => {
              const next = { ArrowLeft: index - 1, ArrowRight: index + 1, Home: 0, End: tabs.length - 1 }[event.key];
              if (next === undefined) return;
              event.preventDefault();
              go(tabs[(next + tabs.length) % tabs.length]);
            }}><Icon size={16} aria-hidden />{tab}</button>;
        })}
      </div>
    </> : <h1 ref={title} tabIndex={-1}>Create with profile</h1>}
    <div className="np-body" role={item ? "tabpanel" : undefined} id="namespace-section"
      aria-labelledby={item ? "namespace-" + section : undefined}>
      {active && progress}{active && warning}{content()}
    </div>
  </div>;
}
