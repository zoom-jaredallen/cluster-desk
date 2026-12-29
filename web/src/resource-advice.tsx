import { useEffect, useId, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import type {
  ResourceAdviceChange,
  ResourceAdviceChangeReport,
  ResourceAdviceChangeRequest,
  ResourceAdviceClaim,
  ResourceAdviceMetric,
  ResourceAdviceReport,
} from "./api/generated";
import { Drawer } from "./components";
import { requestJSON } from "./json-request";
import { IconButton } from "./vm-tool-button";
import "./resource-advice.css";

type Props = { namespace: string; name: string; uid: string; writable: boolean };
type Window = ResourceAdviceReport["window"];
type Review = { request: ResourceAdviceChangeRequest; result: ResourceAdviceChangeReport };
type Metric = "cpu" | "memory";

const metrics: Metric[] = ["cpu", "memory"];
const metricLabels = { cpu: "CPU", memory: "Memory" };
const date = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const decimal = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 });

function bytes(n: number) {
  if (n >= 2 ** 30) return decimal.format(n / 2 ** 30) + " GiB";
  if (n >= 2 ** 20) return decimal.format(n / 2 ** 20) + " MiB";
  if (n >= 2 ** 10) return decimal.format(n / 2 ** 10) + " KiB";
  return decimal.format(n) + " B";
}

function quantity(value: string | undefined, metric: Metric) {
  if (!value) return "Unset";
  return metric === "memory" ? value.replace(/(Ki|Mi|Gi|Ti)$/, " $1B") : value;
}

function observation(n: number, metric: Metric) {
  return metric === "cpu" ? decimal.format(n * 1000) + "m" : bytes(n);
}

function failure(status: number, reason: string) {
  return new Error(reason || "Resource advice request failed (" + status + ").");
}

function eligible(
  report: ResourceAdviceReport,
  selected: Record<string, boolean>,
): ResourceAdviceChange[] {
  return report.containers.flatMap(container => {
    const cpu = selected[container.name + "/cpu"] ? container.cpu.proposed : undefined;
    const memory = selected[container.name + "/memory"] ? container.memory.proposed : undefined;
    return cpu || memory ? [{ container: container.name, cpu, memory }] : [];
  });
}

function exportDiff(report: ResourceAdviceReport, changes: ResourceAdviceChange[]) {
  const extension = changes.flatMap(change => {
    const c = report.containers.find(container => container.name === change.container);
    return metrics.flatMap(metric => {
      const proposed = change[metric];
      return c && proposed ? [{ container: c.name, resource: metric, previous: c[metric].request ?? null, proposed }] : [];
    });
  });
  const artifact = {
    target: { ...report.target, namespace: report.namespace, namespaceUID: report.namespaceUID },
    changes: extension,
  };
  const url = URL.createObjectURL(new Blob([JSON.stringify(artifact, null, 2) + "\n"], { type: "application/json" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = report.target.name + "-resource-requests.json";
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1_000);
}

function MetricRow({ name, metric, reading, selected, select, disabled }: {
  name: string; metric: Metric; reading: ResourceAdviceMetric;
  selected: boolean; select: () => void; disabled: boolean;
}) {
  const coverage = Math.floor(reading.coverage * 1000 + 1e-8) / 10;
  return <tr>
    <th scope="row">{metricLabels[metric]}</th>
    <td data-label="Request per Pod"><strong>{quantity(reading.request, metric)}</strong>
      {reading.limit && <small>{quantity(reading.limit, metric)} limit</small>}
    </td>
    <td data-label="Historical use">
      {reading.samples > 0 ? <>
        <strong>{observation(reading.p95, metric)} p95</strong>
        <small>{observation(reading.peak, metric)} peak</small>
      </> : "No samples"}
      {reading.expected > 0 && <small>{decimal.format(coverage)}% coverage · {reading.samples}/{reading.expected}</small>}
    </td>
    <td data-label="Suggested request">
      {reading.proposed ? <label className="resource-advice-choice">
        <input type="checkbox" checked={selected} disabled={disabled} onChange={select}
          aria-label={"Select " + name + " " + metricLabels[metric] + " request"} />
        <strong>{quantity(reading.proposed, metric)}</strong>
      </label> : "None"}
    </td>
    <td data-label="All replica requests">
      {reading.requestedTotal ? <strong>{quantity(reading.requestedTotal, metric)} current</strong> : "Unset"}
      {reading.projectedDelta && <small>
        {reading.projectedDelta.startsWith("-") ? "Decrease " : "Increase "}
        {quantity(reading.projectedDelta.replace(/^-/, ""), metric)}
      </small>}
    </td>
  </tr>;
}

const pvcStates: Record<string, string> = {
  disabled: "History disabled", denied: "History access denied", unavailable: "Readings unavailable",
  noSamples: "No daily readings", incomparable: "No comparable period of sustained growth",
  lowGrowth: "Growth is too slow for an estimate", partial: "Incomplete evidence", missing: "Claim or metrics API unavailable",
};

function ClaimRow({ claim }: { claim: ResourceAdviceClaim }) {
  return <div className="resource-advice-claim">
    <strong>{claim.name}</strong>
    {claim.capacityBytes !== undefined && <span>{bytes(claim.usedBytes ?? 0)} used of {bytes(claim.capacityBytes)}</span>}
    <span>{claim.earliestDays !== undefined && claim.latestDays !== undefined
      ? "Estimated exhaustion in " + claim.earliestDays + "–" + claim.latestDays + " days"
      : pvcStates[claim.state] ?? "Estimate unavailable"}</span>
    {claim.samples > 0 && <small>{claim.samples} daily observations</small>}
  </div>;
}

export function ResourceAdvice({ namespace, name, uid, writable }: Props) {
  const [lookback, setLookback] = useState<Window>("7d");
  const [revision, setRevision] = useState(0);
  const [read, setRead] = useState<{ key: string; value?: ResourceAdviceReport; error?: string }>();
  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [review, setReview] = useState<Review>();
  const [receipt, setReceipt] = useState<ResourceAdviceChangeReport>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const mutation = useRef<AbortController>(undefined);
  const reviewOpener = useRef<HTMLButtonElement>(null);
  const receiptHeading = useRef<HTMLHeadingElement>(null);
  const windowId = useId();
  const targetPath = "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/operations/resource-advice";
  const path = targetPath + "?" + new URLSearchParams({ name, uid, window: lookback });
  const key = path + "#" + revision;
  const report = read?.key === key ? read.value : undefined;
  const readError = read?.key === key ? read.error : undefined;
  const choices = report ? eligible(report, selected) : [];
  const observedReceipt = report && receipt?.diff.every(change => {
    const c = report.containers.find(row => row.name === change.container);
    return c?.[change.resource === "cpu" ? "cpu" : "memory"].request === change.admitted;
  }) ? report : undefined;
  const canReview = writable && report?.canReview && !busy && choices.length > 0;
  const refresh = () => {
    setError("");
    setRevision(n => n + 1);
  };

  useEffect(() => {
    const controller = new AbortController();
    void requestJSON<ResourceAdviceReport>(path, {
      method: "GET", signal: controller.signal, timeoutMs: 12_000, failure,
    }).then(data => {
      if (data.namespace !== namespace || data.target.uid !== uid || data.target.name !== name ||
          data.target.kind !== "Deployment" || data.window !== lookback) {
        throw new Error("The Deployment identity changed. Reopen it from the workload list.");
      }
      if (!controller.signal.aborted) setRead({ key, value: data });
    }).catch(reason => {
      if (!controller.signal.aborted) setRead({ key, error: String(reason.message || reason) });
    });
    return () => controller.abort();
  }, [key, path, namespace, uid, name, lookback]);
  useEffect(() => () => mutation.current?.abort(), [targetPath, name, uid]);
  useEffect(() => {
    if (receipt) receiptHeading.current?.focus();
  }, [receipt]);

  function select(id: string) {
    setSelected(old => ({ ...old, [id]: !old[id] }));
  }

  async function requestReview() {
    if (!canReview || !report || mutation.current) return;
    const request = {
      target: report.target,
      namespaceUID: report.namespaceUID,
      window: report.window,
      requestId: crypto.randomUUID(),
      changes: choices,
    };
    const controller = new AbortController();
    mutation.current = controller;
    setBusy(true);
    setError("");
    try {
      const result = await requestJSON<ResourceAdviceChangeReport>(targetPath + "/review", {
        method: "POST", signal: controller.signal, body: request, failure,
      });
      if (controller.signal.aborted) return;
      if (result.target.uid !== uid || result.target.name !== name || result.requestId !== request.requestId ||
          result.target.resourceVersion !== request.target.resourceVersion || result.confirm !== name) {
        throw new Error("The server returned a different review target. Refresh the advice.");
      }
      setConfirmation("");
      setReview({ request, result });
    } catch (reason) {
      if (!controller.signal.aborted) setError((reason as Error).message);
    } finally {
      if (mutation.current === controller) mutation.current = undefined;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  async function applyReview() {
    if (!writable || mutation.current || !review?.result.reviewId || confirmation !== name) return;
    const controller = new AbortController();
    mutation.current = controller;
    setBusy(true);
    setError("");
    try {
      const result = await requestJSON<ResourceAdviceChangeReport>(targetPath + "/apply", {
        method: "POST", signal: controller.signal, failure,
        body: { ...review.request, reviewId: review.result.reviewId, confirm: confirmation },
      });
      if (controller.signal.aborted) return;
      if (result.target.uid !== uid || result.target.name !== name || result.requestId !== review.request.requestId) {
        throw new Error("The result could not be matched to this Deployment. Inspect the rollout.");
      }
      setReview(undefined);
      setReceipt(result);
      setSelected({});
      refresh();
    } catch (reason) {
      if (controller.signal.aborted) return;
      setReview(undefined);
      setConfirmation("");
      setSelected({});
      setError((reason as Error).message);
      setRevision(n => n + 1);
    } finally {
      if (mutation.current === controller) mutation.current = undefined;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  function closeReview() {
    setReview(undefined);
    setError("");
    requestAnimationFrame(() => reviewOpener.current?.focus({ preventScroll: true }));
  }

  return <div className="resource-advice">
    <section className="panel deployment-panel">
      <div className="deployment-line">
        <div>
          <h2>Resource recommendations</h2>
          {report && <p>{report.readyReplicas} of {report.replicas} Pods ready · {report.owner === "direct" ? "Deployment" : "External owner"}</p>}
        </div>
        <div className="resource-advice-tools">
          <label htmlFor={windowId}>History window</label>
          <select id={windowId} value={lookback} disabled={busy} onChange={event => {
            setSelected({});
            setLookback(event.target.value === "30d" ? "30d" : "7d");
          }}>
            <option value="7d">7 days</option>
            <option value="30d">30 days</option>
          </select>
          <IconButton name="Refresh resource advice" icon={<RefreshCw />} disabled={busy} onClick={refresh} />
        </div>
      </div>
      {!review && error && <p role="alert">{error}</p>}
      {readError && <p role="alert">{readError}</p>}
      {!report && !readError && <p role="status">Checking resource requests and historical usage…</p>}
      {report && <>
        {report.reasons.length > 0 && <ul className="resource-advice-notes">
          {report.reasons.map(reason => <li key={reason}>{reason}</li>)}
        </ul>}
        <p>Prometheus · {date.format(new Date(report.start))}–{date.format(new Date(report.end))}</p>
        <p>{report.policy} Requested capacity and measured usage are shown separately.</p>
        {report.canReview && writable && <p>Select the requests you want to review.</p>}
      </>}
    </section>
    {receipt && <section className="panel deployment-panel" role="status">
      <h2 ref={receiptHeading} tabIndex={-1}>Resource rollout {observedReceipt?.rollout ?? receipt.state}</h2>
      <p>{observedReceipt?.readyReplicas ?? receipt.readyReplicas} of {observedReceipt?.replicas ?? receipt.placement?.replicas ?? 0} Pods ready.</p>
      {report && !observedReceipt && <p>The current requests differ from the submitted change. Inspect the current Deployment.</p>}
      <p>Compare usage after the new rollout has accumulated history.</p>
      <button type="button" onClick={refresh}>Check rollout and usage</button>
    </section>}
    {report && <>
      <section className="panel deployment-panel">
        <h2>Container requests</h2>
        {report.containers.map(c => <div key={c.name} className="resource-advice-container">
          <h3>{c.name}</h3>
          <table aria-label={c.name + " resource requests"}>
            <thead><tr><th scope="col">Resource</th><th scope="col">Request per Pod</th><th scope="col">Historical use</th>
              <th scope="col">Suggested request</th><th scope="col">All replica requests</th></tr></thead>
            <tbody>{metrics.map(metric => <MetricRow key={metric} name={c.name} metric={metric} reading={c[metric]}
              disabled={busy} selected={Boolean(selected[c.name + "/" + metric])} select={() => select(c.name + "/" + metric)} />)}</tbody>
          </table>
          {(c.oom || c.throttled || c.riskCovered) && <p>{c.oom ? "OOM observed" : c.riskCovered ? "No OOM observed" : "OOM evidence incomplete"}
            {" · "}{c.throttled ? "Sustained CPU throttling observed" : c.riskCovered ? "No sustained CPU throttling observed" : "Throttling evidence incomplete"}</p>}
          {c.reasons.length > 0 && <ul className="resource-advice-notes">
            {c.reasons.map((reason, index) => <li key={index}>{reason}</li>)}
          </ul>}
        </div>)}
        <div className="work-buttons">
          {report.canReview && writable && <button ref={reviewOpener} className="primary" disabled={!canReview} onClick={() => void requestReview()}>Review requests</button>}
          {report.containers.some(c => c.cpu.proposed || c.memory.proposed) && <button disabled={!choices.length || busy} onClick={() => exportDiff(report, choices)}>
            Export request diff
          </button>}
        </div>
      </section>
      {report.claims.length > 0 && <section className="panel deployment-panel">
        <h2>Claim growth</h2>
        <p>Estimates use daily filesystem readings with comparable capacity and sustained positive growth.</p>
        {report.claims.map(claim => <ClaimRow key={claim.name} claim={claim} />)}
      </section>}
    </>}
    {review && <Drawer title="Review resource requests" onClose={closeReview} dismissible={!busy} footer={<div className="work-buttons">
      <button disabled={busy} onClick={closeReview}>Cancel</button>
      {review.result.reviewId && <button className="primary" disabled={busy || !writable || confirmation !== name}
        onClick={() => void applyReview()}>Apply requests</button>}
    </div>}>
      <div className="resource-advice">
        <p>{name} · Deployment · {namespace}</p>
        {review.result.blockers.length > 0 ? <ul className="resource-advice-notes" role="alert">
          {review.result.blockers.map((blocker, index) => <li key={index}>{blocker}</li>)}
        </ul> : <p>Applying these requests rolls new Pods. Kubernetes admission accepted the preview.</p>}
        <dl className="resource-advice-diff">
          {review.result.diff.map(item => <div key={item.container + "/" + item.resource}>
            <dt>{item.container} · {item.resource === "cpu" ? "CPU" : "Memory"}</dt>
            <dd>{quantity(item.previous, item.resource === "cpu" ? "cpu" : "memory")} → {quantity(item.admitted ?? item.proposed, item.resource === "cpu" ? "cpu" : "memory")}</dd>
          </div>)}
        </dl>
        {review.result.placement && <div>
          <h3>Scheduling estimate</h3>
          <p>{review.result.placement.state === "unknown" ? "Placement needs more evidence." :
            `Current fit ${review.result.placement.currentFit} of ${review.result.placement.replicas} · Proposed fit ${review.result.placement.proposedFit} of ${review.result.placement.replicas} · Surge fit ${review.result.placement.surgeFit} of ${review.result.placement.surge}`}</p>
        </div>}
        <p>{review.result.recovery}</p>
        {review.result.reviewId && <>
          {review.result.expiresAt && <p>Review expires {date.format(new Date(review.result.expiresAt))}.</p>}
          <label>Type {name} to confirm
            <input value={confirmation} onChange={event => setConfirmation(event.target.value)} disabled={busy}
              autoComplete="off" spellCheck={false} />
          </label>
        </>}
        {busy && <p role="status">Checking the request change…</p>}
        {error && <p role="alert">{error}</p>}
      </div>
    </Drawer>}
  </div>;
}
