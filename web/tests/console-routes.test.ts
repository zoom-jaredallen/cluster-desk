import assert from "node:assert/strict";
import { test } from "node:test";
import { operationsRoute } from "../src/console-routes.ts";
import { pages, type Page } from "../src/model.ts";

// Snapshot of the shell's keys and toolbar before the Operations migration.
// The page boundary already remounts with the read scope and page name.
const scope = { namespace: "lab", readScope: "grants", sessionKey: "actor", navKey: "#/target?view=one" };
const legacy = [
  ["clusters", '["lab","grants"]', false, "shell"],
  ["stacks", "actor:lab", false, "shell"],
  ["deploy", "actor#/target?view=one", false, "screen"],
  ["capacity", "actor#/target?view=one", false, "screen"],
  ["alerts", "actorlab", false, "screen"],
  ["application-trace", "actor#/target?view=one", false, "screen"],
  ["custom-resources", "actor:lab", false, "shell"],
  ["diagnostics", undefined, false, "screen"],
  ["limits", undefined, false, "shell"],
  ["rollouts", undefined, false, "screen"],
] as const;

test("Operations preserves each page's remount key, shell inventory and refresh owner", () => {
  for (const [page, key, inventory, refresh] of legacy) {
    const route = operationsRoute(page);
    assert.ok(route, page);
    assert.deepEqual([route.scope(scope), route.inventory, route.refresh], [key, inventory, refresh], page);
    assert.ok(route.Screen, page);
  }
});

test("all other console pages keep their existing shell policy", () => {
  const members = new Set<Page>(legacy.map(([page]) => page));
  for (const page of [...Object.keys(pages), "module/custom-widget"] as Page[]) {
    if (!members.has(page)) assert.equal(operationsRoute(page), undefined, page);
  }
});

test("Operations screen adapters preserve scoped access, drafts and navigation without loading workspaces", () => {
  const query = new URLSearchParams("scope=external");
  const dirty = { current: false };
  const context = {
    namespace: "lab", sessionKey: "actor", revision: 3, admin: true, query, dirty,
    allowed: ["lab"], namespaceWritable: true, sessionWritable: false, writable: false,
    chooseNamespace: () => {},
  };
  const props = (page: Page) => {
    const adapter = operationsRoute(page)!.Screen as (input: typeof context) => { props: unknown };
    return adapter(context).props;
  };
  const common = { namespace: "lab", revision: 3 };
  for (const page of ["capacity", "alerts", "application-trace"] as const)
    assert.deepEqual(props(page), { ...common, page, query });

  const stack = props("stacks") as { writable: boolean; onDirty: (value: string) => void };
  assert.equal(stack.writable, true);
  stack.onDirty("busy");
  assert.equal(dirty.current, "busy");
  assert.deepEqual(props("deploy"), {
    namespace: "lab", allowed: ["lab"], admin: true, writable: false, dirty, query,
  });
  context.sessionWritable = true;
  context.namespaceWritable = false;
  assert.equal((props("deploy") as { writable: boolean }).writable, true);
  assert.equal((props("stacks") as { writable: boolean }).writable, false);
});
