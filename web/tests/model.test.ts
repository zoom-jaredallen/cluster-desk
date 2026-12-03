import test from "node:test";
import assert from "node:assert/strict";
import {
  quantityGiB,
  displayCapacity,
  readLocation,
  totalOrUnknown,
  validNamespace,
} from "../src/model.ts";
test("missing telemetry stays unknown even when some readings are zero", () => {
  assert.equal(totalOrUnknown([0, null]), null);
  assert.equal(totalOrUnknown([]), null);
  assert.equal(totalOrUnknown([0, 2, 1.5]), 3.5);
});
test("supports Kubernetes binary and decimal capacities without assuming a unit", () => {
  assert.equal(quantityGiB("3Ti"), 3072);
  assert.equal(quantityGiB("512Mi"), 0.5);
  assert.equal(quantityGiB("2G"), 2e9 / 1024 ** 3);
  assert.equal(quantityGiB("1e9"), 1e9 / 1024 ** 3);
  assert.equal(quantityGiB("garbage"), null);
  assert.equal(displayCapacity("34144990004").endsWith(" GiB"), true);
  assert.equal(displayCapacity("512Mi"), "512 MiB");
  assert.equal(displayCapacity(""), "—");
});
test("links decode namespace and resource routes", () => {
  assert.deepEqual(readLocation("#/vms?namespace=default"), {
    page: "vms",
    namespace: "default",
  });
  assert.equal(validNamespace(" ALL "), false);
});
