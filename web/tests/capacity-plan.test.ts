import test from "node:test";
import assert from "node:assert/strict";
import { capacityDraft, capacitySummary } from "../src/capacity-draft.ts";

test("capacity-plan converts selectors, claims and hard tolerations", () => {
  const draft = capacityDraft({
    replicas: "2", surge: "1", architecture: "amd64", cpu: "1", memory: "512Mi",
    selectors: "zone=east, example.com/pool=apps", claims: "data, logs",
    tolerations: "dedicated=lab:NoSchedule, gpu:NoExecute",
  });
  assert.equal(draft.replicas, 2);
  assert.equal(draft.surge, 1);
  assert.deepEqual(draft.selectors, { zone: "east", "example.com/pool": "apps" });
  assert.deepEqual(draft.claims, ["data", "logs"]);
  assert.deepEqual(draft.tolerations, [
    { key: "dedicated", operator: "Equal", value: "lab", effect: "NoSchedule" },
    { key: "gpu", operator: "Exists", effect: "NoExecute" },
  ]);
});

test("capacity-plan preserves inherited values and explicit zero", () => {
  const target = { kind: "Deployment" as const, name: "app", uid: "id" };
  assert.deepEqual(capacityDraft({}, target), { target });
  assert.deepEqual(capacityDraft({ replicas: "0", cpu: "0" }, target), {
    target, replicas: 0, requests: { cpu: "0" },
  });
  assert.throws(() => capacityDraft({ selectors: "zone=one,zone=two" }), /selector/i);
  assert.throws(() => capacityDraft({ tolerations: "pool:other" }), /effect/i);
  assert.throws(() => capacityDraft({ replicas: "1.4" }), /replicas/i);
});

test("capacity-plan does not assure placement or report a partial read as zero free", () => {
  assert.match(capacitySummary({ outcome: "unknown", placed: 0, additional: 1 }), /incomplete/i);
  assert.match(capacitySummary({ outcome: "blocked", placed: 2, additional: 3 }), /2 of 3/);
  assert.match(capacitySummary({ outcome: "estimated", placed: 2, additional: 2 }), /estimate/i);
});
