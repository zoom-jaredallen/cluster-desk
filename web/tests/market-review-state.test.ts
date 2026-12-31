import test from "node:test";
import assert from "node:assert/strict";
import { installationAttempt, definitiveRejection, reviewState, validReview, transition } from "../src/market-review-state.ts";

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

const draft = {
  name: "jellyfin",
  package: { digest: "sha256:original" },
  answers: { data: { name: "media", uid: "pvc-1" } },
};
const body = { intent: draft, planDigest: "plan", reviewToken: "token", idempotencyKey: "first" };
const operation = { id: "install-1" };
const setup = {
  ns: "lab", draft, plan, tick: 0, error: "", phase: { kind: "setup" },
};
const reviewed = () => transition(
  transition(setup, { type: "preview" }),
  { type: "reviewed", review },
);

test("changing a package or namespace invalidates the reviewed plan and ignores a late review", () => {
  const edited = transition(reviewed(), {
    type: "edit",
    draft: { ...draft, package: { digest: "sha256:changed" } },
    authored: "replicas: 2",
    changed: true,
  });
  assert.equal(edited.phase.kind, "setup");
  assert.equal(edited.plan, undefined);
  assert.equal(edited.authored, "replicas: 2");
  assert.equal(transition(edited, { type: "reviewed", review }), edited);
  assert.equal(transition(edited, { type: "confirm", body }), edited);
  const moved = transition({ ...setup, recover: "old" }, {
    type: "edit", ns: "other", draft: { ...draft, answers: {} }, changed: false,
  });
  assert.equal(moved.ns, "other");
  assert.equal(moved.plan, undefined);
  assert.equal(moved.recover, undefined);
});

test("expiry invalidates a review but cannot interrupt or duplicate an in-flight confirmation", () => {
  const state = reviewed();
  const expired = transition(state, { type: "expire" });
  assert.equal(expired.phase.kind, "setup");
  assert.equal(expired.plan, undefined);
  assert.equal(expired.tick, 1);
  const sent = transition(state, { type: "confirm", body });
  assert.equal(sent.phase.kind, "confirming");
  for (const event of [{ type: "confirm", body }, { type: "expire" }, { type: "back" }, { type: "refresh" }])
    assert.equal(transition(sent, event), sent);
  const rejected = transition(sent, { type: "failed", error: "stale" });
  assert.equal(rejected.phase.kind, "setup");
  assert.equal(rejected.plan, undefined);
});

test("lost confirmations keep the same body on user checks and recovery retains the original claim", () => {
  const sent = transition(reviewed(), { type: "confirm", body });
  const unknown = transition(sent, { type: "unknown" });
  assert.equal(unknown.phase.kind, "unknown");
  assert.equal(unknown.phase.body, body);
  assert.equal(transition(unknown, { type: "preview" }), unknown);
  const check = transition(unknown, { type: "check" });
  assert.equal(check.phase.kind, "checking");
  assert.equal(check.phase.body, body);
  assert.equal(transition(check, { type: "unknown" }).phase.body, body);
  const accepted = transition(check, { type: "accepted", operation });
  assert.equal(accepted.phase.kind, "operation");
  const recovery = transition(accepted, { type: "recover" });
  assert.equal(recovery.recover, operation.id);
  assert.equal(recovery.phase.kind, "setup");
  assert.equal(recovery.plan, undefined);
  assert.equal(recovery.draft.answers.data.uid, "pvc-1");
});

test("preparation invalidates old plans and late claim adoption never overwrites newer edits", () => {
  const preparing = transition(setup, { type: "provision" });
  assert.equal(transition(preparing, { type: "provision" }), preparing);
  const prepared = transition(preparing, { type: "prepared" });
  assert.equal(prepared.tick, 1);
  assert.equal(prepared.plan, undefined);
  const adopted = { ...draft, answers: { data: { name: "replacement", uid: "pvc-2" } } };
  const event = { type: "adopt", expected: draft, draft: adopted };
  assert.equal(transition(prepared, event).draft, adopted);
  const edited = transition(prepared, { type: "edit", draft: { ...draft }, changed: true });
  assert.equal(transition(edited, event), edited);
});

test("a lost confirmation retains its original body after expiry and a conflicting reply", () => {
  const phase = { kind: "review", review };
  const intent = { name: "notes" };
  const attempt = installationAttempt(phase, intent, ticket, "plan", undefined, now);
  assert.match(attempt.body.idempotencyKey, /^[a-f0-9]{32}$/);
  assert.equal(attempt.replay, false);
  for (const other of [undefined, { ...ticket, reviewToken: "different" }])
    assert.equal(installationAttempt(phase, intent, other, "plan", undefined, now), undefined);
  assert.equal(installationAttempt(phase, intent, ticket, "plan", undefined, now + 1000), undefined);
  const pending = { kind: "unknown", body: attempt.body };
  const check = installationAttempt(pending, {name: "other"}, undefined, undefined, undefined, now + 2000);
  assert.equal(check.body, attempt.body);
  assert.equal(check.replay, true);
  for (const status of [400, 403, 409, 422]) {
    assert.equal(definitiveRejection(false, status), true);
    assert.equal(definitiveRejection(true, status), false);
  }
  for (const status of [401, 429, 500, 503]) assert.equal(definitiveRejection(false, status), false);
});
