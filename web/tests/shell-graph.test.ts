import assert from "node:assert/strict";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { checkSourceGraph } from "../scripts/shell-graph.mjs";
import { packages } from "../scripts/workspaces.mjs";

test("an optional workspace must stay outside the static shell graph", () => {
  const graph = new Map([
    ["main.tsx", ["routes.ts"]],
    ["routes.ts", ["shared.ts"]],
    ["optional.tsx", ["shared.ts"]],
  ]);
  checkSourceGraph(graph, "main.tsx", ["optional.tsx"]);
  graph.set("shared.ts", ["optional.tsx"]);
  graph.set("optional.tsx", []);
  assert.throws(
    () => checkSourceGraph(graph, "main.tsx", ["optional.tsx"]),
    /main.tsx -> routes.ts -> shared.ts -> optional.tsx/,
  );
});

test("runtime cycles fail even in deferred modules, but shared dependencies pass", () => {
  const graph = new Map([
    ["main.tsx", ["shared.ts", "a.ts"]],
    ["a.ts", ["shared.ts"]],
    ["lazy.ts", ["b.ts"]],
    ["b.ts", ["lazy.ts"]],
  ]);
  assert.throws(
    () => checkSourceGraph(graph, "main.tsx"),
    /lazy.ts -> b.ts -> lazy.ts/,
  );
  graph.delete("b.ts");
  checkSourceGraph(graph, "main.tsx");
  assert.throws(() => checkSourceGraph(new Map(), "main.tsx"), /main.tsx/);
});

test("the production certificate package rejects a package-only runtime cycle", async (t) => {
  const previous = process.cwd();
  const root = await mkdtemp(join(tmpdir(), "desk-workspace-"));
  try {
    process.chdir(root);
    await mkdir("src");
    await writeFile("src/certificates.tsx", `
      import { calendar } from "./calendar";
      export type Day = string;
      export function Certificates() { return calendar(); }
    `);
    await writeFile("src/calendar.ts", `
      import type { Day } from "./certificates";
      export function calendar(day?: Day) { return day ?? import("./certificates"); }
    `);
    await packages("cert-manager");

    await writeFile("src/calendar.ts", `
      import { Certificates } from "./certificates";
      export function calendar() { return Certificates; }
    `);
    // Vite also logs the expected failure to stderr.
    t.mock.method(console, "error", () => {});
    await assert.rejects(
      packages("cert-manager"),
      /Runtime import cycle: certificates\.tsx -> calendar\.ts -> certificates\.tsx/,
    );
  } finally {
    process.chdir(previous);
    await rm(root, { recursive: true, force: true });
  }
});
