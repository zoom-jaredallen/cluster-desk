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
