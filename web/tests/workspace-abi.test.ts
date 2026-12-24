import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { bindings, globals } from "../scripts/workspace-abi.mjs";

test("workspace ABI 2 bindings match the publisher and retain every public namespace", async () => {
  const names = Object.values(globals).map(name => name.split(".").at(-1)).sort();
  assert.deepEqual(names, [
    "access", "addresses", "catalog", "components", "deletion", "dom", "favourites",
    "jsx", "model", "operations", "preferences", "presentation", "profile", "react",
    "requests", "routes", "table", "tasks", "toolbar", "visited",
  ]);
  for (const [file, source] of bindings()) {
    assert.equal(await readFile(file, "utf8"), source, "Run node scripts/workspace-abi.mjs");
  }
});
