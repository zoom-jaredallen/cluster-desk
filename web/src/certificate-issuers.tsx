import { reviewExpired, useReviewExpired } from "./use-review-expiry";
import { ExchangeUnavailable, requestJSON } from "./json-request";
import { applicationName } from "./brand";
import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { ArrowLeft, ExternalLink, Plus, RefreshCw } from "lucide-react";
import { NamespaceField } from "./access";
import type {
  PKIIssuerChange, PKIIssuerChangeResult, PKIIssuerConfig, PKIIssuerCredentialChange,
  PKIIssuerCredentialResult, PKIIssuerDetail, PKIIssuerInventory, PKIIssuerOptions, PKIIssuerSummary,
} from "./api/generated";
import { Drawer, NameList, PageActions, Pair, Status } from "./components";
import {
  duplicateIssuerConfig, initialIssuerConfig, IssuerProviderFields, IssuerProviderSelect,
  IssuerSettingsPreview, providerLabels,
} from "./certificate-issuer-fields";
import { validNamespace } from "./model";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import "./certificate-issuers.css";

type Props = { namespace: string; revision: number; writable: boolean };
type Action = PKIIssuerChange["action"];
type ExistingAction = Exclude<Action, "create">;
type Kind = PKIIssuerSummary["kind"];

const issuerActions: Record<Action, string> = {
  create: "Create issuer",
  clone: "Create replacement",
  edit: "Apply changes",
  retire: "Retire issuer",
};

const actionTitles: Record<Action, string> = {
  create: "Create issuer",
  clone: "Create replacement issuer",
  edit: "Edit issuer",
  retire: "Retire issuer",
};

const date = (value?: string) => value ? new Date(value).toLocaleString("en-GB",{day:"numeric",month:"short",year:"numeric",hour:"2-digit",minute:"2-digit",timeZone:new URLSearchParams(location.hash.split("?")[1]).get("zone")==="local"?undefined:"UTC",timeZoneName:"short"}) : "—";
const registration=(v:PKIIssuerSummary)=>v.registration?v.registration[0].toUpperCase()+v.registration.slice(1):v.provider!=="acme"?"—":v.accountRegistered?"Registered":"Unknown";
const labels: Record<string, string> = {
  ready: "Ready", pending: "Pending", notReady: "Not ready", unknown: "Waiting",
  retiring: "Retiring", available: "Available", missing: "Missing",
  missingKey: "Missing key", invalid: "Invalid", unverified: "Unverified",
};

function issuerParams() {
  const p = new URLSearchParams(location.hash.split("?")[1]);
  for (const part of ["certificate", "scope", "issuer", "issuerNamespace", "issuerAction", "testIssuer", "testIssuerKind"]) p.delete(part);
  p.set("tab", "issuers");
  return p;
}

function issuerDirectory(action?: Action) {
  const p = issuerParams();
  if (action) p.set("issuerAction", action);
  return "#/certificates?" + p;
}

export function issuerLink(name: string, namespace = "", action?: Action) {
  const p = issuerParams();
  p.set("issuer", name);
  if (namespace) p.set("issuerNamespace", namespace);
  if (action) p.set("issuerAction", action);
  return "#/certificates?" + p;
}

function issuerAPI(ns: string) {
  return "/api/v1/" + (ns ? "namespaces/" + encodeURIComponent(ns) + "/" : "") + "pki/";
}

function testRequestLink(issuer: PKIIssuerSummary, scoped: string) {
  const p = new URLSearchParams({
    testIssuer: issuer.name,
    testIssuerKind: issuer.kind,
  });
  const ns = issuer.namespace || scoped;
  if (ns) p.set("namespace", ns);
  return "#/certificates?" + p;
}

function leafLink(namespace: string, name: string) {
  const p = issuerParams();
  p.delete("tab");
  p.set("certificate", name);
  p.set("scope", namespace);
  return "#/certificates?" + p;
}

function useIssuerPost() {
  const abort = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => () => abort.current?.abort(), []);

  async function submit<T>(url: string, value: unknown): Promise<T | undefined> {
    if (abort.current) return;
    const controller = new AbortController();
    abort.current = controller;
    setBusy(true);
    try {
      return await requestJSON<T>(url, {
        method: "POST", body: value, signal: controller.signal,
        failure: (_, message) => Error(message || "The issuer operation could not be completed."),
      });
    } catch (error) {
      if (!controller.signal.aborted) throw error;
    } finally {
      abort.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  return { busy, submit };
}

export function IssuerWorkspace(props: Props) {
  const p = new URLSearchParams(location.hash.split("?")[1]);
  const name = p.get("issuer") || "";
  const ns = p.get("issuerNamespace") || "";
  const action = p.get("issuerAction") || "";
  const [notice, setNotice] = useState("");
  if (name) {
    return (
      <IssuerDetails
        key={ns + "/" + name}
        {...props}
        name={name}
        ns={ns}
        action={action}
        accepted={(result) => {
          if (result.issuer.state === "retiring") {
            setNotice("Retirement accepted for " + result.issuer.name + ".");
            location.hash = issuerDirectory();
          } else {
            setNotice("Issuer change accepted. Verify reconciliation below.");
            location.hash = issuerLink(result.issuer.name, result.issuer.namespace);
          }
        }}
        notice={notice}
      />
    );
  }
  return (
    <IssuerDirectory
      key={props.namespace}
      {...props}
      create={action === "create"}
      notice={notice}
      accepted={(result) => {
        setNotice("Issuer created. Check readiness before requesting a certificate.");
        location.hash = issuerLink(result.issuer.name, result.issuer.namespace);
      }}
    />
  );
}

function IssuerDirectory({ namespace, revision, writable, create, accepted, notice }: Props & {
  create: boolean;
  accepted: (result: PKIIssuerChangeResult) => void;
  notice: string;
}) {
  const result = useData<PKIIssuerInventory>(
    issuerAPI("") + "issuers" + (namespace ? "?" + new URLSearchParams({ namespace }) : ""),
    revision,
  );
  const data = result.data;
  const canCreate = writable && data &&
    (data.options.cluster && data.clusterState === "available" ||
      data.options.namespaced && (data.issuerState === "available" || !namespace && data.issuerState === "denied"));
  // This directory is keyed by namespace. Keep only the wizard options
  // through a temporary read failure, never the directory rows or authority.
  const [createOptions, setCreateOptions] = useState<PKIIssuerOptions>();
  useEffect(() => {
    if (!create || !writable || result.status === 401 || result.status === 403) {
      setCreateOptions(undefined);
    } else if (data) {
      setCreateOptions(canCreate ? {
        ...data.options,
        cluster: data.options.cluster && data.clusterState === "available",
        namespaced: data.options.namespaced && (data.issuerState === "available" || !namespace && data.issuerState === "denied"),
      } : undefined);
    }
  }, [canCreate, create, data, namespace, result.status, writable]);
  const table = useRows<PKIIssuerSummary>({
    queryPrefix: "issuers", sharePage: true,
    name: "Issuers",
    rows: data?.items || [],
    share: true,
    searchLabel: "Search issuers",
    placeholder: "Search issuers or namespaces",
    initialOrder: "name:asc",
    facets: [
      { key: "issuerKind", label: "Issuer scope", all: "All scopes", value: (row) => row.kind },
      { key: "issuerProvider", label: "Provider filter", all: "All providers", value: (row) => row.provider,
        display: (provider) => providerLabels[provider as PKIIssuerConfig["provider"]] || provider },
    ],
    columns: [
      { key: "name", label: "Issuer", value: (v) => v.name,
        render: (v) => <><a href={issuerLink(v.name, v.namespace)}>{v.name}</a><small>{v.kind} · {v.namespace || "All namespaces"}</small></> },
      { key: "issuerStatus", label: "Status", value: (v) => labels[v.state] || "Unknown",
        render: (v) => <Status value={labels[v.state] || "Unknown"} /> },
      { key: "provider", label: "Provider", value: (v) => providerLabels[v.provider] },
      { key: "account", label: "ACME account", value: registration },
      { key: "transition", label: "Last transition", value: (v) => v.transition,
        sort: (v) => v.transition ? Date.parse(v.transition) : undefined,
        render: (v) => v.transition ? <time dateTime={v.transition}>{date(v.transition)}</time> : "—" },
      { key: "dependencies", label: "Visible certificates", value: (v) => v.dependants, render: (v) => v.dependants ?? "Unknown" },
      { key: "owner", label: "Managed by", value: (v) => v.owner,render:v=><>{v.owner}<small>{v.protection?"Protected":v.owner!=="Direct"?"Source review":"Admission checked at review"}</small></> },
    ],
    extra: (v) => [v.namespace, v.kind,v.protection?"Protected":""],
  });
  if (create && writable && createOptions) {
    return (
      <IssuerWizard
        key="create"
        action="create"
        namespace={namespace}
        options={createOptions}
        blocked={!canCreate}
        directoryError={result.error}
        accepted={accepted}
      />
    );
  }
  return (
    <>
      {canCreate && <PageActions><button className="primary" onClick={() => location.hash = issuerDirectory("create")}>
        <Plus size={16} aria-hidden /> Create issuer
      </button></PageActions>}
      {notice && <p role="status">{notice}</p>}
      <section className="panel pki-issuer-directory" aria-busy={result.busy}>
        {result.error && <p className="pki-issuer-notice" role="alert">{result.error}</p>}
        {!data && result.busy && <p className="empty" role="status">Loading issuers…</p>}
        {create && data && !canCreate && <p className="pki-issuer-notice" role="alert">Issuer creation is unavailable in this scope.</p>}
        {data?.issuerMessage && <p className="pki-issuer-notice">Namespaced Issuers. {data.issuerMessage}{!namespace && " Select a namespace to check its access."}</p>}
        {data?.clusterMessage && <p className="pki-issuer-notice">ClusterIssuers. {data.clusterMessage}</p>}
        {data && data.dependencyState !== "available" && <p className="pki-issuer-notice">Certificate dependency coverage is incomplete.</p>}
        {data && <RowTable view={table} rowKey={(row) => row.kind + "/" + (row.namespace || "") + "/" + row.name} empty="No issuers in this scope." />}
      </section>
    </>
  );
}

function IssuerDetails({ namespace, revision, writable, name, ns, action, notice, accepted }: Props & {
  ns: string;
  name: string;
  action: string;
  notice: string;
  accepted: (result: PKIIssuerChangeResult) => void;
}) {
  const [tick, setTick] = useState(0);
  const [credential, setCredential] = useState(false);
  const [editor, setEditor] = useState<{ action: ExistingAction; initial: PKIIssuerDetail }>();
  const lastAction = useRef<ExistingAction | undefined>(undefined);
  const scoped = useData<PKIIssuerDetail>(issuerAPI(ns) + "issuers/" + encodeURIComponent(name), revision + tick);
  const detail = scoped.data;
  const issuer = detail?.issuer;
  const canManage = writable && (ns ? detail?.options.namespaced : detail?.options.cluster);
  const observing = issuer && ["pending", "unknown", "notReady"].includes(issuer.state) && !action;
  useEffect(() => {
    if (!observing || tick >= 15) return;
    const timer = window.setTimeout(() => {
      if (!document.hidden) setTick((previous) => previous + 1);
    }, 4000);
    function visible() {
      if (!document.hidden) setTick((previous) => previous + 1);
    }
    document.addEventListener("visibilitychange", visible);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", visible);
    };
  }, [observing, tick]);

  const editAction = action === "edit" || action === "clone" || action === "retire" ? action : undefined;
  const canOpen = !!detail?.identity?.uid && !!detail.identity.resourceVersion && canManage && !scoped.busy;
  const protectedDirect=!!issuer?.protection&&issuer.owner==="Direct";
  const canClone=canOpen&&!!detail?.editable;
  const canEdit=canClone&&!protectedDirect;
  const canRetire = canOpen && !protectedDirect && detail?.dependencyState === "available" && !detail.dependentCertificates.length;
  useEffect(() => {
    const previousAction = lastAction.current;
    lastAction.current = editAction;
    if (!editAction) {
      if (previousAction && editor) {
        setEditor(undefined);
        setTick((previous) => previous + 1);
      }
    } else if (editor?.action !== editAction && detail && (editAction === "retire" ? canRetire : editAction==="clone"?canClone:canEdit)) {
      setEditor({ action: editAction, initial: detail });
    }
  }, [editAction, editor, detail, canRetire, canEdit,canClone]);

  function openEditor(next: ExistingAction) {
    if (detail && (next === "retire" ? canRetire : next==="clone"?canClone:canEdit)) {
      setEditor({ action: next, initial: detail });
    }
  }

  if (editor && editor.action === editAction) {
    return <IssuerWizard key={editor.action} action={editor.action} initial={editor.initial} namespace={namespace}
      options={detail?.options ?? editor.initial.options} blocked={!canManage||protectedDirect&&editor.action!=="clone"} accepted={accepted} />;
  }
  return (
    <div className="pki-issuer-view">
      <a className="pki-issuer-back" href={issuerDirectory()}><ArrowLeft size={15} aria-hidden /> Back to issuers</a>
      {notice && <p role="status">{notice}</p>}
      {!detail && <section className="panel pki-issuer-panel"><p role={scoped.error ? "alert" : "status"}>{scoped.error || "Loading issuer…"}</p></section>}
      {detail && issuer && (
        <>
          <div className="pki-issuer-title">
            <div><h2>{issuer.name}</h2><p>{issuer.kind} · {issuer.namespace || "All namespaces"}</p></div>
            <div className="pki-issuer-actions">
              <button onClick={() => setTick((old) => old + 1)} disabled={scoped.busy}>
                <RefreshCw size={15} aria-hidden /> Refresh
              </button>
              {canEdit && <a className="button-link" href={issuerLink(name, ns, "edit")} onClick={() => openEditor("edit")}>
                {issuer.owner === "Direct" ? "Edit issuer" : "Review source change"}
              </a>}
              {canClone && <a className="button-link" href={issuerLink(name, ns, "clone")} onClick={() => openEditor("clone")}>Create replacement</a>}
              {canRetire && <a className="button-link" href={issuerLink(name, ns, "retire")} onClick={() => openEditor("retire")}>Retire issuer</a>}
            </div>
          </div>
          {issuer.protection&&<aside className="certificate-notice"><strong>Protected issuer</strong><p>{issuer.protection} Direct changes and retirement are blocked. {issuer.owner!=="Direct"?"Review changes through its owner.":canClone?"Create a replacement to test a different configuration.":""}</p></aside>}
          {action && !(editAction === "retire" ? canRetire : editAction==="clone"?canClone:canEdit) && <p role="alert">That action is unavailable for this issuer. Review its permissions, dependencies and provider.</p>}
          <div className="pki-issuer-columns">
            <div className="pki-issuer-view">
              <section className="panel pki-issuer-panel">
                <h3>Readiness</h3>
                <Pair name="Status"><Status value={labels[issuer.state] || "Unknown"} /></Pair>
                {issuer.reason && <Pair name="Condition">{issuer.reason}</Pair>}
                <Pair name="Last transition">{date(issuer.transition)}</Pair>
                {issuer.observedAt&&<Pair name="Observed">{date(issuer.observedAt)}</Pair>}
                {issuer.provider==="acme"&&<><Pair name="ACME account">{registration(issuer)}</Pair>
                <Pair name="Evidence">{issuer.registrationEvidence||"Registration evidence unavailable."}</Pair>
                <p>Account registration alone cannot confirm solver credentials, DNS propagation or the next renewal.</p></>}
                <Pair name="Direct changes">{issuer.protection?"Protected":issuer.owner!=="Direct"?"Review through source":!canManage?"Read only":"Subject to admission at review"}</Pair>
                {["pending", "unknown"].includes(issuer.state) && <p role="status">Waiting for cert-manager to reconcile this issuer.</p>}
                {issuer.state === "notReady" && <p>Check credential availability below, then inspect cert-manager events and logs in Diagnostics.</p>}
                {writable && issuer.state === "ready" && <a href={testRequestLink(issuer, namespace)}>Request test certificate</a>}
              </section>
              <section className="panel pki-issuer-panel">
                <h3>Signing configuration</h3>
                <IssuerSettingsPreview config={detail.config} />
                {!detail.editable && canManage && <p>This provider or solver configuration requires its own editing workflow.</p>}
              </section>
            </div>
            <div className="pki-issuer-view">
              <section className="panel pki-issuer-panel">
                <h3>Credentials</h3>
                <Pair name="Secret namespace">{detail.options.credentialNamespace || "Cluster resource namespace is unconfigured"}</Pair>
                {!detail.credentials.length && <p>No credential Secret references.</p>}
                {detail.credentials.map((ref, i) => (
                  <div className="pki-issuer-reference" key={ref.purpose + "/" + ref.name + "/" + i}>
                    <h4>{ref.purpose}</h4>
                    <Pair name="Secret">{ref.name}</Pair>
                    <Pair name="Keys"><NameList items={ref.keys} label="keys" /></Pair>
                    <Pair name="Availability">{labels[ref.state]}</Pair>
                    {ref.notAfter && <Pair name="CA expires">{date(ref.notAfter)}</Pair>}
                  </div>
                ))}
                {canManage && detail.options.credentials && detail.options.credentialNamespace &&
                  <button onClick={() => setCredential(true)}>Manage credentials</button>}
                {issuer.owner !== "Direct" && <p>Manage source-owned credentials using the repository’s encrypted or external Secret workflow.</p>}
              </section>
              <section className="panel pki-issuer-panel">
                <h3>Dependent certificates</h3>
                {detail.dependencyState !== "available" && <p>Coverage is incomplete. Retirement requires visibility into all dependants.</p>}
                {detail.dependencyState === "available" && !detail.dependentCertificates.length && <p>No Certificate references found.</p>}
                {!!detail.dependentCertificates.length && (
                  <ul className="pki-issuer-list">
                    {detail.dependentCertificates.map((item) => (
                      <li key={item.namespace + "/" + item.name}>
                        <a href={leafLink(item.namespace || "", item.name)}>{item.name}</a>
                        <small>{item.namespace}</small>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
              <section className="panel pki-issuer-panel">
                <h3>Management source</h3>
                <Pair name="Managed by">{issuer.owner}</Pair>
                {detail.source && <p>{detail.source}</p>}
                {detail.sourceRevision && <Pair name="Applied revision">{detail.sourceRevision}</Pair>}
                {detail.sourceUrl && <a className="pki-issuer-back" href={detail.sourceUrl} target="_blank" rel="noopener noreferrer">
                  Open source repository <ExternalLink size={14} aria-hidden />
                </a>}
              </section>
            </div>
          </div>
        </>
      )}
      {detail && canManage && credential && (
        <IssuerCredentialDrawer scope={ns} namespace={detail.options.credentialNamespace || ""}
          close={() => setCredential(false)}
          accepted={() => {
            setCredential(false);
            setTick((previous) => previous + 1);
          }} />
      )}
    </div>
  );
}

function IssuerWizard({ action, initial, namespace, options, blocked = false, directoryError, accepted }: {
  action: Action;
  initial?: PKIIssuerDetail;
  namespace: string;
  options: PKIIssuerOptions;
  blocked?: boolean;
  directoryError?: string;
  accepted: (r: PKIIssuerChangeResult) => void;
}) {
  const creating = action === "create" || action === "clone";
  const original = initial?.issuer;
  const [ns, setNamespace] = useState(original?.namespace || namespace);
  const [name, setName] = useState(creating ? "" : original?.name || "");
  const [kind, setKind] = useState<Kind>(original?.kind || (options.namespaced ? "Issuer" : "ClusterIssuer"));
  const [config, setConfig] = useState<PKIIssuerConfig>(() => {
    if (!initial) return initialIssuerConfig("acme");
    return action === "clone" ? duplicateIssuerConfig(initial.config) : initial.config;
  });
  const [step, setStep] = useState(action === "retire" ? 1 : 0);
  const [typed, setTyped] = useState("");
  const [error, setError] = useState("");
  const [credential, setCredential] = useState(false);
  const [credentialNotice, setCredentialNotice] = useState("");
  const [review, setReview] = useState<PKIIssuerChangeResult & { intent: PKIIssuerChange }>();
  const expired = useReviewExpired(review?.expires);
  const { busy, submit } = useIssuerPost();
  const submitting = busy && step === 2;
  const input = useRef<HTMLInputElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const scope = kind === "Issuer" ? ns : "";
  const secretNamespace = kind === "Issuer" ? ns : options.clusterCredentialNamespace;
  const editable = !blocked && (!scope || validNamespace(scope)) && (kind === "Issuer" ? !!scope && options.namespaced : options.cluster);
  const back = original ? issuerLink(original.name, original.namespace) : issuerDirectory();
  const activeStep = action === "retire" ? (step === 1 ? "Retirement impact" : "Review issuer") :
    ["Issuer details", "Signing configuration", "Review issuer"][step];
  useEffect(() => {
    if (step === 2 && review?.state === "review") input.current?.focus();
    else heading.current?.focus();
  }, [step, review?.state]);

  useEffect(() => {
    if (blocked && review && !busy) {
      setReview(undefined);
      setTyped("");
      setStep(1);
    }
  }, [blocked, busy, review]);

  async function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!editable || busy) return;
    if (step === 0) {
      setStep(1);
      return;
    }
    if (step === 2 && (review?.state !== "review" || typed !== name || !review.token || reviewExpired(review.expires))) return;
    const intent: PKIIssuerChange = review?.token && review.expires ? {
      ...review.intent, confirm: { name: typed, token: review.token, expires: review.expires },
    } : {
      action, name,
      ...(action !== "retire" && { config: {
        ...config,
        settings: Object.fromEntries(Object.entries(config.settings).filter(([, v]) => v.trim()).map(([key, v]) => [key, v.trim()])),
        ...(config.solvers && { solvers: config.solvers.map((solver) => ({
          ...solver,
          settings: Object.fromEntries(Object.entries(solver.settings).filter(([, v]) => v.trim()).map(([key, v]) => [key, v.trim()])),
        })) }),
      } }),
      ...((action === "edit" || action === "retire") && initial && { identity: initial.identity }),
      ...(action === "clone" && original && initial && {
        sourceName: original.name,
        sourceKind: original.kind,
        sourceNamespace: original.namespace,
        sourceIdentity: initial.identity,
      }),
    };
    setError("");
    try {
      const result = await submit<PKIIssuerChangeResult>(issuerAPI(scope) + "issuers", intent);
      if (!result) return;
      if (result.state === "accepted") {
        accepted(result);
      } else {
        setReview({ ...result, intent });
        setStep(2);
      }
    } catch (cause) {
      if (review) {
        setReview(undefined);
        setTyped("");
        setStep(1);
      }
      setError(review && cause instanceof ExchangeUnavailable
        ? "The issuer change may have completed. Check the issuer directory before retrying."
        : cause instanceof Error ? cause.message : "The issuer operation could not be completed.");
    }
  }

  return (
    <div className="pki-issuer-view">
      {!submitting && <a className="pki-issuer-back" href={back}><ArrowLeft size={15} aria-hidden /> {original ? "Back to issuer" : "Back to issuers"}</a>}
      <div className="pki-issuer-title">
        <div>
          <h2>{actionTitles[action]}</h2>
          {creating && <p>{action === "clone" ? "Prepare a parallel signing authority before migrating certificates." : "Configure a signing authority and verify its readiness."}</p>}
        </div>
      </div>
      <ol className="pki-issuer-steps" aria-label="Issuer workflow">
        {(action === "retire" ? ["Retirement impact", "Review issuer"] : ["Issuer details", "Signing configuration", "Review issuer"]).map((label) => (
          <li key={label} aria-current={label === activeStep ? "step" : undefined}>{label}</li>
        ))}
      </ol>
      <div className="pki-issuer-columns">
        <form className="panel pki-issuer-panel" onSubmit={send} aria-busy={busy}>
          <h3 ref={heading} tabIndex={-1}>{activeStep}</h3>
          {step === 0 && (
            <>
              <label className="field">
                Scope
                <select aria-label="Scope" value={kind} disabled={!creating} onChange={(e) => setKind(e.target.value as Kind)}>
                  <option value="Issuer" disabled={!options.namespaced}>Issuer · One namespace</option>
                  <option value="ClusterIssuer" disabled={!options.cluster}>ClusterIssuer · All namespaces</option>
                </select>
              </label>
              {kind === "Issuer" && <NamespaceField value={ns} disabled={!creating} onChange={setNamespace} />}
              <label className="field">
                Issuer name
                <input required maxLength={253} spellCheck={false} autoComplete="off" value={name} disabled={!creating}
                  onChange={(e) => setName(e.target.value)}
                  pattern={"[a-z0-9]([a-z0-9.\\-]*[a-z0-9])?"} />
              </label>
              <IssuerProviderSelect value={config.provider} disabled={!creating} onChange={(provider) => setConfig(initialIssuerConfig(provider))} />
            </>
          )}
          {step === 1 && action === "retire" && (
            <>
              <Pair name="Issuer">{name}</Pair>
              <Pair name="Certificate dependants">{initial?.dependentCertificates.length || 0}</Pair>
              <p>The review checks both Certificate references and active CertificateRequests. Credential Secrets are retained.</p>
            </>
          )}
          {step === 1 && action !== "retire" && (
            <fieldset className="certificate-fieldset" disabled={busy || blocked}>
              <IssuerProviderFields config={config} setConfig={setConfig} lockedSolvers={action === "edit" ? initial?.config.solvers?.length || 0 : 0}
                editing={action === "edit"} />
              {options.credentials && !!scope && (
                <div className="pki-issuer-actions">
                  <button type="button" onClick={() => setCredential(true)}>Manage credentials</button>
                </div>
              )}
              {options.credentials && !scope && secretNamespace && (
                <div className="pki-issuer-actions">
                  <button type="button" onClick={() => setCredential(true)}>Manage credentials</button>
                </div>
              )}
              {credentialNotice && <p role="status">{credentialNotice}</p>}
            </fieldset>
          )}
          {step === 2 && review && (
            <>
              <Pair name="Issuer">{review.issuer.name}</Pair>
              <Pair name="Scope">{review.issuer.kind} · {review.issuer.namespace || "All namespaces"}</Pair>
              {review.config && <IssuerSettingsPreview config={review.config} />}
              {!!review.warnings.length && <ul className="pki-issuer-warnings">{review.warnings.map((warning) => <li key={warning}>{warning}</li>)}</ul>}
              {review.state === "handoff" ? (
                <section className="pki-issuer-handoff">
                  <h4>Complete in the source repository</h4>
                  {review.source && <p>{review.source}</p>}
                  {review.sourceRevision && <Pair name="Applied revision">{review.sourceRevision}</Pair>}
                  {review.sourceUrl ? (
                    <a className="pki-issuer-back" href={review.sourceUrl} target="_blank" rel="noopener noreferrer">
                      Open source repository <ExternalLink size={14} aria-hidden />
                    </a>
                  ) : <p>Confirm the owning repository, branch and file with the configuration owner before opening a change.</p>}
                  {review.sourcePatch && <details className="pki-issuer-advanced" open>
                    <summary>Proposed changes to the live configuration</summary>
                    <p>Verify these paths against the source before applying them in Git. Overlays can place these settings in a different file or structure.</p>
                    <pre className="pki-issuer-patch">{review.sourcePatch}</pre>
                  </details>}
                  {initial && action === "edit" && <details className="pki-issuer-advanced">
                    <summary>Current live settings</summary>
                    <IssuerSettingsPreview config={initial.config} />
                  </details>}
                </section>
              ) : (
                <label className="field">
                  Confirm issuer name
                  <input ref={input} autoComplete="off" spellCheck={false} disabled={busy || expired} value={typed} onChange={(e) => setTyped(e.target.value)} />
                </label>
              )}
            </>
          )}
          {blocked && <p role="alert">{directoryError || "Issuer administration access could not be confirmed."} Refresh to check again.</p>}
          {review?.state === "review" && expired && !busy && <p role="alert">This review expired. Go back and review the issuer again.</p>}
          {submitting && <p role="status">Submitting the issuer change. Wait for the result before leaving.</p>}
          {error && <p role="alert" className="pki-issuer-error">{error}</p>}
          <div className="pki-issuer-actions pki-issuer-footer">
            {!submitting && <a className="button-link" href={back}>Cancel</a>}
            {step > 0 && (action !== "retire" || step === 2) && <button type="button" disabled={busy} onClick={() => {
              setStep(step - 1);
              setTyped("");
              setReview(undefined);
              setError("");
            }}>Back</button>}
            {review?.state !== "handoff" && <button type="submit" className={action === "retire" && step === 2 ? "danger" : "primary"}
              disabled={busy || !editable || step === 2 && (expired || typed !== name)}>
              {busy ? "Checking…" : step === 0 ? "Continue" : step === 1 ? "Review issuer" : issuerActions[action]}
            </button>}
          </div>
        </form>
        <aside className="pki-issuer-view">
          <section className="panel pki-issuer-panel">
            <h3>Signing scope</h3>
            <Pair name="Resource">{kind}</Pair>
            <Pair name="Available to">{kind === "ClusterIssuer" ? "All namespaces" : ns || "Choose a namespace"}</Pair>
            <Pair name="Secret namespace">{secretNamespace || (kind === "ClusterIssuer" ? "Controller cluster resource namespace" : "Choose a namespace")}</Pair>
            <Pair name="Provider">{providerLabels[config.provider]}</Pair>
          </section>
          {action === "clone" && <section className="panel pki-issuer-panel">
            <h3>Migration order</h3>
            <ol className="pki-issuer-list">
              <li>Establish overlapping trust.</li>
              <li>Request a disposable certificate and verify the chain.</li>
              <li>Migrate leaf certificates and check consumer endpoints.</li>
              <li>Retire the earlier issuer after references clear.</li>
            </ol>
          </section>}
          {action === "create" && config.provider === "acme" && <section className="panel pki-issuer-panel">
            <h3>Before you apply</h3>
            <p>Use a staging directory to verify DNS or HTTP access. Restrict DNS credentials to the required hosted zones.</p>
          </section>}
        </aside>
      </div>
      {credential && <IssuerCredentialDrawer scope={scope} namespace={secretNamespace || scope}
        close={() => setCredential(false)}
        accepted={(secret) => {
          setCredential(false);
          setCredentialNotice(secret + " is ready to select by name.");
        }} />}
    </div>
  );
}

function IssuerCredentialDrawer({ scope, namespace, close, accepted }: {
  scope: string;
  namespace: string;
  close: () => void;
  accepted: (name: string) => void;
}) {
  const [type, setType] = useState<PKIIssuerCredentialChange["type"]>("opaque");
  const [action, setAction] = useState<PKIIssuerCredentialChange["action"]>("create");
  const [count, setCount] = useState(1);
  const [typed, setTyped] = useState("");
  const [error, setError] = useState("");
  const [review, setReview] = useState<{ result: PKIIssuerCredentialResult; intent: PKIIssuerCredentialChange }>();
  const { busy, submit } = useIssuerPost();
  const confirmation = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (review) confirmation.current?.focus();
  }, [review]);

  async function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const raw = new FormData(event.currentTarget);
    let intent: PKIIssuerCredentialChange;
    if (review) {
      if (typed !== review.result.name || !review.result.token || !review.result.expires) return;
      intent = { ...review.intent, confirm: { name: typed, token: review.result.token, expires: review.result.expires } };
    } else {
      const keys = type === "tls" ? ["tls.crt", "tls.key"] : Array.from({ length: count }, (_, i) => String(raw.get("key-" + i) || "").trim());
      if (keys.some((k) => !k) || new Set(keys).size !== keys.length) {
        setError("Enter unique credential key names.");
        return;
      }
      intent = {
        action, type,
        name: String(raw.get("name") || "").trim(),
        values: Object.fromEntries(keys.map((k, i) => [k, String(raw.get("value-" + i) || "")])),
      };
      event.currentTarget.reset();
    }
    setError("");
    try {
      const result = await submit<PKIIssuerCredentialResult>(issuerAPI(scope) + "issuer-credentials", intent);
      if (!result) return;
      if (result.state === "accepted") {
        setReview(undefined);
        accepted(result.name);
      } else setReview({ result, intent });
    } catch (cause) {
      setTyped("");
      setReview(undefined);
      setError(cause instanceof Error ? cause.message : "The credential operation could not be completed.");
    }
  }

  return (
    <Drawer title="Manage issuer credentials" onClose={close} footer={
      <>
        <button type="button" onClick={close}>Cancel</button>
        {review && <button type="button" disabled={busy} onClick={() => {
          setReview(undefined);
          setTyped("");
          setError("");
        }}>Back</button>}
        <button type="submit" form="pki-issuer-credential-form" className="primary"
          disabled={busy || !!review && review.result.name !== typed}>
          {busy ? "Checking…" : review ? (action === "rotate" ? "Rotate credential" : "Create credential") : "Review credential"}
        </button>
      </>
    }>
      <form id="pki-issuer-credential-form" onSubmit={send} aria-busy={busy} autoComplete="off">
        <Pair name="Secret namespace">{namespace || "Controller cluster resource namespace"}</Pair>
        {review ? (
          <>
            <Pair name="Secret">{review.result.name}</Pair>
            <Pair name="Keys">{review.result.keys.join(", ")}</Pair>
            <p>Values are write-only. Select the Secret by name in the issuer’s signing configuration.</p>
            <label className="field">
              Confirm Secret name
              <input ref={confirmation} value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" />
            </label>
          </>
        ) : (
          <>
            <p>Enter new values. For a Git-managed credential, use your encrypted Secret or external Secret workflow.</p>
            <label className="field">
              Credential action
              <select value={action} onChange={(e) => {
                const choice = e.target.value as PKIIssuerCredentialChange["action"];
                setAction(choice);
                if (choice === "rotate") setType("opaque");
              }}>
                <option value="create">Create Secret</option>
                <option value="rotate">Rotate a {applicationName()} provider credential</option>
              </select>
            </label>
            <label className="field">
              Secret name
              <input name="name" placeholder="clusterdesk-pki-" pattern={"clusterdesk-pki-[a-z0-9][a-z0-9.\\-]*"} maxLength={253} required autoComplete="off" />
            </label>
            <label className="field">
              Secret type
              <select value={type} onChange={(e) => setType(e.target.value as PKIIssuerCredentialChange["type"])}>
                <option value="opaque">Provider credential</option>
                <option value="tls" disabled={action === "rotate"}>TLS key pair</option>
              </select>
            </label>
            {action === "rotate" && <p>Supply replacement values for every existing key. For a signing CA change, create a separate TLS Secret and parallel issuer.</p>}
            {type === "tls" ? ["tls.crt", "tls.key"].map((key, i) => (
              <label className="field" key={key}>
                {key} PEM
                <textarea name={"value-" + i} rows={4} required spellCheck={false} autoComplete="off" />
              </label>
            )) : Array.from({ length: count }, (_, i) => (
              <fieldset className="pki-issuer-solver" key={i}>
                <legend>Secret entry {i + 1}</legend>
                <label className="field">
                  Key name
                  <input name={"key-" + i} required maxLength={253} autoComplete="off" />
                </label>
                <label className="field">
                  Value
                  <input name={"value-" + i} type="password" required autoComplete="new-password" maxLength={65536} />
                </label>
              </fieldset>
            ))}
            {type === "opaque" && count < 16 && <button type="button" onClick={() => setCount(count + 1)}>
              <Plus size={15} aria-hidden /> Add key
            </button>}
            {type === "opaque" && count > 1 && <button type="button" onClick={() => setCount(count - 1)}>Remove last key</button>}
          </>
        )}
        {error && <p className="pki-issuer-error" role="alert">{error}</p>}
      </form>
    </Drawer>
  );
}
