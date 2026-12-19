import type { ApplicationAssessment, ApplicationReview } from "./api/generated";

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
