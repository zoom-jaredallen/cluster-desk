import test from "node:test";
import assert from "node:assert/strict";
import {
  diagnosticBack,
  diagnosticDetailLink,
  diagnosticRoute,
  diagnosticViewLink,
} from "../src/diagnostics-navigation.ts";

test("returning from an event's pod keeps the event's directory filters", () => {
  const original =
    "#/diagnostics?namespace=visible&view=events&q=cpu&eventType=Warning&size=25";
  const href = diagnosticDetailLink(original, {
    view: "pods",
    pod: "pending",
    scope: "fixture",
    uid: "current-pod",
  });
  assert.deepEqual(diagnosticRoute(href), {
    view: "pods",
    detail: {
      view: "pods",
      pod: "pending",
      scope: "fixture",
      uid: "current-pod",
    },
  });
  assert.equal(diagnosticBack(href), original);
  assert.equal(
    diagnosticViewLink(href, "nodes"),
    "#/diagnostics?namespace=visible&view=nodes",
  );
});

test("a direct pod link keeps its selected namespace separate from the global filter", () => {
  const href = "#/diagnostics?namespace=visible&scope=fixture&pod=pending";
  assert.deepEqual(diagnosticRoute(href), {
    view: "pods",
    detail: { view: "pods", pod: "pending", scope: "fixture", uid: "" },
  });
  assert.equal(
    diagnosticBack(href),
    "#/diagnostics?namespace=visible&view=pods",
  );
});
