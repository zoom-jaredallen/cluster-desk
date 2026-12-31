import type {
  ApplicationAssessment,
  ApplicationConfirmation,
  ApplicationIntent,
  ApplicationOperation,
  ApplicationReview,
} from "./api/generated";

type Plan = { key: string; result?: ApplicationAssessment; error?: string };
export type DraftReview = { key: string; result: ApplicationReview };

export function validReview(
  ticket: ApplicationReview,
  digest: string | undefined,
  recover: string | undefined,
  now: number,
) {
  return (
    !!digest &&
    ticket.assessment.state === "eligible" &&
    ticket.assessment.planDigest === digest &&
    !!ticket.reviewToken &&
    ticket.recoverOperation === recover &&
    Date.parse(ticket.expiresAt) > now
  );
}

// The same digest can recur after a refresh. Bind both replies to the draft
// that requested them, including its namespace and refresh generation.
export function reviewState(
  key: string,
  complete: boolean,
  plan: Plan | undefined,
  review: DraftReview | undefined,
  recover: string | undefined,
  now: number,
) {
  const assessment = plan?.key === key && complete ? plan.result : undefined;
  const eligible = assessment?.state === "eligible" && !!assessment.planDigest;
  const current =
    eligible &&
    review?.key === key &&
    validReview(review.result, assessment.planDigest, recover, now)
      ? review.result
      : undefined;
  return { assessment, eligible, current };
}

type InstallPhase =
  | { kind: "setup" | "provisioning" | "previewing" }
  | { kind: "review"; review: DraftReview }
  | { kind: "confirming"; review: DraftReview; body: ApplicationConfirmation }
  | { kind: "unknown" | "checking"; body: ApplicationConfirmation }
  | { kind: "operation"; operation: ApplicationOperation };

export type InstallState = {
  ns: string;
  draft: ApplicationIntent;
  authored?: string;
  recover?: string;
  tick: number;
  plan?: Plan;
  error: string;
  phase: InstallPhase;
};

export type InstallEvent =
  | { type: "edit"; ns?: string; draft: ApplicationIntent; authored?: string; changed: boolean }
  | { type: "adopt"; expected: ApplicationIntent; draft: ApplicationIntent }
  | { type: "assessed"; plan: Plan }
  | { type: "refresh" | "provision" | "prepared" | "preview" | "back" | "expire" }
  | { type: "reviewed"; review: DraftReview }
  | { type: "failed"; error: string }
  | { type: "confirm"; body: ApplicationConfirmation }
  | { type: "unknown" | "check" | "recover" }
  | { type: "accepted"; operation: ApplicationOperation };

function replan(state: InstallState, error = ""): InstallState {
  return { ...state, phase: { kind: "setup" }, tick: state.tick + 1, plan: undefined, error };
}

// The only path out of uncertainty is to check the original request. Neither
// expiry nor a late inventory refresh may unlock another confirmation.
export function transition(state: InstallState, event: InstallEvent): InstallState {
  const { phase } = state;
  switch (event.type) {
    case "edit":
      if (phase.kind !== "setup" && phase.kind !== "review") return state;
      return {
        ...state,
        phase: { kind: "setup" },
        draft: event.draft,
        authored: event.authored,
        ns: event.ns ?? state.ns,
        recover: event.ns === undefined ? state.recover : undefined,
        plan: event.changed || event.ns !== undefined ? undefined : state.plan,
        error: "",
      };
    case "adopt":
      return phase.kind === "setup" && state.draft === event.expected
        ? { ...state, draft: event.draft, plan: undefined }
        : state;
    case "assessed":
      return phase.kind === "setup" ? { ...state, plan: event.plan } : state;
    case "refresh":
      return phase.kind === "setup" ? replan(state) : state;
    case "provision":
      return phase.kind === "setup"
        ? { ...state, phase: { kind: "provisioning" }, error: "" }
        : state;
    case "prepared":
      return phase.kind === "provisioning" ? replan(state) : state;
    case "preview":
      return phase.kind === "setup" && state.plan?.result?.state === "eligible"
        ? { ...state, phase: { kind: "previewing" }, error: "" }
        : state;
    case "reviewed":
      return phase.kind === "previewing"
        ? { ...state, phase: { kind: "review", review: event.review } }
        : state;
    case "back":
      return phase.kind === "review" ? { ...state, phase: { kind: "setup" } } : state;
    case "expire":
      return phase.kind === "review"
        ? replan(state, "Review expired or inputs changed. Check settings again.")
        : state;
    case "failed":
      return phase.kind === "confirming" || phase.kind === "provisioning" || phase.kind === "previewing"
        ? replan(state, event.error)
        : state;
    case "confirm":
      return phase.kind === "review"
        ? { ...state, phase: { kind: "confirming", review: phase.review, body: event.body } }
        : state;
    case "unknown":
      return phase.kind === "confirming" || phase.kind === "checking"
        ? {
            ...state, phase: { kind: "unknown", body: phase.body },
            error: "The outcome is unknown. Retry with the same request ID or inspect History.",
          }
        : state;
    case "check":
      return phase.kind === "unknown"
        ? { ...state, phase: { kind: "checking", body: phase.body } }
        : state;
    case "accepted":
      return phase.kind === "confirming" || phase.kind === "checking"
        ? { ...state, phase: { kind: "operation", operation: event.operation }, error: "" }
        : state;
    case "recover":
      return phase.kind === "operation"
        ? replan({ ...state, recover: phase.operation.id })
        : state;
  }
}

// A lost acknowledgement may only be checked with the original request,
// even if the review has expired or the draft has subsequently refreshed.
export function installationAttempt(
  phase: InstallPhase, intent: ApplicationIntent, current: ApplicationReview | undefined,
  planDigest: string | undefined, recover: string | undefined, now: number,
): { replay: boolean; body: ApplicationConfirmation } | undefined {
  if (phase.kind === "unknown") return { replay: true, body: phase.body };
  if (phase.kind !== "review" || !current || !planDigest || current !== phase.review.result ||
      !validReview(current, planDigest, recover, now)) return;
  return {
    replay: false,
    body: {
      intent,
      planDigest,
      reviewToken: current.reviewToken,
      confirmationName: intent.name,
      idempotencyKey: Array.from(
        crypto.getRandomValues(new Uint8Array(16)), (x) => x.toString(16).padStart(2, "0"),
      ).join(""),
      recoverOperation: recover,
    },
  };
}

export function definitiveRejection(replay: boolean, status: number) {
  return !replay && [400, 403, 409, 422].includes(status);
}
