import assert from "node:assert/strict";
import { test } from "node:test";
import { initialSettings, settingsSnapshot, transition, type SettingsState, type SettingsEvent, type SettingsEffect } from "../src/settings-workflow.ts";

const policy = {
  revision: "one", activityDays: 90, taskDays: 30, backupDays: 7,
  scheduled: false, schedule: "0 2 * * *",
};
const draft = { ...policy, activityDays: 84 };
const review = {
  ticket: "one-use", created: "2026-12-06T00:00:00Z", policy,
  profiles: 1, tasks: 2, activity: 3,
};
const save = { type: "save", revision: policy.revision } as const;
const apply = { type: "apply", ticket: review.ticket } as const;

function step(
  before: SettingsState, event: SettingsEvent, phase: SettingsState["phase"],
  effect?: SettingsEffect["type"],
) {
  const result = transition(before, event);
  assert.equal(result.state.phase, phase, event.type);
  assert.deepEqual(result.effect ? [result.effect.type] : [], effect ? [effect] : [], event.type);
  return result.state;
}

const editing = () => step(initialSettings, { type: "edit", draft }, "idle");
const submit = () => step(editing(), save, "submitting", "save");
const lose = (state: SettingsState) => step(state,
  { type: "failed", id: state.id, error: "TimeoutError" }, "checking", "read");
const verify = () => {
  const pending = step(initialSettings, { type: "review" }, "submitting", "review");
  return step(pending, { type: "reviewed", id: pending.id, review }, "reviewed");
};

for (const [phase, actual] of [
  ["matched", { ...draft, revision: "two" }],
  ["unchanged", policy],
  ["conflict", { ...policy, revision: "two" }],
] as const) {
  test("lost policy reply and failed readback then " + phase, () => {
    const saving = submit();
    step(saving, save, "submitting");
    const checking = lose(saving);
    step(checking, save, "checking");
    const unknown = step(checking, { type: "read", id: checking.id }, "unknown");
    step(unknown, save, "unknown");
    const retry = step(unknown, { type: "retry" }, "checking", "read");
    step(retry, { type: "read", id: checking.id, policy: draft }, "checking");
    const resolved = step(retry, { type: "read", id: retry.id, policy: actual }, phase);
    assert.equal(resolved.draft, phase === "matched" ? undefined : draft);
    if (phase === "unchanged") step(resolved, save, "submitting", "save");
    if (phase === "conflict") step(resolved, { type: "save", revision: actual.revision }, "conflict");
  });
}

for (const reply of ["acknowledged", "lost"] as const) {
  test("later edits use the confirmed revision when the reply is " + reply + "", () => {
    const later = { ...draft, activityDays: 75 };
    const saving = step(submit(), { type: "edit", draft: later }, "submitting");
    const confirmed = { ...draft, revision: "two" };
    const pending = reply === "lost" ? lose(saving) : saving;
    const saved = reply === "lost"
      ? step(pending, { type: "read", id: pending.id, policy: confirmed }, "matched")
      : step(pending, { type: "saved", id: pending.id, policy: confirmed }, "saved", "refresh");
    assert.deepEqual(saved.draft, { ...later, revision: "two" });
    step(saved, save, saved.phase);
    const explicit = transition(saved, { type: "save", revision: "two" });
    assert.deepEqual(explicit.effect, { type: "save", policy: { ...later, revision: "two" } });
  });
}

test("a divergent policy never silently rebases newer edits", () => {
  const later = { ...draft, activityDays: 75 };
  const saving = step(submit(), { type: "edit", draft: later }, "submitting");
  const other = { ...draft, taskDays: 27, revision: "two" };
  const pending = step(saving, { type: "saved", id: saving.id, policy: other }, "checking", "read");
  const conflict = step(pending, { type: "read", id: pending.id, policy: other }, "conflict");
  assert.deepEqual(conflict.draft, later);
  step(conflict, { type: "save", revision: "two" }, "conflict");
});

test("wrong revision and HTTP 409 never replay a policy write", () => {
  step(editing(), { type: "save", revision: "new" }, "idle");
  const saving = submit();
  const rejected = step(saving, { type: "failed", id: saving.id, status: 409, error: "Settings changed" }, "checking", "read");
  assert.equal(rejected.draft, draft);
  assert.equal(rejected.error, "Settings changed");
  step(rejected, save, "checking");
  step(rejected, { type: "saved", id: saving.id, policy: draft }, "checking");
  const failed = step(rejected, { type: "read", id: rejected.id }, "unknown");
  step(failed, save, "unknown");
  const retry = step(failed, { type: "retry" }, "checking", "read");
  const current = { ...policy, revision: "two" };
  const resolved = step(retry, { type: "read", id: retry.id, policy: current }, "conflict");
  assert.equal(resolved.draft, draft);
  assert.equal(resolved.error, "Settings changed");
  step(resolved, { type: "save", revision: "two" }, "conflict");
});

test("backup loss checks local history while an acknowledged backup refreshes once", () => {
  const backup = { type: "backup", remote: true } as const;
  const creating = step(initialSettings, backup, "submitting", "backup");
  step(creating, backup, "submitting");
  step(creating, { type: "done", id: creating.id }, "created", "refresh");
  const checking = step(creating, { type: "failed", status: 503, id: creating.id, error: "Unavailable" }, "checking", "read");
  step(checking, backup, "checking");
  const result = step(checking, { type: "read", id: checking.id, policy }, "history");
  assert.match(result.error!, /local history/);
});

test("a failed review grants no ticket and changing the archive discards an existing one", () => {
  const pending = step(initialSettings, { type: "review" }, "submitting", "review");
  const failed = step(pending, { type: "failed", id: pending.id, error: "TimeoutError" }, "rejected");
  step(failed, apply, "rejected");
  const changed = step(verify(), { type: "reset" }, "idle");
  step(changed, apply, "idle");
});

test("consume a ticket once, including on HTTP 409 and lost restore reply", () => {
  const ready = verify();
  step(ready, { type: "apply", ticket: "other" }, "reviewed");
  const applying = step(ready, apply, "submitting", "apply");
  assert.equal(applying.review, undefined);
  step(applying, apply, "submitting");
  const rejected = step(applying, { type: "failed", id: applying.id, error: "Expired", status: 409 }, "rejected");
  step(rejected, apply, "rejected");
  const checking = lose(applying);
  const unknown = step(checking, { type: "read", id: checking.id }, "unknown");
  step(unknown, { type: "review" }, "unknown");
  const observed = step(unknown, { type: "read", id: checking.id, policy }, "restoreUnknown");
  step(observed, apply, "restoreUnknown");
  step(observed, { type: "review" }, "submitting", "review");
  const restored = step(applying, { type: "done", id: applying.id, message: "Restored" }, "restored", "reload");
  step(restored, { type: "done", id: applying.id }, "restored");
});

test("logout retires reviews, submissions and late replies without a reload", () => {
  const ready = verify();
  const pending = step(ready, apply, "submitting", "apply");
  for (const state of [ready, pending, lose(pending), submit()]) {
    const gone = step(state, { type: "logout" }, "retired");
    assert.equal(gone.review, undefined);
    assert.equal(gone.draft, undefined);
    step(gone, { type: "done", id: state.id }, "retired");
    step(gone, { type: "reviewed", id: state.id, review }, "retired");
    step(gone, { type: "read", id: state.id, policy }, "retired");
    step(gone, apply, "retired");
  }
});

test("closing a draft during readback still resolves and unlocks settings", () => {
  const closed = step(lose(submit()), { type: "reset" }, "checking");
  const refreshed = step(closed, { type: "read", id: closed.id, policy }, "unchanged");
  assert.equal(refreshed.draft, undefined);
  assert.match(refreshed.error!, /refreshed policy/);
  step(refreshed, { type: "integrity" }, "submitting", "integrity");
});

test("unrelated results cannot issue tickets or settle another operation", () => {
  const pending = step(initialSettings, { type: "review" }, "submitting", "review");
  const first = step(pending, { type: "failed", id: pending.id, status: 400, error: "Invalid" }, "rejected");
  const second = step(first, { type: "review" }, "submitting", "review");
  step(second, { type: "reviewed", id: pending.id, review }, "submitting");
  step(second, { type: "done", id: second.id }, "submitting");
  const check = step(initialSettings, { type: "integrity" }, "submitting", "integrity");
  step(check, { type: "reviewed", id: check.id, review }, "submitting");
  const checked = step(check, { type: "done", id: check.id, message: "OK" }, "checked", "refresh");
  assert.equal(checked.notice, "OK");
});

test("an HTTP request timeout also requires a fresh read", () => {
  const pending = submit();
  step(pending, { type: "failed", id: pending.id, status: 408, error: "Request timeout" }, "checking", "read");
});

test("authorization denial discards a settings snapshot even if a retry fails", () => {
  const cached = {
    policy, driver: "bbolt", schema: "1", bytes: 100, backups: [], keyReady: true,
    profiles: 1, tasks: 2, activity: 3, lastBackup: "", backupError: "",
  };
  assert.equal(settingsSnapshot({ status: 503 }, cached), cached);
  for (const status of [401, 403]) {
    const denied = settingsSnapshot({ status }, cached);
    assert.equal(denied, undefined);
    assert.equal(settingsSnapshot({}, denied), undefined);
    assert.equal(settingsSnapshot({ status: 503 }, denied), undefined);
    const fresh = { ...cached, policy: { ...policy, revision: "three" } };
    assert.equal(settingsSnapshot({ status: 200, data: fresh }, denied), fresh);
  }
});
