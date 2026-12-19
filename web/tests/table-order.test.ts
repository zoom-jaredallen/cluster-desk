import { test } from "node:test";
import assert from "node:assert/strict";
import { orderedRows, statusCounts } from "../src/table-order.ts";

test("grouping without a filter or sort preserves shared inventory order", () => {
  const rows = Object.freeze(["b2", "a1", "b1", "a3"]);
  const group = { value: (row: string) => row[0] };
  assert.deepEqual(orderedRows(rows, undefined, undefined, "", group), [
    "a1",
    "a3",
    "b2",
    "b1",
  ]);
  assert.equal(orderedRows(rows, undefined, undefined, "", undefined), rows);
  assert.deepEqual(
    orderedRows(rows, () => false, undefined, "", group),
    [],
  );
  assert.deepEqual(
    orderedRows(rows, undefined, { value: (r) => r[1] }, "desc", group),
    ["a3", "a1", "b2", "b1"],
  );
});

test("VM status totals classify each row once", () => {
  let calls = 0;
  const counts = statusCounts(
    ["Running", "Stopped", "Starting", "Unknown"],
    (row) => {
      calls++;
      return row;
    },
  );
  assert.deepEqual(counts, { "": 4, Running: 1, Stopped: 1, Other: 2 });
  assert.equal(calls, 4);
});
