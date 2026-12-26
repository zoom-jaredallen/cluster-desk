import test from "node:test";
import assert from "node:assert/strict";
import "./compare-state.js";

const { start, update } = globalThis.imageStudy;
const run = (state, ...actions) => actions.reduce(update, state);
const draft = ["review", "create"];
const applied = [...draft, "checks", "merge", "flux"];
const blocked = () => run(start(), ...applied, "fail");

test("a moved branch invalidates review without inventing a Flux observation", () => {
  const state = run(start(), "1.9", "review", "move");
  assert.equal(state.stage, "stale");
  assert.notEqual(state.base, state.head);
  assert.equal(update(state, "create").pr, 0);
  assert.deepEqual(update(state, "cancel").live, start().live);
  const fresh = update(state, "refresh");
  assert.equal(fresh.target, "1.9");
  assert.equal(fresh.base, fresh.head);
  assert.equal(update(fresh, "create").pr, 0);
  assert.equal(run(fresh, ...draft).pr, 42);
});

test("Git, Flux, readiness and endpoint observations advance separately", () => {
  const merged = run(start(), ...draft, "checks", "merge");
  assert.equal(merged.source, "1.8");
  assert.deepEqual(merged.live, start().live);
  const pending = update(merged, "flux");
  assert.equal(pending.live.image, "1.8");
  assert.equal(pending.live.ready, null);
  assert.equal(update(pending, "endpoints").live.endpoints, null);
  const ready = update(pending, "ready");
  assert.equal(ready.live.ready, 3);
  assert.equal(ready.live.endpoints, null);
  assert.equal(update(ready, "endpoints").stage, "done");
});

test("a reverse draft cannot claim recovery or change to a third image", () => {
  const failure = blocked();
  assert.equal(failure.live.ready, 1);
  const reverse = update(failure, "revert");
  assert.equal(reverse.target, "1.7");
  for (const action of ["back", "cancel"]) assert.deepEqual(update(reverse, action), failure);
  assert.equal(update(reverse, "1.9").target, "1.7");
  const proposed = update(reverse, "create");
  assert.equal(proposed.pr, 43);
  assert.deepEqual(proposed.live, failure.live);
  const merged = run(proposed, "checks", "merge");
  assert.deepEqual(merged.live, failure.live);
  assert.equal(run(merged, "flux", "ready", "endpoints").live.image, "1.7");
});

test("new proposals must start from the last verified image", () => {
  const next = run(start(), "1.9", ...applied, "ready", "endpoints", "finish", "edit");
  assert.notEqual(next.target, next.live.image);
  assert.equal(next.live.image,"1.9");
  assert.equal(run(next, ...applied, "fail", "revert").target, "1.9");
});

test("leaving a stale revert preserves the current Git head and the failure", () => {
  const failure = blocked();
  const stale = run(failure, "revert", "move");
  const cancelled = update(stale, "cancel");
  assert.equal(cancelled.head, stale.head);
  assert.deepEqual(cancelled.live, failure.live);
  assert.equal(cancelled.stage, "failed");
  const retried = run(stale, "refresh", "create");
  assert.equal(retried.target, "1.7");
  assert.deepEqual(retried.live, failure.live);
});
