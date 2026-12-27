import { test } from "node:test";
import assert from "node:assert/strict";
import type { CustomResourceType, CustomResourceInstance } from "../src/api/generated.ts";
import { appendInstances, resourceSelection, conditionLabel } from "../src/custom-resource-model.ts";

const type: CustomResourceType = {
  typeId: "opaque", kind: "Widget", resource: "widgets", group: "garden.test",
  preferredVersion: "v1", versions: ["v1", "v1beta1"], scope: "Namespaced", confirmed: true, conditions: false,
};
const row: CustomResourceInstance = {
  name: "relay", uid: "u-1", createdAt: "", version: "v1", conditions: [],
};

test("custom-resources preserves a selection only inside the original namespace, type and version", () => {
  const params = new URLSearchParams("crScope=lab&crType=widgets.garden.test&crVersion=v1beta1&crName=relay&crUID=u-1");
  assert.deepEqual(resourceSelection([type], "lab", params).item, { name:"relay", uid:"u-1" });
  assert.equal(resourceSelection([type], "other", params).item, undefined);
  const changed = resourceSelection([{ ...type, versions:["v1"] }], "lab", params);
  assert.equal(changed.version, "v1");
  assert.equal(changed.item, undefined);
  assert.ok(changed.changed);
  params.set("crName", "../status");
  assert.equal(resourceSelection([type], "lab", params).item, undefined);
  assert.equal(resourceSelection([{...type, resource:"others"}], "lab", params).item, undefined);
});

test("custom-resources refuses mismatched, repeated or replaced pages", () => {
  const page = { items:[row], total:2, nextCursor:"next" };
  const other = { ...row, name:"other", uid:"u-2" };
  assert.deepEqual(appendInstances(page, {items:[other]}, "v1")?.items, [row,other]);
  assert.equal(appendInstances(page, {items:[row]}, "v1"), undefined);
  assert.equal(appendInstances(page, {items:[{...row,uid:"replacement"}]}, "v1"), undefined);
  assert.equal(appendInstances(page, {items:[other], nextCursor:"next"}, "v1"), undefined);
  assert.equal(appendInstances(page, {items:[other]}, "v2"), undefined);
  assert.equal(appendInstances(page, {items:[other]}, "v1")?.total, 2);
});

test("custom-resources distinguishes unavailable readiness from false", () => {
  assert.equal(conditionLabel(row), "Metadata only");
  const state = (status:string) => ({...row, conditions:[{type:"Ready",status,transitionTime:""}]});
  assert.equal(conditionLabel(state("False")), "Not ready");
  assert.equal(conditionLabel(state("Unknown")), "Readiness unknown");
  assert.equal(conditionLabel(state("True")), "Ready");
});
