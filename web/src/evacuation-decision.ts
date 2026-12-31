import type { EvacuationPreview, EvacuationRun, EvacuationRequest, EvacuationReview } from "./api/generated";

type Worker = { name: string; uid: string };

export function reviewedWorker(request: EvacuationRequest, result: EvacuationReview) {
  return result.node === request.node && result.uid === request.uid &&
    result.action === request.action && result.runId === request.runId &&
    (!result.confirm || (result.confirm.name === request.node && !!result.confirm.token));
}

export function evacuationEvidence(
  { name, uid }: Worker, id: string, p?: EvacuationPreview, current?: EvacuationRun, lastReturn?: EvacuationRun,
) {
  // An active journal can outlive the source Node. Never display another
  // identity's evacuation as evidence about the worker currently open.
  const previous =
    p?.activeRunId &&
    current?.id === p.activeRunId &&
    (current.uid !== uid || current.node !== name)
      ? current
      : undefined;
  const run = previous ? undefined : current;
  // A returned run is historical evidence. Only a fresh preflight can say
  // whether the same worker is still accepting workloads.
  const returned = !id && lastReturn?.uid === uid && lastReturn.node === name ? lastReturn : undefined;
  const history = run ?? returned;
  const mismatch = !!(
    (p && (p.uid !== uid || p.node !== name)) ||
    (run && (run.uid !== uid || run.node !== name || run.id !== id))
  );
  return { previous, run, returned, history, mismatch };
}

function nextAction(
  p: EvacuationPreview | undefined, run: EvacuationRun | undefined,
  canStart: boolean, safe: boolean, waiting: boolean,
): EvacuationRequest["action"] | undefined {
  if (!p?.writesEnabled || run?.status === "returned") return;
  if (!run) return canStart ? "start" : undefined;
  if (waiting && run.status !== "stopped") return;
  if (run.status !== "ready-for-maintenance") return "resume";
  if (safe && run.cordonOwned && !run.originallyCordoned) return "return-to-service";
}

export function evacuationDecision(
  name: string, id: string, p: EvacuationPreview | undefined, evidence: ReturnType<typeof evacuationEvidence>,
) {
  const { run, history, returned, mismatch, previous } = evidence;
  const waiting = run?.steps.some(step => step.status === "waiting-for-storage");
  const drained = run?.status === "ready-for-maintenance";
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
  const canRelease = mayRelease(p, run);
  const canStop = !!(p?.writesEnabled && run && !stopped && !done && !drained);
  const action = nextAction(p, run, !!canStart, !!safe, !!waiting);
  const { lead, summary } = maintenanceMessage(name, p, run, history, {
    done, stopped, safe: !!safe, canStart: !!canStart, waiting: !!waiting,
  });
  const available = !mismatch && !previous && !!p && (!id || !!run);
  return {
    waiting, stopped, done, safe: available && !!safe, canStart: available && !!canStart,
    action: available ? action : undefined, canRelease: available && canRelease,
    canStop: available && canStop, lead, summary, available,
  };
}

function mayRelease(p?: EvacuationPreview, run?: EvacuationRun) {
  return !!(run?.status === "stopped" && p?.writesEnabled && run.cordonOwned &&
    !run.originallyCordoned && p.cordoned && !run.steps.some(step => step.status.startsWith("waiting-")));
}

function maintenanceMessage(
  name: string, p: EvacuationPreview | undefined, run: EvacuationRun | undefined,
  history: EvacuationRun | undefined,
  { done, stopped, safe, canStart, waiting }: {
    done: boolean; stopped: boolean; safe: boolean; canStart: boolean; waiting: boolean;
  },
) {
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
  return { lead, summary };
}

type Action = EvacuationRequest["action"];
export type WorkerReview = { request: EvacuationRequest; result: EvacuationReview };

export function workerSubmission(input: Worker & {
  action: Action;
  id: string;
  previous?: EvacuationRun;
  review?: WorkerReview;
  apply: boolean;
  typed: string;
  nextID: () => string;
}): EvacuationRequest | undefined {
  const { previous, action, apply, review, typed, id } = input;
  if (previous && action !== "stop") return;
  const node = previous?.node ?? input.name;
  const uid = previous?.uid ?? input.uid;
  if (!apply) return { action, node, uid, requestId: input.nextID(), runId: id || undefined };
  if (!review?.result.confirm || !reviewedWorker(review.request, review.result)) return;
  const { request, result } = review;
  if (request.action !== action || request.node !== node || request.uid !== uid ||
      request.runId !== (id || undefined) || typed !== node) return;
  return { ...request, confirm: result.confirm };
}

export function maintenanceVerb(action?: Action, cordoned?: boolean) {
  switch (action) {
    case "start": return cordoned ? "Start evacuation" : "Cordon and evacuate";
    case "stop": return "Stop evacuation";
    case "return-to-service": return "Return to service";
    default: return "Resume checks";
  }
}

export function workerOutcome(request: EvacuationRequest, response: EvacuationReview | EvacuationRun, apply: boolean) {
  const mismatch = "Unexpected worker response. Refresh the worker.";
  if (response.node !== request.node || response.uid !== request.uid) throw Error(mismatch);
  if ("action" in response && !apply) {
    if (!reviewedWorker(request, response)) throw Error(mismatch);
    return { kind: "review", result: response } as const;
  }
  if ("steps" in response && apply && response.id && (!request.runId || response.id === request.runId))
    return { kind: "run", run: response } as const;
  throw Error("Unexpected response. Check the existing run before continuing.");
}
