import { useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  Boxes,
  ChartNoAxesCombined,
  CircleCheck,
  Clock3,
  History,
  Layers,
  ListChecks,
  RefreshCw,
  Server,
  SlidersHorizontal,
  TriangleAlert,
} from "lucide-react";
import { Drawer, Pair } from "./components";
import { IconButton } from "./vm-tool-button";
import { useData } from "./use-data";
import { ExchangeUnavailable, requestJSON } from "./json-request";
import type {
  EvacuationPreview,
  EvacuationRun,
  EvacuationRequest,
  EvacuationReview,
  OperationFinding,
  OperationNodeDetail,
} from "./api/generated";
import "./deployment-workspace.css";
import "./evacuation-review.css";

const root = "/api/v1/operations/evacuations/";
const tabs = { Preflight: Server, Recovery: History, Placement: Layers, Resources: ChartNoAxesCombined };
type View = keyof typeof tabs;
const views = Object.keys(tabs) as View[];
type Action = EvacuationRequest["action"];
const labels = {
  start: "Review evacuation",
  resume: "Review next step",
  stop: "Stop evacuation",
  "return-to-service": "Review return to service",
};
const stamp = (value: string) => new Date(value).toLocaleString();
type Props = { detail: OperationNodeDetail; revision: number; refresh: () => void; back: string };

function Findings({ items }: { items: OperationFinding[] }) {
  return (
    <>
      {items.map((item, i) => (
        <div className="ev-finding" key={item.code + i}>
          <strong>{item.message}</strong>
          <p>{item.nextStep}</p>
        </div>
      ))}
    </>
  );
}

function Workloads({ preview, view }: { preview: EvacuationPreview; view: "Recovery" | "Resources" }) {
  const groups = preview.groups.filter((g) => g.kind === "Deployment" && g.uid);
  return (
    <section className="panel deployment-panel">
      <h2>{view === "Recovery" ? "Application recovery" : "Resource requests"}</h2>
      <p>
        {view === "Recovery"
          ? "Check backup coverage and test a private restore before moving protected data."
          : "Compare requests with observed usage. The placement estimate always uses current requests."}
      </p>
      {!groups.length && <p>No supported Deployments are visible on this worker.</p>}
      {groups.map((g) => (
        <div className="ev-row" key={g.uid}>
          <Boxes size={18} aria-hidden="true" />
          <span>
            <b>{g.name}</b>
            <small>
              {g.namespace} · {g.pods.length} on this worker
            </small>
          </span>
          <a
            href={
              "#/workloads?" +
              new URLSearchParams({
                namespace: g.namespace,
                target: g.namespace,
                itemKind: "Deployment",
                item: g.name,
                uid: g.uid,
                section: view,
              })
            }
          >
            {view === "Recovery" ? "Check recovery" : "Compare requests"}
          </a>
        </div>
      ))}
    </section>
  );
}
function Placement({ preview: p }: { preview: EvacuationPreview }) {
  return (
    <div className="deployment-columns">
      <section className="panel deployment-panel">
        <h2>Moves from {p.node}</h2>
        <p>Estimated destinations with current requests. Kubernetes decides the actual placement.</p>
        {p.groups.flatMap((g) =>
          g.pods.map((pod) => (
            <div key={pod.uid} className="ev-row">
              <Boxes size={18} aria-hidden="true" />
              <span>
                <b>{pod.name}</b>
                <small>
                  {g.namespace} · {g.name}
                </small>
                <Findings items={pod.findings} />
              </span>
              <strong>{pod.destination || (pod.disposition === "remaining" ? "Stays" : "Blocked")}</strong>
            </div>
          )),
        )}
      </section>
      <section className="panel deployment-panel">
        <h2>Available after placement</h2>
        {!p.candidates.length && <p>No destinations reported.</p>}
        {p.candidates.map((c) => (
          <div className="ev-target" key={c.uid}>
            <div className="deployment-line">
              <b>{c.name}</b>
              <span>
                {c.architecture.toUpperCase()} · {c.eligible ? "Candidate" : "Excluded"}
              </span>
            </div>
            <Findings items={c.findings} />
            {Object.entries(c.remaining || {}).map(([k, v]) => (
              <Pair key={k} name={k === "cpu" ? "CPU" : k === "memory" ? "Memory" : k}>
                {v}
              </Pair>
            ))}
          </div>
        ))}
      </section>
    </div>
  );
}

function Queue({
  preview: p,
  run,
  detail,
}: {
  preview: EvacuationPreview;
  run?: EvacuationRun;
  detail: OperationNodeDetail;
}) {
  const waiting = run?.steps.find((s) => s.status.startsWith("waiting-") || s.status === "submitted");
  const budgets = new Map(detail.pods.flatMap((row) => row.budgets.map((b) => [b.uid, b] as const)));
  const count = run?.steps.filter((s) => s.status === "completed").length;
  return (
    <div className="deployment-columns">
      <section className="panel deployment-panel">
        <h2>{run ? "Evacuation · " + count + " of " + run.steps.length + " complete" : "Evacuation checks"}</h2>
        <div className="ev-row">
          <Server size={18} aria-hidden="true" />
          <span>
            <b>{p.node}</b>
            <small>
              {!p.cordoned
                ? "Scheduling"
                : run?.originallyCordoned
                  ? "Already cordoned before this run"
                  : run?.cordonOwned
                    ? "Cordoned by this run"
                    : "Scheduling"}
            </small>
          </span>
          <strong>{p.cordoned ? "Cordoned" : "Enabled"}</strong>
        </div>
        {run
          ? run.steps.map((step) => (
              <div className="ev-row" key={step.uid}>
                {step.status === "completed" ? (
                  <CircleCheck size={18} aria-hidden="true" />
                ) : (
                  <Clock3 size={18} aria-hidden="true" />
                )}
                <span>
                  <b>{step.name}</b>
                  <small>
                    {step.namespace} · {step.controller}
                  </small>
                  {step.replacement && (
                    <small>
                      Replacement · <b>{step.replacement}</b>
                      {step.destination && " on " + step.destination}
                    </small>
                  )}
                  {step.detail !== "Eviction held" && <small>{step.detail}</small>}
                </span>
                <strong>
                  {step.status === "pending"
                    ? "Eviction held"
                    : step.status === "waiting-for-storage"
                      ? "Mount pending"
                      : step.status.replaceAll("-", " ")}
                </strong>
              </div>
            ))
          : p.groups.flatMap((g) =>
              g.pods.map((pod) => (
                <div className="ev-row" key={pod.uid}>
                  <Boxes size={18} aria-hidden="true" />
                  <span>
                    <b>{pod.name}</b>
                    <small>
                      {g.namespace} · {g.kind} · {g.name}
                    </small>
                    <Findings items={pod.findings} />
                  </span>
                  <strong>{pod.disposition === "remaining" ? "Stays" : pod.destination || pod.disposition}</strong>
                </div>
              )),
            )}
        {!run && !p.groups.length && (
          <p>No workload groups reported. Check the scope and findings before proceeding.</p>
        )}
      </section>
      <section className="panel deployment-panel">
        <h2>{run ? "Resume conditions" : "Service continuity"}</h2>
        <Pair name="Placement evidence">{p.coverage}</Pair>
        {waiting && (
          <>
            <Pair name="Replacement Pod">{waiting.replacement || "Waiting"}</Pair>
            <Pair name="Destination">{waiting.destination || "Unassigned"}</Pair>
            <Pair name="Storage">
              {waiting.status === "waiting-for-storage" ? "Mount pending" : "Check attachment"}
            </Pair>
          </>
        )}
        {[...budgets.values()].map((b) => (
          <div className="ev-target" key={b.uid}>
            <b>
              {b.namespace} / {b.name}
            </b>
            <Pair name="Healthy Pods">
              {b.state === "current" ? b.currentHealthy + " of " + b.expectedPods : "Unknown"}
            </Pair>
            <Pair name="Minimum healthy">{b.desiredHealthy}</Pair>
            <Pair name="Disruptions allowed">{b.state === "current" ? b.disruptionsAllowed : "Unknown"}</Pair>
          </div>
        ))}
        {!budgets.size && (
          <p>
            {detail.budgetsState === "available"
              ? "No matching disruption budget was reported for the Pods on this worker."
              : "Disruption budget evidence is incomplete."}
          </p>
        )}
        {run && <Findings items={run.findings} />}
        <Findings items={p.findings} />
        <p>
          Each move needs fresh placement, storage and readiness checks. Review the next step before another
          eviction.
        </p>
      </section>
    </div>
  );
}

export default function Evacuation({ detail, revision, refresh, back }: Props) {
  const {
    node: { name, uid, architecture },
  } = detail;
  const [view, setView] = useState<View>("Preflight");
  const [drawer, setDrawer] = useState<"Run history" | "Inspector">();
  const [runId, setRunId] = useState("");
  const [lastReturn, setLastReturn] = useState<EvacuationRun>();
  const [expired, setExpired] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  const [review, setReview] = useState<{ request: EvacuationRequest; result: EvacuationReview }>();
  const [typed, setTyped] = useState("");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const active = useRef<AbortController | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const title = useRef<HTMLElement>(null);
  useEffect(() => {
    title.current?.focus();
    return () => active.current?.abort();
  }, []);
  useEffect(() => {
    if (review) input.current?.focus();
  }, [review]);
  const confirm = review?.result.confirm;
  const deadline = (confirm?.expires ?? 0) * 1000;
  useEffect(() => {
    if (!confirm) return;
    const timer = window.setTimeout(() => setExpired(true), Math.max(0, deadline - Date.now()));
    return () => window.clearTimeout(timer);
  }, [confirm, deadline]);

  const preview = useData<EvacuationPreview>(
    root + "preview?" + new URLSearchParams({ node: name, uid }),
    revision,
    undefined,
    30000,
  );
  const p = preview.data;
  const id = p?.activeRunId || runId;
  const current = useData<EvacuationRun>(id ? root + encodeURIComponent(id) : "", revision, undefined, 30000);
  // An active journal can outlive the source Node. Never display another
  // identity's evacuation as evidence about the worker currently open.
  const previous =
    p?.activeRunId &&
    current.data?.id === p.activeRunId &&
    (current.data.uid !== uid || current.data.node !== name)
      ? current.data
      : undefined;
  const run = previous ? undefined : current.data;
  const loading = preview.busy || Boolean(id && current.busy);
  const blocked =
    preview.error ||
    current.error ||
    ((p && (p.uid !== uid || p.node !== name)) || (run && (run.uid !== uid || run.node !== name || run.id !== id))
      ? "Worker identity changed. Reopen this worker."
      : "");
  const locked = loading || saving || !!blocked;
  const waiting = run?.steps.some((step) => step.status === "waiting-for-storage");
  const drained = run?.status === "ready-for-maintenance";
  // A returned run is historical evidence. Only a fresh preflight can say
  // whether the same worker is still accepting workloads.
  const returned = !id && lastReturn?.uid === uid && lastReturn.node === name ? lastReturn : undefined;
  const history = run ?? returned;
  useEffect(() => {
    if (run?.status === "returned" && !p?.activeRunId && !blocked && !loading) {
      setLastReturn(run);
      setRunId("");
      setError("");
    }
  }, [run, p?.activeRunId, blocked, loading]);
  const done = !p?.cordoned && (run?.status === "returned" || !!returned);
  const stopped = run?.status === "stopped";
  const safe =
    !!run &&
    drained &&
    p?.cordoned &&
    p.coverage === "complete" &&
    run.steps.every((step) => step.status === "completed") &&
    !run.findings.length;
  const canStart = p?.eligible && p.coverage === "complete" && !id;
  const action: Action | undefined =
    !p?.writesEnabled || run?.status === "returned" || (waiting && !stopped)
      ? undefined
      : run
        ? drained
          ? safe && run.cordonOwned && !run.originallyCordoned
            ? "return-to-service"
            : undefined
          : "resume"
        : canStart
          ? "start"
          : undefined;
  const lead = done
    ? "Maintenance verified"
    : stopped
      ? "Evacuation stopped"
      : safe
        ? "Evacuation complete"
        : run || !canStart
          ? "Keep " + name + " online"
          : "Ready for review";
  const summary = waiting
    ? "The replacement is waiting for storage. Keep the remaining Pods on this worker."
    : (done ? history?.nextAction : run?.status !== "returned" && run?.nextAction) ||
      p?.findings[0]?.message ||
      (canStart
        ? "Review the impact before taking this worker out of service."
        : "Check the blockers before continuing.");
  function check() {
    setError("");
    refresh();
  }
  function requestReview(action: Action, trigger: HTMLButtonElement) {
    opener.current = trigger;
    void submit(action);
  }
  function cancelReview() {
    setReview(undefined);
    const trigger = opener.current;
    window.requestAnimationFrame(() => {
      if (trigger?.isConnected && !trigger.disabled) trigger.focus();
    });
  }
  async function submit(a: Action, apply = false) {
    // A suspended tab may submit before the deadline timer runs.
    if (apply && (expired || !Number.isFinite(deadline) || Date.now() >= deadline)) {
      setExpired(true);
      return;
    }
    if (
      active.current ||
      locked ||
      !p ||
      (previous && a !== "stop") ||
      (apply &&
        (!review?.result.confirm || typed !== review.request.node || review.request.runId !== (id || undefined)))
    )
      return;
    const controller = new AbortController();
    active.current = controller;
    setSaving(true);
    setError("");
    const request: EvacuationRequest = apply
      ? { ...review!.request, confirm: { ...review!.result.confirm!, name: typed } }
      : {
          action: a,
          node: previous?.node ?? name,
          uid: previous?.uid ?? uid,
          requestId: crypto.randomUUID().replaceAll("-", ""),
          ...(id ? { runId: id } : {}),
        };
    try {
      const response = await requestJSON<EvacuationReview | EvacuationRun>(root + (apply ? "apply" : "review"), {
        method: "POST",
        body: request,
        signal: controller.signal,
        failure: (_, m) => Error(m || "Recheck the worker and review again."),
      });
      if (response.node !== request.node || response.uid !== request.uid)
        throw Error("Unexpected worker response. Refresh the worker.");
      if ("action" in response && !apply && response.action === a && response.runId === request.runId) {
        setTyped("");
        setExpired(!response.confirm || !Number.isFinite(response.confirm.expires) || response.confirm.expires * 1000 <= Date.now());
        setReview({ request, result: response });
      } else if ("steps" in response && apply && response.id && (!id || response.id === id)) {
        setReview(undefined);
        const completedReturn = !previous && response.status === "returned";
        if (completedReturn) setLastReturn(response);
        setRunId(previous || completedReturn ? "" : response.id);
        setView("Preflight");
        refresh();
      } else throw Error("Unexpected response. Check the existing run before continuing.");
    } catch (e) {
      if (!controller.signal.aborted) {
        setReview(undefined);
        // A successful return removes the active ID from preflight. Read
        // that same journal if its acknowledgement was lost.
        if (apply && a === "return-to-service" && request.runId && e instanceof ExchangeUnavailable)
          setRunId(request.runId);
        setError(e instanceof Error ? e.message : "Check the latest status before continuing.");
        refresh();
      }
    } finally {
      active.current = null;
      if (!controller.signal.aborted) setSaving(false);
    }
  }
  const verdict = !!p && !blocked && (!id || !!run);
  const verb =
    review?.request.action === "start"
      ? p?.cordoned
        ? "Start evacuation"
        : "Cordon and evacuate"
      : review?.request.action === "stop"
        ? "Stop evacuation"
        : review?.request.action === "return-to-service"
          ? "Return to service"
          : "Resume checks";
  return (
    <article
      className="deployment-workspace ev-workspace"
      ref={title}
      tabIndex={-1}
      aria-label={"Maintenance for " + name}
    >
      <div className="deployment-line">
        <a href={back} className="deployment-link">
          <ArrowLeft size={16} aria-hidden="true" />
          Node diagnostics
        </a>
        <button className="deployment-link" onClick={() => setDrawer("Inspector")}>
          <SlidersHorizontal size={16} aria-hidden="true" />
          Inspector
        </button>
      </div>
      <div className="deployment-line">
        <div className="deployment-identity">
          <Server size={42} aria-hidden="true" />
          <div>
            <div className="deployment-line">
              <h1>{name}</h1>
              {verdict && !loading && (
                <span className="ev-state">
                  {run?.status === "paused"
                    ? "Drain paused"
                    : run
                      ? run.status.replaceAll("-", " ")
                      : canStart
                        ? "Preflight"
                        : "Blocked"}
                </span>
              )}
            </div>
            <p>
              {architecture.toUpperCase()} · All namespaces
              {p && " · " + (p.cordoned ? "Cordoned" : "Scheduling enabled")}
            </p>
          </div>
        </div>
        <div className="deployment-tools" role="group" aria-label="Maintenance tools">
          <div>
            <IconButton name="Refresh evidence" icon={<RefreshCw />} disabled={locked} onClick={check} />
            <IconButton name="Run history" icon={<ListChecks />} onClick={() => setDrawer("Run history")} />
          </div>
          <div>
            <IconButton
              name="Inspect worker"
              icon={<SlidersHorizontal />}
              onClick={() => setDrawer("Inspector")}
            />
          </div>
        </div>
      </div>
      <div role="tablist" className="deployment-tabs" aria-label="Maintenance views">
        {views.map((v, i) => {
          const Icon = tabs[v];
          return (
            <button
              key={v}
              id={"ev-" + v}
              role="tab"
              aria-selected={v === view}
              tabIndex={v === view ? 0 : -1}
              aria-controls="ev-panel"
              onClick={() => setView(v)}
              onKeyDown={(e) => {
                const n = { Home: 0, End: 3, ArrowLeft: (i + 3) % 4, ArrowRight: (i + 1) % 4 }[e.key];
                if (n !== undefined) {
                  e.preventDefault();
                  setView(views[n]);
                  document.getElementById("ev-" + views[n])?.focus();
                }
              }}
            >
              <Icon size={16} aria-hidden="true" />
              {v === "Preflight" && run ? "Evacuation" : v}
            </button>
          );
        })}
      </div>
      {error && <p role="alert">{error}</p>}
      {blocked && (
        <p role="alert">
          {blocked}{" "}
          <button disabled={loading} onClick={check}>
            Retry
          </button>
          {id && <button onClick={() => setDrawer("Run history")}>View run details</button>}
        </p>
      )}
      {loading && <p role="status">Checking the worker and workload placement…</p>}
      {previous && !blocked && !loading && (
        <section className="panel deployment-panel">
          <h2>Maintenance is still open for {previous.node}</h2>
          <p>
            This run belongs to another worker identity. Stop further moves before starting a new run. The
            replacement node will stay unchanged.
          </p>
          <Pair name="Original worker UID">{previous.uid}</Pair>
          <Pair name="Run ID">{previous.id}</Pair>
          {p?.writesEnabled && (
            <button disabled={locked} onClick={e => requestReview("stop", e.currentTarget)}>
              Review previous run
            </button>
          )}
        </section>
      )}
      {verdict && p && (
        <div role="tabpanel" id="ev-panel" aria-labelledby={"ev-" + view}>
          {!loading && (
            <div className={"ev-banner" + (safe || done || (!run && canStart) ? " ev-info" : "")} role="status">
              {safe || done ? <CircleCheck size={20} /> : <TriangleAlert size={20} />}
              <div>
                <b>{lead}</b>
                <div>{summary}</div>
                {!p.writesEnabled && (
                  <small>Preview only. Maintenance writes are unavailable for this session.</small>
                )}
              </div>
              <button className={waiting && !stopped ? "primary" : undefined} onClick={check} disabled={locked}>
                {run ? "Recheck status" : "Refresh"}
              </button>
              {stopped &&
                p.writesEnabled &&
                run.cordonOwned &&
                !run.originallyCordoned &&
                p.cordoned &&
                !run.steps.some((s) => s.status.startsWith("waiting-")) && (
                  <button disabled={locked} onClick={e => requestReview("return-to-service", e.currentTarget)}>
                    {labels["return-to-service"]}
                  </button>
                )}
              {action && (
                <button className="primary" disabled={locked} onClick={e => requestReview(action, e.currentTarget)}>
                  {labels[action]}
                </button>
              )}
            </div>
          )}
          {view === "Preflight" ? (
            <Queue preview={p} run={run} detail={detail} />
          ) : view === "Placement" ? (
            <Placement preview={p} />
          ) : (
            <Workloads preview={p} view={view} />
          )}
          <div className="ev-footer">
            <button className="deployment-link" onClick={() => setDrawer("Run history")}>
              <ListChecks size={16} aria-hidden="true" />
              {id ? "Run " + id : "Recent tasks"}
            </button>
            <span>Observed {stamp(run?.observedAt || p.observedAt)}</span>
            {p.writesEnabled && run && !stopped && !done && !drained && (
              <button disabled={locked} onClick={e => requestReview("stop", e.currentTarget)}>
                Stop evacuation
              </button>
            )}
          </div>
        </div>
      )}
      {drawer && (
        <Drawer title={drawer} onClose={() => setDrawer(undefined)}>
          <Pair name="Worker">{name}</Pair>
          {drawer === "Inspector" ? (
            <>
              <Pair name="UID">{uid}</Pair>
              <Pair name="Revision">{p?.revision || "Unknown"}</Pair>
              <Pair name="Architecture">{architecture}</Pair>
              <Pair name="Readiness">{detail.node.ready}</Pair>
            </>
          ) : loading || blocked || previous ? (
            <>
              {id && <Pair name="Run ID">{id}</Pair>}
              {loading ? <p role="status">Checking run history…</p>
                : previous ? <p>This run belongs to another worker identity.</p>
                : <p role="alert">Run details are unavailable. {blocked}</p>}
            </>
          ) : history ? (
            <>
              {returned && <p>Last completed return to service</p>}
              <Pair name="Run ID">{history.id}</Pair>
              <Pair name="Owner">{history.owner}</Pair>
              <Pair name="Updated">{stamp(history.updatedAt)}</Pair>
              {history.steps.map((s) => (
                <Pair name={s.name} key={s.uid}>
                  {s.detail}
                </Pair>
              ))}
            </>
          ) : (
            <p>No active run reported.</p>
          )}
        </Drawer>
      )}
      {review && (
        <Drawer
          title={labels[review.request.action]}
          dismissible={!saving}
          onClose={cancelReview}
          footer={
            <>
              <button disabled={saving} onClick={cancelReview}>
                Cancel
              </button>
              {review.result.eligible && confirm && (
                <button
                  className="primary"
                  disabled={locked || expired || typed !== review.request.node}
                  onClick={() => void submit(review.request.action, true)}
                >
                  {verb}
                </button>
              )}
            </>
          }
        >
          <Pair name="Worker">{review.request.node}</Pair>
          <Pair name="Worker UID">{review.request.uid}</Pair>
          <Pair name="Owner">{review.result.owner}</Pair>
          {id && <Pair name="Run ID">{id}</Pair>}
          <p>{review.result.impact}</p>
          <p>{review.result.recovery}</p>
          {(previous ?? run)?.steps.map((s) => (
            <Pair key={s.uid} name={s.name}>
              {s.detail}
            </Pair>
          ))}
          <Findings items={review.result.findings} />
          {confirm && review.result.eligible && (expired ? (
            <div role="alert">
              This review expired. Refresh the preflight and review again.{" "}
              <button disabled={saving} onClick={() => { setReview(undefined); check(); }}>Refresh preflight</button>
            </div>
          ) : <p>Review expires {new Date(deadline).toLocaleString()}.</p>)}
          {confirm && review.result.eligible && !expired && (
            <label className="ev-confirm">
              Type {review.request.node} to confirm
              <input ref={input} autoComplete="off" value={typed} onChange={(e) => setTyped(e.target.value)} />
            </label>
          )}
        </Drawer>
      )}
    </article>
  );
}
