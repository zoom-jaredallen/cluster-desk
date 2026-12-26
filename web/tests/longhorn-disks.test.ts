import { test } from "node:test";
import assert from "node:assert/strict";
import { allocation, diskInventory, nodeGroup } from "../src/longhorn-disks.ts";

const disk = { storageReserved: "10", allowScheduling: "true", diskType: "filesystem" };
const state = {
  storageMaximum: "100", storageAvailable: "65", storageScheduled: "75",
  diskUUID: "fast-disk", Ready: "True", Schedulable: "True",
};
const node = (name: string, fields = {}) => ({
  name, uid: name, revision: "1", created: "", managed: false,
  fields: {
    "condition.Ready": "True", "condition.Schedulable": "True", allowScheduling: "true",
    disks: JSON.stringify({ fast: disk }),
    diskStatus: JSON.stringify({ fast: state, retired: state }),
    ...fields,
  },
});
const status = (changes: Record<string, unknown>) => ({
  diskStatus: JSON.stringify({ fast: { ...state, ...changes } }),
});

test("desired disks supply exact space and per-engine allocation without retired disks", () => {
  const items = [
    node("a"),
    node("b", status({ storageScheduled: "180" })),
    node("c", { "condition.Ready": "False" }),
    node("d", {
      disks: JSON.stringify({ fast: { ...disk, diskType: "block" } }),
      ...status({ Schedulable: "False" }),
    }),
  ];
  const { physical, byNode } = diskInventory({ complete: true, items });
  assert.ok(physical);
  const { disks, ...usage } = physical;
  assert.equal(disks.length, 4);
  assert.equal(byNode.get("b")?.disks?.find(d => d.uuid === "fast-disk")?.free, 65);
  assert.deepEqual(usage, { total: 400, free: 260, used: 140, reserved: 40, scheduled: 405 });
  assert.equal(byNode.get("b")?.usage?.scheduled, 180);
  assert.equal(byNode.get("c")?.group, "down");
  assert.equal(byNode.get("d")?.group, "disabled");
  const totals = allocation(physical, 150, 25);
  assert.deepEqual(totals?.get("V1 · Filesystem"), {
    capacity: 300, disabled: 100, headroom: 60, above: 80,
  });
  assert.deepEqual(totals?.get("V2 · Block"), {
    capacity: 100, disabled: 100, headroom: 0, above: 0,
  });
});

test("node filters and allocation require confirmed scheduling even with a ready disk", () => {
  for (const [fields, group] of [
    [{ "condition.Schedulable": "True" }, "schedulable"],
    [{ "condition.Schedulable": "False" }, "disabled"],
    [{ "condition.Schedulable": "Unknown" }, "unknown"],
    [{ "condition.Schedulable": undefined }, "unknown"],
    [{ allowScheduling: "false" }, "disabled"],
    [{ allowScheduling: undefined }, "unknown"],
  ] as const) {
    const item = node("host", fields);
    const { physical, byNode } = diskInventory({ complete: true, items: [item] });
    assert.equal(nodeGroup(item), group);
    assert.equal(byNode.get("host")?.group, group);
    assert.ok(physical);
    assert.equal(physical.total, 100);
    const totals = allocation(physical, 150, 25)?.get("V1 · Filesystem");
    assert.equal(totals?.headroom, group === "schedulable" ? 60 : 0);
  }
});

test("incomplete or impossible evidence suppresses both totals and leaves independent nodes usable", () => {
  const invalid = [
    { disksIncomplete: "true" }, { diskStatusIncomplete: "true" },
    { disks: "{" }, { diskStatus: "null" }, { disks: "[]" }, { diskStatus: "{}" },
    { disks: '{"fast":null}' }, { diskStatus: '{"fast":null}' },
    status({ storageAvailable: "101" }),
    ...["", " ", "-1", "0.5", "1e2", "9007199254740992", undefined, null, 0].flatMap(value => [
      status({ storageMaximum: value }), status({ storageAvailable: value }),
      status({ storageScheduled: value }),
      { disks: JSON.stringify({ fast: { ...disk, storageReserved: value } }) },
    ]),
  ];
  for (const fields of invalid) {
    const result = diskInventory({ complete: true, items: [node("good"), node("bad", fields)] });
    assert.equal(result.physical, undefined, JSON.stringify(fields));
    assert.equal(result.byNode.get("bad")?.usage, undefined);
    assert.equal(result.byNode.get("good")?.usage?.used, 35);
  }
  assert.equal(diskInventory({ complete: false, items: [node("a")] }).physical, undefined);
  assert.equal(diskInventory({ complete: true, items: [] }).physical, undefined);
});

test("zero is valid, while aggregate overflow and unsafe allocation settings are unknown", () => {
  const zero = node("zero", status({ storageAvailable: "0", storageScheduled: "0" }));
  const large = node("large", status({ storageMaximum: String(Number.MAX_SAFE_INTEGER) }));
  const { physical } = diskInventory({ complete: true, items: [large] });
  assert.ok(physical);
  assert.ok(allocation(physical, 100, 25));
  assert.equal(allocation(physical, 200, 25), undefined);
  assert.equal(allocation(physical, -1, 25), undefined);
  assert.equal(allocation(physical, 100, 101), undefined);
  assert.equal(diskInventory({ complete: true, items: [large, zero] }).physical, undefined);
  assert.equal(diskInventory({ complete: true, items: [zero] }).physical?.free, 0);
  const items = Array.from({ length: 2001 }, (_, i) => node(String(i)));
  assert.equal(diskInventory({ complete: true, items }).physical, undefined);
});

test("invalid capacity cannot confirm placement and an explicitly empty node remains valid", () => {
  for (const fields of [status({ storageAvailable: "101" }), { diskStatusIncomplete: "true" }, { disks: undefined }]) {
    const bad = node("bad", fields);
    assert.equal(nodeGroup(bad), "unknown");
    const result = diskInventory({ complete: true, items: [node("good"), bad] });
    assert.equal(result.byNode.get("bad")?.group, "unknown");
    assert.equal(result.physical, undefined);
    assert.equal(result.byNode.get("good")?.usage?.total, 100);
  }
  const empty = node("empty", { disks: "{}", diskStatus: "{}" });
  assert.equal(nodeGroup(empty), "disabled");
  assert.equal(diskInventory({ complete: true, items: [empty, node("good")] }).physical?.total, 100);
});
