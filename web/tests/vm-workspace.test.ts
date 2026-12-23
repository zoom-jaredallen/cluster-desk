import test from "node:test";
import assert from "node:assert/strict";
import { observe } from "../src/vm-task-state.ts";
import { selected, placement } from "../src/vm-route.ts";
const vm = {
  namespace: "ns",
  name: "edge",
  uid: "a",
  instanceUID: "i",
  ready: true,
  status: "Running",
  hostArch: "amd64",
  node: "one",
  guestArch: "amd64",
  diskNames: [],
};
const task = {
  ...vm,
  id: "1",
  action: "restart" as const,
  state: "Requested" as const,
  at: 0,
};
test("restart needs a ready replacement instance and the original VM identity", () => {
  assert.equal(observe(task, [vm], 100).state, "Requested");
  assert.equal(
    observe(task, [{ ...vm, instanceUID: "new", ready: false }], 100).state,
    "Requested",
  );
  assert.equal(
    observe(task, [{ ...vm, instanceUID: "new" }], 100).state,
    "Observed",
  );
  assert.equal(observe(task, [{ ...vm, uid: "other" }], 100).state, "Unknown");
  assert.equal(observe(task, [], 300001).state, "Unknown");
  assert.equal(
    observe({ ...task, action: "stop" }, [], 100).state,
    "Requested",
  );
});
test("links and host advice respect namespace, UID and architecture", () => {
  const q = new URLSearchParams("namespace=ns&vm=edge&uid=a");
  assert.equal(selected(q, [{ ...vm, namespace: "other" }, vm]), vm);
  assert.equal(selected(q, [{ ...vm, uid: "replacement" }]), undefined);
  assert.match(
    placement(vm, [
      { name: "one", arch: "amd64" },
      { name: "two", arch: "arm64" },
    ]),
    /No second AMD64/,
  );
});

test("uncertain VM requests are never retried or reported as rejection", async (t) => {
  const { powerVM } = await import("../src/vm-operations.ts");
  for (const status of [408, 502, 504, 409, 0]) {
    const fetch = t.mock.method(globalThis, "fetch", async () => {
      if (!status) throw Error("offline");
      return Response.json({ message: "timed out" }, { status });
    });
    await assert.rejects(powerVM(vm, "stop"), { name: status === 409 ? "Error" : "UnknownVMOutcome" });
    assert.equal(fetch.mock.callCount(), 1);
    assert.equal(fetch.mock.calls[0].arguments[1].redirect, "error");
    fetch.mock.restore();
  }
});
test("a partial instance list cannot confirm stop", () => {
  const stopped = { ...vm, status: "Stopped", instanceUID: undefined };
  const stop = { ...task, action: "stop" as const };
  assert.equal(observe(stop, [stopped], 100, false).state, "Requested");
  assert.equal(observe(stop, [stopped], 100, true).state, "Observed");
});
