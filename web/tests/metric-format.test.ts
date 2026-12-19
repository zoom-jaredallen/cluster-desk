import test from "node:test";
import assert from "node:assert/strict";

test("metric searches reuse a formatter and retain local rounding", async (t) => {
  const expected = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 });
  const formatter = t.mock.method(Intl, "NumberFormat");
  const { fmt } = await import("../src/model.ts");
  const initial = formatter.mock.callCount();
  for (const value of [0, 0.04, 2.25, 1000, -10.41]) {
    assert.equal(fmt(value), expected.format(value));
  }
  assert.equal(fmt(null), "Unavailable");
  assert.equal(fmt(undefined), "Unavailable");
  assert.equal(formatter.mock.callCount(), initial);
});
