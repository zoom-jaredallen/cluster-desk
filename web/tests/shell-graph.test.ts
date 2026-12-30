import { test } from "node:test";
import assert from "node:assert/strict";
import { checkShellGraph } from "../scripts/shell-graph.mjs";

test("an optional workspace must stay outside the static shell graph", () => {
  const graph = new Map([
    ["main.tsx", ["routes.ts"]],
    ["routes.ts", ["shared.ts"]],
    ["optional.tsx", ["shared.ts"]],
  ]);
  checkShellGraph(graph, ["optional.tsx"]);
  graph.set("shared.ts", ["optional.tsx"]);
  graph.set("optional.tsx", []);
  assert.throws(() => checkShellGraph(graph, ["optional.tsx"]), /main.tsx -> routes.ts -> shared.ts -> optional.tsx/);
});

test("runtime cycles fail even in deferred modules, but shared dependencies pass", () => {
  const graph = new Map([
    ["main.tsx", ["shared.ts", "a.ts"]],
    ["a.ts", ["shared.ts"]],
    ["lazy.ts", ["b.ts"]],
    ["b.ts", ["lazy.ts"]],
  ]);
  assert.throws(() => checkShellGraph(graph, []), /lazy.ts -> b.ts -> lazy.ts/);
  graph.delete("b.ts");
  checkShellGraph(graph, []);
  assert.throws(() => checkShellGraph(new Map(), []), /main.tsx/);
});
