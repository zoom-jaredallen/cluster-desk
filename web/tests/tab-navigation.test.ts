import { test } from "node:test";
import assert from "node:assert/strict";
import { tabDestination } from "../src/tab-navigation.ts";

test("horizontal tabs wrap and leave unrelated keys to the browser", () => {
  assert.equal(tabDestination("ArrowLeft", 0, 3), 2);
  assert.equal(tabDestination("ArrowRight", 2, 3), 0);
  assert.equal(tabDestination("ArrowLeft", 2, 3), 1);
  assert.equal(tabDestination("ArrowRight", 0, 1), 0);
  assert.equal(tabDestination("Home", 2, 3), 0);
  assert.equal(tabDestination("End", 0, 3), 2);
  for (const key of ["Tab", "ArrowDown", "Enter", "Escape", "constructor"])
    assert.equal(tabDestination(key, 1, 3), undefined);
});
