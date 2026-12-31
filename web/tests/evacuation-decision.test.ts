import test from "node:test";
import assert from "node:assert/strict";
import { evacuationDecision, evacuationEvidence, reviewedWorker, workerSubmission } from "../src/evacuation-decision.ts";
import type { EvacuationPreview, EvacuationRun } from "../src/api/generated.ts";

const worker = { name: "node", uid: "new" };
const preview: EvacuationPreview = {
  node: "node", uid: "new", revision: "1", observedAt: "", cordoned: false, coverage: "complete",
  eligible: true, writesEnabled: true, findings: [], groups: [], candidates: [],
};
const run: EvacuationRun = {
  node: "node", uid: "new", owner: "fixture", id: "run", originallyCordoned: false,
  cordonOwned: true, status: "ready-for-maintenance", nextAction: "", updatedAt: "", observedAt: "",
  steps: [], findings: [],
};
function decide(p: EvacuationPreview, active?: EvacuationRun, last?: EvacuationRun) {
  const id = p.activeRunId || "";
  return evacuationDecision(worker.name, id, p, evacuationEvidence(worker, id, p, active, last));
}

test("start requires fresh full coverage and the same worker", () => {
  assert.equal(decide(preview).action, "start");
  for (const change of [{ uid: "old" }, { coverage: "partial" as const }, { eligible: false }, { writesEnabled: false }, { activeRunId: "missing" }])
    assert.equal(decide({ ...preview, ...change }).action, undefined);
});

test("old identities and missing evidence never clear a worker for maintenance", () => {
  const p = { ...preview, activeRunId: run.id, cordoned: true };
  assert.equal(decide(p, run).action, "return-to-service");
  for (const change of [{ uid: "old" }, { id: "other" }, { node: "other" }]) {
    const result = decide(p, { ...run, ...change });
    assert.equal(result.safe, false);
    assert.equal(result.action, undefined);
  }
  assert.equal(decide(p, { ...run, originallyCordoned: true }).action, undefined);
  assert.equal(decide({ ...p, coverage: "partial" }, run).safe, false);
  assert.equal(decide(preview, undefined, { ...run, status: "returned", uid: "old" }).done, false);
});

test("typed worker confirmation belongs to one action and run", () => {
  const request = { node: "node", uid: "new", action: "stop" as const, requestId: "id", runId: "run" };
  const review = { ...request, owner: "owner", eligible: true, impact: "", recovery: "", findings: [],
    confirm: { name: "node", token: "fixture", expires: 100 } };
  assert.ok(reviewedWorker(request, review));
  for (const mismatch of [{ uid: "old" }, { action: "resume" as const }, { runId: "other" },
    { confirm: { ...review.confirm, token: "" } }, { confirm: { ...review.confirm, name: "other" } }])
    assert.equal(reviewedWorker(request, { ...review, ...mismatch }), false);
});

test("apply keeps the reviewed id and rejects changed workers, actions, names and runs", () => {
  const draft = { ...worker, action: "stop" as const, id: "run", typed: "node", apply: false, nextID: () => "one" };
  const request = workerSubmission(draft)!;
  const confirm = { name: "node", token: "fixture", expires: 100 };
  const result = { ...request, owner: "owner", eligible: true, impact: "", recovery: "", findings: [], confirm };
  const input = { ...draft, apply: true, review: { request, result }, nextID: () => assert.fail("regenerated id") };
  assert.deepEqual(workerSubmission(input), { ...request, confirm });
  for (const change of [{ uid: "old" }, { action: "resume" as const }, { id: "other" }, { typed: "" }, { review: undefined }])
    assert.equal(workerSubmission({ ...input, ...change }), undefined);
  assert.equal(workerSubmission({ ...draft, previous: run, action: "resume" }), undefined);
});
