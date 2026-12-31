import type { ApplicationAssessment, ApplicationIntent, ApplicationOperation, ApplicationReview } from "./api/generated";
import { request, ResponseError, samePin } from "./market-intent";
import {
  definitiveRejection, installationAttempt, validReview, type InstallEvent, type InstallState,
} from "./market-review-state";

export const message = (e: unknown) =>
  e instanceof Error ? e.message : "Request unavailable.";

type Submission = {
  lock: { current: boolean };
  dispatch: (event: InstallEvent) => void;
  phase: InstallState["phase"];
  eligible: boolean;
  assessment?: ApplicationAssessment;
  current?: ApplicationReview;
  intent: ApplicationIntent;
  url: string;
  key: string;
  ns: string;
  recover?: string;
  remember: (op: ApplicationOperation) => void;
};

// Provision, preview and confirmation share one synchronous lock. The reducer
// guards the longer interval between dispatch and the next committed render.
export function installationActions({
  lock, dispatch, phase, eligible, assessment, current, intent, url, key, ns, recover, remember,
}: Submission) {
  function stale(e: unknown) {
    dispatch({ type: "failed", error: message(e) });
  }
  async function preview() {
    if (lock.current || phase.kind !== "setup" || !eligible || !assessment?.planDigest) return;
    lock.current = true;
    dispatch({ type: "preview" });
    try {
      const next = await request<ApplicationReview>(url + "/review", {
        intent,
        planDigest: assessment.planDigest,
        recoverOperation: recover,
      });
      if (!validReview(next, assessment.planDigest, recover, Date.now()))
        throw Error("The plan changed. Review it again.");
      dispatch({ type: "reviewed", review: { key, result: next } });
    } catch (e) {
      stale(e);
    } finally {
      lock.current = false;
    }
  }
  async function confirm() {
    if (lock.current || (phase.kind !== "review" && phase.kind !== "unknown")) return;
    const attempt = installationAttempt(phase, intent, current, assessment?.planDigest, recover, Date.now());
    if (!attempt) {
      dispatch({ type: "expire" });
      return;
    }
    const { replay, body } = attempt;
    lock.current = true;
    dispatch(replay ? { type: "check" } : { type: "confirm", body });
    try {
      const accepted = await request<ApplicationOperation>(
        url + "/confirm",
        body,
      );
      if (
        accepted.namespace !== ns ||
        accepted.name !== body.intent.name ||
        accepted.profile !== body.intent.profile ||
        !samePin(accepted.package, body.intent.package) ||
        accepted.planDigest !== body.planDigest ||
        !accepted.id
      )
        throw Error("Check installation history for the accepted operation.");
      remember(accepted);
      dispatch({ type: "accepted", operation: accepted });
    } catch (e) {
      if (
        e instanceof ResponseError && definitiveRejection(replay, e.status)
      )
        stale(e);
      else dispatch({ type: "unknown" });
    } finally {
      lock.current = false;
    }
  }
  return { preview, confirm, stale };
}
