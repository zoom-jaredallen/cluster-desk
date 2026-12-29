import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { AlertCircle, Clock3 } from "lucide-react";
import type { StackReport, StackStep } from "./api/generated";
import { Drawer, Status, Warnings } from "./components";
import { requestJSON } from "./json-request";

export type LifecyclePhase = {
  phase: string;
  writable: boolean;
  expiresAt?: string;
  confirmation?: string;
  reviewId?: string;
  message?: string;
  blockers?: string[];
  recovery?: string;
};

export const lifecycleBase = (namespace: string) => "/api/v1/namespaces/" + encodeURIComponent(namespace);
export const operationPath = (base: string, id: string) => base + "/operations/" + encodeURIComponent(id);
export const lifecycleTime = (value: string) => {
  const parsed = new Date(value);
  return Number.isNaN(parsed.valueOf()) ? value : parsed.toLocaleString();
};
const phaseLabels: Record<string, string> = {
  "unchecked": "Not checked",
  "current": "Current",
  "available": "Available",
  "checked": "Checked",
  "verified": "Verified",
  "reviewed": "Reviewed",
  "running": "In progress",
  "rolling-out": "Rolling out",
  "waiting-for-git": "Waiting for Git",
  "completed": "Complete",
  "complete": "Complete",
  "ready": "Ready",
  "blocked": "Blocked",
  "failed": "Failed",
  "pending": "Pending",
  "planned": "Planned",
  "partial": "Partial",
  "retired": "Retired",
  "retained": "Retained",
  "skipped": "Skipped",
};
export const lifecyclePhase = (phase: string) => phaseLabels[phase] ?? phase.replaceAll("-", " ");

export class LifecycleConflict extends Error {}

function failure(status: number, message: string) {
  if (status === 409) return new LifecycleConflict(message || "The observed resources changed. Refresh and request a new review.");
  if (message) return Error(message);
  if (status === 403) return Error("Access denied in this namespace.");
  return Error("Request failed (" + status + ").");
}

export function lifecycleRead<Result>(path: string, signal: AbortSignal) {
  return requestJSON<Result>(path, { method: "GET", signal, timeoutMs: 15_000, failure });
}

export function lifecyclePost<Result>(path: string, body: unknown, signal: AbortSignal) {
  return requestJSON<Result>(path, { method: "POST", body, signal, timeoutMs: 30_000, failure });
}

export function useLifecycleSubmit() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const active = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => active.current?.abort(), []);

  async function run(task: (signal: AbortSignal) => Promise<void>) {
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    setError("");
    setBusy(true);
    try {
      await task(controller.signal);
    } catch (reason) {
      if (!controller.signal.aborted)
        setError(reason instanceof Error ? reason.message : "Request failed.");
    } finally {
      active.current = undefined;
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  return { busy, error, clearError: () => setError(""), run };
}

export function LifecycleProblem({ children }: { children: ReactNode }) {
  return <div className="notice error lifecycle-problem" role="alert"><AlertCircle size={16} aria-hidden="true" /><div>{children}</div></div>;
}

export function LifecycleNotice({ report }: { report: LifecyclePhase }) {
  const problem = report.blockers?.length || ["blocked", "failed"].includes(report.phase);
  const message = <>{report.message && <p>{report.message}</p>}
    {!!report.blockers?.length && <ul>{report.blockers.map((blocker, i) => <li key={i}>{blocker}</li>)}</ul>}
    {report.recovery && <p>{report.recovery}</p>}</>;
  if (!report.message && !report.blockers?.length && !report.recovery) return null;
  return problem ? <LifecycleProblem>{message}</LifecycleProblem> : <div className="notice info" role="status">{message}</div>;
}

export function LifecycleReview({ title, applyLabel, apply, canApply, close, busy, error, report, children }: {
  title: string;
  applyLabel: string;
  apply: (confirmation: string) => void;
  canApply: boolean;
  close: () => void;
  busy: boolean;
  error: string;
  report: LifecyclePhase;
  children: ReactNode;
}) {
  const [typed, setTyped] = useState("");
  const [expired, setExpired] = useState(false);
  useEffect(() => {
    if (!report.expiresAt) return;
    const deadline = Date.parse(report.expiresAt);
    const timer = window.setTimeout(() => setExpired(true), Math.max(0, deadline - Date.now()));
    return () => window.clearTimeout(timer);
  }, [report.expiresAt]);
  const confirmable = canApply && report.writable && report.phase === "reviewed" && !!report.reviewId && !!report.confirmation && !expired;
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (confirmable && typed === report.confirmation && !busy &&
        (!report.expiresAt || Date.now() < Date.parse(report.expiresAt))) apply(typed);
  };
  return <Drawer title={title} onClose={close} dismissible={!busy} footer={
    <div className="lifecycle-actions">
      <button type="button" disabled={busy} onClick={close}>Cancel</button>
      {confirmable && <button className="primary" type="submit" form="lifecycle-confirmation" disabled={busy || typed !== report.confirmation}>{applyLabel}</button>}
    </div>
  }>
    <LifecycleNotice report={report} />
    {children}
    {error && <LifecycleProblem>{error}</LifecycleProblem>}
    {expired && <LifecycleProblem>The review expired. Close it and request a new review.</LifecycleProblem>}
    {confirmable && <form id="lifecycle-confirmation" className="lifecycle-confirmation" onSubmit={submit}>
      {report.expiresAt && <p><Clock3 size={15} aria-hidden="true" /> Review expires {lifecycleTime(report.expiresAt)}.</p>}
      <label>Confirmation phrase
        <span>Type <code>{report.confirmation}</code> to approve this change.</span>
        <input value={typed} onChange={event => setTyped(event.target.value)} autoComplete="off" spellCheck={false} disabled={busy} />
      </label>
    </form>}
    {busy && <p role="status">Submitting and checking the operation…</p>}
  </Drawer>;
}

export function StepStatus({ state }: { state: string }) {
  const label = lifecyclePhase(state);
  const actual = ["blocked", "failed"].includes(state) ? "failure"
    : ["verified", "completed", "complete", "ready", "retained"].includes(state) ? "positive"
      : ["pending", "running", "rolling-out", "waiting-for-git"].includes(state) ? "pending"
        : "";
  return <span className={"lifecycle-state " + actual}><Status value={label} /></span>;
}

function StepRow({ step, select }: { step: StackStep; select?: (id: string) => void }) {
  return <li>
    <div>
      {step.componentId && select ? <button className="lifecycle-text-button" onClick={() => select(step.componentId!)}>{step.name}</button> : <strong>{step.name}</strong>}
      <small>{step.kind}</small>
      {step.message && <p>{step.message}</p>}
    </div>
    <div><StepStatus state={step.state} />{step.retained && step.state !== "retained" && <small>Retained</small>}</div>
  </li>;
}

export function StackSteps({ report, select }: { report: StackReport; select?: (id: string) => void }) {
  return <>
    <Warnings items={report.warnings ?? []} summary="Stack warnings" />
    {!!report.order?.length && <>
      <h3>Dependency order</h3>
      <ol className="lifecycle-order">{report.order.map((id, index) => <li key={id + index}>
        {report.draft?.components.find(c => c.id === id)?.name ?? id}
      </li>)}</ol>
    </>}
    {!!report.steps?.length && <>
      <h3>Resources</h3>
      <ul className="lifecycle-step-list">{report.steps.map((step, index) => <StepRow step={step} select={select} key={step.kind + "/" + step.name + "/" + index} />)}</ul>
    </>}
  </>;
}
