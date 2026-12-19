import test from "node:test";
import assert from "node:assert/strict";
import { reviewState, validReview } from "../src/market-review-state.ts";

const key = JSON.stringify(["lab", "intent", 3, 0]);
const now = Date.parse("2026-01-01T00:00:00Z");
const assessment = { state: "eligible", planDigest: "plan" };
const plan = { key, result: assessment };
const ticket = {
  assessment,
  reviewToken: "token",
  expiresAt: new Date(now + 1000).toISOString(),
};
const review = { key, result: ticket };

test("a late Marketplace plan or review cannot authorize a different draft", () => {
  assert.equal(
    reviewState(key, true, plan, review, undefined, now).current,
    ticket,
  );
  for (const other of [
    ["other", "intent", 3, 0],
    ["lab", "edited", 3, 0],
    ["lab", "intent", 4, 0],
    ["lab", "intent", 3, 1],
  ]) {
    const changed = JSON.stringify(other);
    assert.equal(
      reviewState(changed, true, plan, review, undefined, now).eligible,
      false,
    );
    assert.equal(
      reviewState(
        changed,
        true,
        { ...plan, key: changed },
        review,
        undefined,
        now,
      ).current,
      undefined,
    );
  }
  assert.equal(
    reviewState(key, false, plan, review, undefined, now).current,
    undefined,
  );
});

test("confirmation needs a current ticket for the reviewed plan and recovery operation", () => {
  assert.equal(validReview(ticket, "plan", undefined, now + 1000), false);
  assert.equal(validReview(ticket, "new", undefined, now), false);
  assert.equal(validReview(ticket, "plan", "retry", now), false);
  assert.equal(
    validReview({ ...ticket, recoverOperation: "retry" }, "plan", "retry", now),
    true,
  );
  for (const change of [
    { expiresAt: "invalid" },
    { reviewToken: "" },
    { assessment: { ...assessment, state: "blocked" } },
  ]) {
    assert.equal(
      validReview({ ...ticket, ...change }, "plan", undefined, now),
      false,
    );
  }
});
