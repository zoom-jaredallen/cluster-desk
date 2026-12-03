import test from "node:test";
import assert from "node:assert/strict";
import { record, series, windowed } from "../src/history.ts";
test("bounded history replaces same interval, expires old samples and ignores out-of-order data", () => {
  let h = record([], 0, [1]);
  h = record(h, 1000, [2]);
  assert.deepEqual(h, [{ at: 1000, values: [2] }]);
  assert.equal(record(h, 10, [3]), h);
  for (let i = 1; i < 500; i++) h = record(h, i * 15000, [i]);
  assert.equal(h.length, 241);
  assert.equal(windowed(h, 5).length, 21);
});
test("charts retain zeros and split at missing readings or suspended tabs", () => {
  const h = [
    { at: 0, values: [0] },
    { at: 15000, values: [null] },
    { at: 30000, values: [1] },
    { at: 240000, values: [2] },
  ];
  assert.deepEqual(series(h, 0, 90000), [
    [[0, 0]],
    [[30000, 1]],
    [[240000, 2]],
  ]);
  assert.deepEqual(series(h, 1, 90000), []);
});

test("a missing launcher sample clears the current reading and breaks the line", () => {
  let h = record([], 0, [1]);
  h = record(h, 15000, [null]);
  assert.equal(h.at(-1)?.values[0], null);
  h = record(h, 30000, [2]);
  assert.equal(series(h, 0, 60000).length, 2);
});
