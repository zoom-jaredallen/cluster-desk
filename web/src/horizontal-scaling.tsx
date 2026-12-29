import { useState } from "react";
import { RefreshCw } from "lucide-react";
import type { HorizontalChange, HorizontalPolicy, HorizontalReport, ModuleItem } from "./api/generated";
import { Drawer, Pair } from "./components";
import { capacityLink } from "./operation-links";
import { useData } from "./use-data";
import { IconButton } from "./vm-tool-button";
import { submit } from "./workload-api";

export function useScaling(item: ModuleItem, enabled: boolean, inventoryRevision: number) {
  const [revision, setRevision] = useState(0);
  const [last, setLast] = useState<HorizontalReport>();
  const root = "/api/v1/namespaces/" + encodeURIComponent(item.namespace) + "/autoscalers";
  const result = useData<HorizontalReport>(
    enabled ? root + "?" + new URLSearchParams({ deployment: item.name }) : "",
    revision + inventoryRevision, undefined, 30_000,
  );
  const target = result.data?.target;
  const replaced = !!result.data && (target?.kind !== "Deployment" || target.name !== item.name || target.uid !== item.uid);
  return {
    root, last, setLast, busy: result.busy, data: replaced ? undefined : result.data,
    error: replaced ? "Deployment identity changed. Return to Workloads and select it again." : result.error,
    refresh: () => setRevision(value => value + 1),
  };
}
type Scaling = ReturnType<typeof useScaling>;
type Action = "create" | "edit" | "remove";
const labels = { create: "Create autoscaler", edit: "Edit autoscaler", remove: "Remove autoscaler" };
const confirms = { create: "Confirm creation", edit: "Confirm changes", remove: "Confirm removal" };

export function Headroom({ report, maximum }: { report: HorizontalReport; maximum: number }) {
  const estimate = report.estimatedReplicas;
  return (
    <Pair name="Estimated capacity">
      {estimate == null ? "Unverified" : Math.min(estimate, maximum) + " of " + maximum + " replicas fit"}
    </Pair>
  );
}

function Policy({ policy }: { policy: HorizontalPolicy }) {
  return <section className="panel deployment-panel">
    <h2>{policy.identity.name}</h2>
    <Pair name="Current / desired">{policy.currentReplicas} / {policy.desiredReplicas} replicas</Pair>
    <Pair name="Minimum / maximum">{policy.minReplicas} / {policy.maxReplicas} replicas</Pair>
    <Pair name="CPU use / target">
      {policy.currentCPU == null ? "Unknown" : policy.currentCPU + "%"} / {policy.targetCPU == null ? "Unspecified" : policy.targetCPU + "%"}
    </Pair>
    <Pair name="Last scale">{policy.lastScaleTime || "Unreported"}</Pair>
    <Pair name="Metrics">{policy.metrics.join(", ") || "Unreported"}</Pair>
    <h3>Conditions</h3>
    {policy.conditions.length ? policy.conditions.map((text, i) => <p key={i}>{text}</p>) : <p>None reported.</p>}
    <h3>Recent scaling events</h3>
    {policy.events.length ? policy.events.map((text, i) => <p key={i}>{text}</p>) : <p>No observed events.</p>}
    <p className="hint">Older events may have expired.</p>
  </section>;
}

function Settings({ policy }: { policy: Pick<HorizontalChange, "minReplicas" | "maxReplicas" | "targetCPU"> }) {
  return <>{policy.minReplicas}–{policy.maxReplicas} replicas · {policy.targetCPU}% CPU</>;
}

type Editor = { action: Action; report: HorizontalReport; restore?: HorizontalPolicy };
function EditPolicy({ item, editor, root, close, applied }: {
  item: ModuleItem; editor: Editor; root: string; close: () => void;
  applied: (report: HorizontalReport) => void;
}) {
  const { action, report, restore } = editor;
  const policy = report.policies[0], initial = restore ?? policy;
  const [min, setMin] = useState(String(initial?.minReplicas ?? ""));
  const [max, setMax] = useState(String(initial?.maxReplicas ?? ""));
  const [cpu, setCPU] = useState(String(initial?.targetCPU ?? ""));
  const [review, setReview] = useState<{ change: HorizontalChange; result: HorizontalReport }>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [refreshRequired, setRefreshRequired] = useState(false);
  const removal = action === "remove";
  const maximum = review?.change.maxReplicas ?? Number(max);
  async function submitPolicy() {
    if (busy || refreshRequired || (!removal && Number(min) > Number(max))) return;
    const change: HorizontalChange = review?.change ?? {
      action, target: report.target, policy: policy?.identity,
      ...(!removal && { minReplicas: Number(min), maxReplicas: Number(max), targetCPU: Number(cpu) }),
    };
    setBusy(true);
    setError("");
    try {
      const result = await submit<HorizontalReport>(root + (review ? "/apply" : "/review"), change);
      if (result.target.uid !== item.uid || result.target.kind !== "Deployment" || result.target.name !== item.name)
        throw Error("Deployment identity changed. Refresh before continuing.");
      if (review) applied(result);
      else {
        if (!result.reviewToken) throw Error("No review token returned. Refresh the policy and try again.");
        setReview({ change: { ...change, reviewToken: result.reviewToken }, result });
      }
    } catch (e) {
      setError((e as Error).message);
      // A lost response can mean the controller already owns the replicas.
      if (review) setRefreshRequired(true);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer title={review ? "Review autoscaler" : labels[action]} onClose={close} dismissible={!busy}
      footer={<>
        {review && !refreshRequired && <button disabled={busy} onClick={() => setReview(undefined)}>Back</button>}
        <button disabled={busy} onClick={close}>{refreshRequired ? "Refresh policy" : "Cancel"}</button>
        {!refreshRequired && <button className="primary" disabled={busy} form="horizontal-policy">
          {review ? confirms[action] : "Review policy"}
        </button>}
      </>}>
      <form id="horizontal-policy" className="work-form" onSubmit={event => {
        event.preventDefault();
        void submitPolicy();
      }}>
        <Pair name="Deployment">{item.namespace}/{item.name}</Pair>
        {policy && <Pair name="Autoscaler">{policy.identity.name}</Pair>}
        {policy && <Pair name="Current policy"><Settings policy={policy} /></Pair>}
        {removal ? <p role="status">
          Removing the autoscaler stops automatic scaling. The Deployment keeps its replica count at removal.
          It currently has {report.replicas} configured. Review any manual change separately.
        </p> : <>
          {review ? <>
            <Pair name="Proposed policy"><Settings policy={review.change} /></Pair>
            <Headroom report={review.result} maximum={maximum} />
          </> : <>
            <div className="work-grid">
              <label>Minimum replicas<input disabled={busy} type="number" min={1} max={1000} required value={min}
                onChange={event => setMin(event.target.value)} /></label>
              <label>Maximum replicas<input disabled={busy} type="number" min={1} max={1000} required value={max}
                onChange={event => setMax(event.target.value)} /></label>
            </div>
            {min && max && Number(max) < Number(min) && <p role="alert">Maximum replicas must be at least the minimum.</p>}
            <label>CPU target (%)<input disabled={busy} type="number" required min={1} value={cpu}
              onChange={event => setCPU(event.target.value)} /></label>
          </>}
          <p>The autoscaler controls replicas using CPU utilization relative to requests. Manual scaling will be locked.</p>
          {maximum > 0 && <a href={capacityLink(item, String(maximum))} target="_blank" rel="noopener noreferrer">Estimate placement at maximum replicas</a>}
        </>}
        {review && <div role="status">
          <strong>{labels[action]} · Server dry run passed</strong>
          {review.result.warnings.map((text, i) => <p key={i}>{text}</p>)}
        </div>}
        {busy && <p role="status">{review ? "Applying reviewed policy…" : "Checking policy with Kubernetes…"}</p>}
        {error && <p className="error" role="alert">{error}</p>}
      </form>
    </Drawer>
  );
}

export function HorizontalScaling({ item, scaling, writable, close }: {
  item: ModuleItem; scaling: Scaling; writable: boolean; close: () => void;
}) {
  const { data, busy, error, refresh, last, setLast } = scaling;
  const [editor, setEditor] = useState<Editor>();
  const single = data?.policies.length === 1 ? data.policies[0] : undefined;
  const can = (action: Action) => writable && !busy && data?.actions.includes(action) &&
    (action === "create" ? !data.policies.length : !!single);
  const restoreAction = single ? "edit" : "create";
  return <div className="deployment-columns">
    <section className="panel deployment-panel">
      <div className="deployment-line">
        <h2>Autoscaling</h2>
        <IconButton name="Refresh policy" icon={<RefreshCw />} disabled={busy} onClick={refresh} />
      </div>
      {error && <p className="error" role="alert">{error} Scaling ownership is unverified.</p>}
      {busy && <p role="status">Checking scaling ownership…</p>}
      {data && <>
        <Pair name="Configured replicas">{data.replicas}</Pair>
        {!data.policies.length && <p>No autoscaler targets this Deployment.</p>}
        <Pair name="Metrics">{data.metricsState}</Pair>
        <Pair name="Events">{data.eventsState}</Pair>
        <Pair name="Observed">{data.observedAt}</Pair>
        {single && <Headroom report={data} maximum={single.maxReplicas} />}
        {data.policies.length > 1 && <p className="deployment-warning">Multiple policies target this Deployment. Resolve the conflict at the source.</p>}
        {data.warnings.map((text, i) => <p key={i} className="deployment-warning">{text}</p>)}
        {data.sourceURL?.startsWith("https://github.com/") && (
          <a href={data.sourceURL} target="_blank" rel="noopener noreferrer">View scaling source</a>
        )}
        <div className="work-buttons">
          {(Object.keys(labels) as Action[]).map(action => can(action) && (
            <button key={action} className={action === "remove" ? "work-danger" : "primary"} disabled={busy}
              onClick={() => setEditor({ action, report: data })}>{labels[action]}</button>
          ))}
          {last && !data.policies.length && <button onClick={close}>Back to manual scaling</button>}
        </div>
      </>}
      {last && <div className="work-confirm" role="status">
        <strong>Policy change accepted</strong>
        <p>Check the refreshed policy and controller conditions.</p>
        {last.warnings.filter(text => !data?.warnings.includes(text)).map((text, i) => <p key={i}>{text}</p>)}
        {last.previous && <>
          <p>Previous settings · <Settings policy={last.previous} /></p>
          {data && can(restoreAction) && <button disabled={busy}
            onClick={() => setEditor({ action: restoreAction, report: data, restore: last.previous })}>
            Review previous settings
          </button>}
        </>}
      </div>}
    </section>
    {data?.policies.map(policy => <Policy key={policy.identity.uid} policy={policy} />)}
    {editor && <EditPolicy item={item} editor={editor} root={scaling.root}
      close={() => { setEditor(undefined); refresh(); }}
      applied={result => { setEditor(undefined); setLast(result); refresh(); }} />}
  </div>;
}
