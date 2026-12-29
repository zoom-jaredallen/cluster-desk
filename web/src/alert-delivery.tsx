import { useEffect, useRef, useState } from "react";
import type { AlertDelivery, DeliveryAlert, Incident, AlertRulePreview, SilenceResult } from "./api/generated";
import { IncidentInbox } from "./incident-inbox";
import { useData } from "./use-data";
import { ExchangeUnavailable, requestJSON } from "./json-request";
import { diagnosticDetailLink } from "./diagnostics-navigation";
import { traceLink } from "./operation-links";
import { Drawer, Pair } from "./components";
import "./alert-delivery.css";

const root = "/api/v1/operations/alerts/";
const post = <T,>(path: string, body: unknown, signal: AbortSignal) =>
  requestJSON<T>(root + path, {
    method: "POST", body, signal, timeoutMs: 14000,
    failure: (status, message) => status >= 500
      ? new ExchangeUnavailable(message || "Could not confirm the provider response.")
      : Error(message || "Request rejected."),
  });

function useRequest() {
  const controller = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => () => controller.current?.abort(), []);
  async function run(action: (signal: AbortSignal) => Promise<void>) {
    if (controller.current) return;
    const current = new AbortController();
    controller.current = current;
    setBusy(true);
    setError("");
    try { await action(current.signal); }
    catch (e) { if (!current.signal.aborted) setError((e as Error).message); }
    finally {
      controller.current = null;
      if (!current.signal.aborted) setBusy(false);
    }
  }
  return { run, busy, error };
}

function Silence({ alert, close, done }: { alert: DeliveryAlert; close: () => void; done: (result: SilenceResult) => void }) {
  const [minutes, duration] = useState(5);
  const [reason, choose] = useState("maintenance");
  const [review, show] = useState<SilenceResult>();
  const [confirm, type] = useState("");
  const { run, busy, error } = useRequest();
  const [expired, expire] = useState(false);
  const [rejected, reject] = useState(false);
  const deadline = review ? Date.parse(review.expiresAt) : 0;
  useEffect(() => {
    if (!deadline) return;
    const timer = window.setTimeout(() => expire(true), Math.max(0, deadline - Date.now()));
    return () => window.clearTimeout(timer);
  }, [deadline]);
  const checking = review?.state === "uncertain";
  const unsent = review?.state === "not-submitted";
  const finished = expired || rejected || unsent;
  const submitting = busy && !!review;
  const submit = () => run(async signal => {
    if (!review) {
      show(await post<SilenceResult>("silences/review", { fingerprint: alert.fingerprint, reason, minutes }, signal));
      return;
    }
    if (finished || confirm !== review.rule) return;
    if (!deadline || Date.now() >= deadline) {
      expire(true);
      return;
    }
    let result: SilenceResult;
    try {
      result = await post<SilenceResult>(checking ? "silences/receipt" : "silences/apply", { reviewId: review.reviewId, confirm }, signal);
    } catch (e) {
      if (!(e instanceof ExchangeUnavailable)) {
        reject(true);
        throw e;
      }
      show({ ...review, state: "uncertain" });
      return;
    }
    if (result.state === "accepted") done(result);
    else show(result);
  });
  return <Drawer title="Silence pod alert" dismissible={!submitting} onClose={close} footer={<>
    <button onClick={close} disabled={submitting}>{finished ? "Close" : "Cancel"}</button>
    {!finished && <button className="primary" disabled={busy || (!!review && confirm !== review.rule)} onClick={submit}>
      {busy ? "Checking…" : !review ? "Review silence" : checking ? "Check receipt" : "Confirm silence"}
    </button>}
  </>}>
    <div className="alert-controls">
      <Pair name="Rule">{review?.rule ?? alert.rule}</Pair>
      <Pair name="Pod">{review?.namespace ?? alert.namespace}/{review?.pod ?? alert.pod}</Pair>
      <Pair name="UID">{review?.uid ?? alert.uid}</Pair>
      <p>Alertmanager pauses notifications for this exact set of labels. The alert stays visible.</p>
      {review ? <>
        <p>{reason} · Ends {new Date(review.endsAt).toLocaleString()}</p>
        <p>Review expires at {new Date(review.expiresAt).toLocaleTimeString()}.</p>
        {unsent ? <p role="status">Silence not submitted. Close and start a fresh review to try again.</p>
          : expired && !busy && !rejected ? <p role="alert">Review expired. Check Alertmanager before starting another review.</p>
          : checking && !busy && <p role="alert">{rejected ? "Check Alertmanager before starting another review." : "No receipt yet. Check the existing request before making a new one."}</p>}
        {!finished && <label>Type {review.rule} to confirm<input autoComplete="off" disabled={busy || checking} value={confirm} onChange={e => type(e.target.value)} /></label>}
      </> : <>
        <label>Duration<select disabled={busy} value={minutes} onChange={e => duration(Number(e.target.value))}>
          {[5,15,60].map(m => <option key={m} value={m}>{m} minutes</option>)}
        </select></label>
        <label>Reason<select disabled={busy} value={reason} onChange={e => choose(e.target.value)}>
          {["maintenance","investigating","scheduled restart"].map(r => <option key={r}>{r}</option>)}
        </select></label>
      </>}
      {error && <p role="alert">{error}</p>}
    </div>
  </Drawer>;
}

function Rule({ namespace }: { namespace: string }) {
  const [threshold, count] = useState(3);
  const [minutes, duration] = useState(5);
  const [draft, preview] = useState<AlertRulePreview>();
  const { run, busy, error } = useRequest();
  return <details className="alert-rule">
    <summary>Export a pod restart rule</summary>
    {namespace ? <>
      <p>Check the largest restart increase for one container over ten minutes in {namespace}. Install the draft through your monitoring repository.</p>
      <div className="alert-controls">
        <label>Restarts<select disabled={busy} value={threshold} onChange={e => { count(Number(e.target.value)); preview(undefined); }}>
          {[1,3,5].map(x => <option key={x}>{x}</option>)}
        </select></label>
        <label>For (minutes)<select disabled={busy} value={minutes} onChange={e => { duration(Number(e.target.value)); preview(undefined); }}>
          {[1,5,15].map(x => <option key={x}>{x}</option>)}
        </select></label>
        <button disabled={busy} onClick={() => run(async signal => {
          preview(await post<AlertRulePreview>("rules/preview", {namespace, threshold, minutes}, signal));
        })}>Preview rule</button>
      </div>
      {draft && <>
        <p role="status">Restart metric · {draft.metricState}. Verify scraping and receiver routing before use.</p>
        <pre>{draft.manifest}</pre>
        <a download="desk-pod-restarts.yaml" href={"data:text/yaml;charset=utf-8," + encodeURIComponent(draft.manifest)}>Download rule</a>
      </>}
      {error && <p role="alert">{error}</p>}
    </> : <p>Choose a namespace to prepare a scoped rule.</p>}
  </details>;
}

export default function Alerts({ namespace, revision }: { namespace: string; revision: number }) {
  const [tick, refresh] = useState(0);
  const [selected, select] = useState<DeliveryAlert>();
  const [message, notice] = useState("");
  const [accepted, remember] = useState(new Map<string, number>());
  const response = useData<AlertDelivery>(root + "delivery", revision + tick, namespace, 9000);
  const data = response.error ? undefined : response.data;
  const rows = (data?.items ?? []).filter(a => !namespace || a.namespace === namespace);
  const state = response.error ? "unavailable" : data?.state ?? "checking";
  const provider: Incident[] = rows.map(a => ({
    fingerprint: "am-" + a.fingerprint, source: "Alertmanager", rule: a.rule,
    severity: a.severity === "critical" || a.severity === "info" ? a.severity : "warning",
    state: a.silenced ? "silenced" : "active", firstObservedAt: a.startsAt,
    lastObservedAt: response.sampled?.toISOString() ?? a.startsAt,
    affected: { cluster: "local", group: "", version: "v1", kind: "Pod", name: a.pod, namespace: a.namespace, uid: a.uid, resourceVersion: "" },
    reason: a.rule, nextAction: "Check pod diagnostics",
    recoveryLink: diagnosticDetailLink("", { view: "pods", scope: a.namespace, pod: a.pod, uid: a.uid }),
  }));
  const delivery = <section className="panel alert-delivery" aria-label="Notification delivery">
    <div className="alert-delivery-header">
      <strong>Alertmanager · {state}</strong>
      {state !== "disabled" && state !== "restricted" &&
        <button disabled={response.busy} onClick={() => refresh(x => x+1)}>Refresh delivery</button>}
    </div>
    {state === "available" && <p>Pod alerts with a UID. Receiver assignments do not confirm delivery.</p>}
    {state === "unavailable" && <p role="alert">Provider status is unknown. Check the monitoring connection.</p>}
    {data?.truncated && <p>Showing the first 100 matching pod alerts.</p>}
    {rows.map(a => <div className="alert-delivery-row" key={a.fingerprint}>
      <span>{a.rule} · {a.namespace}/{a.pod}</span>
      <span>{a.receiver || "Receiver unknown"}</span>
      {a.silenced ? <span>Silenced</span> : (accepted.get(a.fingerprint) ?? 0) > Date.now() ? (
        <span>Accepted · awaiting provider update</span>
      ) : a.canSilence && <button onClick={() => {notice("");select(a);}}>Silence</button>}
    </div>)}
    {message && <p role="status">{message}</p>}
    {state !== "restricted" && state !== "checking" && <Rule namespace={namespace} />}
    {selected && <Silence alert={selected} close={() => select(undefined)} done={result => {
      const pending = new Map([...accepted].filter(([, end]) => end > Date.now()));
      pending.set(selected.fingerprint, Date.parse(result.endsAt));
      remember(pending);
      select(undefined); notice("Alertmanager accepted the silence. Refresh to check propagation."); refresh(x => x+1);
    }} />}
  </section>;
  return <IncidentInbox namespace={namespace} revision={revision} provider={provider} providerState={state} delivery={delivery} traceLink={traceLink} refreshDelivery={() => refresh(x => x + 1)}/>;
}
