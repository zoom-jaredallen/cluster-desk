import test from "node:test";
import assert from "node:assert/strict";
import { shouldReadInventory } from "../src/console-reads.ts";

const standard = {
  enabled: true, observePage: false, storagePage: false, platform: false, optional: false,
};

test("only active inventory consumers request the snapshot and event stream", () => {
  for (const page of ["dashboard", "vms", "disks"] as const)
    assert.equal(shouldReadInventory(page, standard), true, page);
  for (const page of [
    "activity", "settings", "marketplace", "apps", "favourites", "recent", "namespaces", "security-groups",
  ] as const) assert.equal(shouldReadInventory(page, standard), false, page);
  for (const override of [
    { enabled: false }, { observePage: true }, { storagePage: true }, { optional: true },
    { platform: true }, { operations: false }, { networking: false },
  ]) {
    assert.equal(shouldReadInventory("dashboard", { ...standard, ...override }), false, JSON.stringify(override));
  }
  assert.ok(shouldReadInventory("dashboard", { ...standard, operations: true, networking: true }));
});
