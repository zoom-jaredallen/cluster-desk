import { test } from "node:test";
import assert from "node:assert/strict";
import { mergeInventory, mergeWorkloads } from "../src/use-inventory-events.ts";

test("partial storage reads replace usage and retain compute, warnings force reconciliation", () => {
  const old = { disks: [], nodes: [], vms: [], warnings: [], boundStorage: [] };
  const next = { disks: [], nodes: [], vms: [], warnings: [] };
  const result = mergeInventory(old, next, "disks");
  assert.equal(result?.boundStorage, undefined);
  assert.equal(result?.nodes, old.nodes);
  assert.equal(result?.disks, next.disks);
  assert.equal(mergeInventory(old, { ...next, warnings: ["access denied"] }, "disks"), undefined);
});

test("kind updates handle deletions without dropping unrelated workloads", () => {
  const pod = { name: "a", namespace: "lab", kind: "Pod", status: "", detail: "", fields: {} };
  const old = { module: "workloads", items: [pod, { ...pod, kind: "Job" }], warnings: [] };
  const empty = { ...old, items: [] };
  assert.deepEqual(mergeWorkloads(old, empty, "Job")?.items, [pod]);
  assert.equal(mergeWorkloads(old, old, "Job"), undefined);
});
