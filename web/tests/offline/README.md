# Offline Chrome suites

From `web`, run `npm run test:browser` for the regular build and browser checks.
For a focused run after building, use `node --test --test-name-pattern='performance budget' tests/browser.test.mjs`.
On the development Mac, prefix each command with `MISE_NODE_VERSION=24 mise exec --`.

The runner registers suites serially in filename order. Set
`DESK_BROWSER_SEED=phase12` before the command for repeatable shuffled suite order.
Any nonempty seed works. Cases inside a suite retain their registration order.

Add a regular file named `example.suite.mjs` directly here. Use lowercase letters,
numbers and hyphens before the suffix. Export a synchronous registration function.
Keep mutable responses, listeners and timers inside each case. Register extra
cleanup with `t.after`. Keep live, socket, certificate platform, developer and
other special runners outside this directory.

```js
import { test } from "node:test";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("dashboard lists fixture hosts", async t => {
    const { page } = await fixture(t);
    await page.goto(base);
    await page.getByLabel("Search dashboard hosts").waitFor();
  });
}
```

The inventory fixture installs a default API mock for the local origin.
Add more specific page routes afterward and call `route.fallback()` to delegate.
Use `newContext(t, options)` or `newPage(t, options)` from the runtime for custom
setups. Both deny unmocked external traffic and close on cancellation or teardown.
Shared data templates are immutable. Use `structuredClone` for a mutable copy.

Run `node --test tests/fixtures/offline.test.mjs` for the fixture contracts.
