import assert from "node:assert/strict";
import test from "node:test";
import { permissionReads } from "../src/permission-reads.ts";

test("permission requests share only live reads within one scope", async (t) => {
  const signals: AbortSignal[] = [];
  t.mock.method(globalThis, "fetch", async (_: string, options: RequestInit) => {
    signals.push(options.signal!);
    return Response.json({ allowed: false, state: "denied", reason: "Restricted" });
  });
  const read = permissionReads();
  const a = read("/a"), b = read("/a");
  assert.equal(a.result, b.result);
  a.release();
  assert.equal(signals[0].aborted, false);
  assert.notEqual(read("/b").result, b.result);
  assert.notEqual(permissionReads()("/a").result, b.result);
  b.release();
  assert.equal(signals[0].aborted, true);
  assert.equal(signals[2].aborted, false);
  const next = read("/a");
  await b.result;
  assert.equal((await next.result).state, "denied");
  await read("/a").result;
  assert.equal(signals.length, 5);
});
test("permission lookups fail closed on invalid data", async (t) => {
  t.mock.method(globalThis, "fetch", async () => Response.json({allowed: true}));
  assert.equal((await permissionReads()("/a").result).allowed, false);
});
