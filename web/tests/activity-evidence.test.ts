import assert from "node:assert/strict";
import { test } from "node:test";
import { validActivity } from "../src/activity-evidence.ts";

const permission = {
  group: "example.org", version: "v1", resource: "samples", verb: "list",
  columns: { Ready: "condition.Ready" },
};
const viewer = {
  name: "demo", version: "1.0", digest: "digest", enabled: true, verified: true,
  permissions: [permission],
};
const review = {
  action: "remove", signer: "local", baseRevision: "a", targetRevision: "b", current: viewer,
};
const row = {
  actor: "local", resource: "demo", action: "POST /api/v1/extensions/review",
  requestId: "a", time: "2026-12-12T05:00:02.123456789Z", status: 200,
};

test("Activity accepts legacy unscoped entries, unpaged responses and repeated request IDs", () => {
  assert.ok(validActivity({ items: [] }));
  assert.ok(validActivity({ items: Array(501).fill({ ...row, extension: review }) }));
  assert.ok(validActivity({ items: [row], next: "opaque" }));
});

test("Activity rejects malformed evidence before rendering it or following a continuation", () => {
  for (const bad of [
    null, {}, { items: {} }, { items: [null] }, { items: [], next: "cursor" },
    ...[null, {}, 3, "", " "].map(next => ({ items: [row], next })),
    ...[
      { actor: {} }, { action: null }, { namespace: 5 }, { resource: [] },
      { time: "not a timestamp" }, { time: undefined }, { status: "200" },
      { status: 200.5 }, { status: 999 }, { certificateUID: {} }, { requestId: null },
      { extension: null }, { extension: { ...review, signer: [] } },
      { extension: { ...review, current: { ...viewer, permissions: null } } },
      ...[null, {}, { ...permission, resource: [] },
        ...[undefined, null, [], { Ready: {} }].map(columns => ({ ...permission, columns })),
      ].map(p => ({ extension: { ...review, candidate: { ...viewer, permissions: [p] } } })),
    ].map(change => ({ items: [row, { ...row, ...change }] })),
  ]) assert.equal(validActivity(bad), false, JSON.stringify(bad));
});
