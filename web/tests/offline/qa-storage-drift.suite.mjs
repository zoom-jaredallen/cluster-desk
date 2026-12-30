import { base } from "../fixtures/runtime.mjs";
import { deskBrowser } from "../fixtures/storage.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const inventory = "#/drift?scope=lab&name=site&uid=";
const button = (page, name) => page.getByRole("button", { name, exact: true });

function driftRecoveryTests(deskBrowser, base) {
  async function drift(t, total = 1) {
    const { page } = await deskBrowser(t);
    await page.setViewportSize({ width: 320, height: 640 });
    await page.emulateMedia({ colorScheme: "dark" });
    const observed = Date.UTC(2026, 11, 28, 0, 0);
    await page.clock.setFixedTime(observed);
    const state = {
      username: "qa-one", clusterName: "Test", revision: "A", total, reads: [], failed: false,
    };
    await page.route("**/api/v1/session", r => r.fulfill({ json: {
      authenticated: true, mode: "managed", role: "administrator", allNamespaceAdmin: true, writable: true,
      username: state.username, clusterName: state.clusterName,
    } }));
    await page.route("**/api/v1/capabilities*", r => r.fulfill({ json: {
      modules: ["gitops", "workloads"], features: ["gitops", "workloads"],
    } }));
    await page.route("**/drift/inventory*", async r => {
      const query = new URL(r.request().url()).searchParams;
      const offset = Number(query.get("offset"));
      state.reads.push(offset);
      if (state.pending) await state.pending;
      if (state.failed) return r.fulfill({ status: 503, json: { message: "Inventory unavailable" } });
      return r.fulfill({ json: {
        namespace: "lab", name: "site", uid: query.get("uid"), revision: "revision-" + state.revision,
        total: state.total, offset, items: Array.from({ length: Math.min(32, state.total - offset) }, (_, i) => ({
          uid: "uid-" + (offset + i), namespace: "lab", name: "app-" + (offset + i),
          state: "owned", kind: "Deployment", fingerprint: state.revision.repeat(64),
        })),
      } });
    });
    await page.goto(base() + "/" + inventory + "owner");
    await page.getByText("revision-A", { exact: true }).waitFor();
    const remember = button(page, "Remember this page");
    const refresh = () => button(page.locator(".topbar"), "Refresh").press("Enter");
    const table = page.getByRole("table", { name: "inventory page" });
    return { page, state, remember, refresh, table, observed };
  }

  test("CD-BUG-0055 drift remembers only a completed sample with its original time", async t => {
    const { page, state, remember, refresh, table, observed } = await drift(t);
    const original = await page.evaluate(() => new Date().toLocaleString());
    await page.clock.setFixedTime(observed + 600000);
    await remember.press("Enter");
    await table.getByText("No change observed", { exact: false }).waitFor();
    const dates = await table.locator("small").allTextContents();
    const held = Promise.withResolvers();
    state.pending = held.promise;
    state.revision = "B";
    // Observe the exact instant that the request starts, before a subsequent
    // React commit can mask a briefly actionable prior observation.
    await page.evaluate(() => {
      const fetch = window.fetch.bind(window);
      window.fetch = (input, init) => {
        if (String(input).includes("/drift/inventory?"))
          window.rememberDisabledAtRead = Array.from(document.querySelectorAll("button"))
            .find(b => b.textContent === "Remember this page")?.disabled;
        return fetch(input, init);
      };
    });
    const requested = page.waitForRequest("**/drift/inventory*");
    try {
      await refresh();
      await requested;
      assert.equal(await page.evaluate(() => window.rememberDisabledAtRead), true);
      await page.getByRole("status").filter({ hasText: "Refreshing inventory" }).waitFor();
      assert.deepEqual({ enabled: await remember.isEnabled(), timed: dates.includes(original) },
        { enabled: false, timed: true });
    } finally {
      held.resolve();
    }
    await page.getByText("revision-B", { exact: true }).waitFor();
    await table.getByText("Settings changed", { exact: false }).waitFor();
    state.failed = true;
    await refresh();
    await page.getByRole("alert").filter({ hasText: "Inventory unavailable" }).waitFor();
    assert.equal(await remember.count(), 0);
    state.failed = false;
    await refresh();
    await table.getByText("Settings changed", { exact: false }).waitFor();
    await remember.press("Enter");
    await table.getByText("No change observed", { exact: false }).waitFor();
    assert.ok((await table.locator("small").allTextContents()).includes(
      await page.evaluate(() => new Date().toLocaleString()),
    ));
  });

  test("CD-BUG-0056 drift isolates observations by owner, actor and cluster and drops legacy data", async t => {
    const { page, state, remember, refresh, table } = await drift(t);
    const same = table.getByText("No change observed", { exact: false });
    const empty = table.getByText("No comparison", { exact: false });
    await remember.press("Enter");
    await same.waitFor();
    await page.reload();
    await same.waitFor();
    await page.goto(base() + "/" + inventory + "other");
    await empty.waitFor();
    await page.goBack();
    await same.waitFor();
    await page.evaluate(() => sessionStorage.setItem("clusterdesk.drift.legacy", "{}"));
    for (const patch of [{ username: "qa-two", revision: "B" }, { clusterName: "Other", revision: "C" }]) {
      Object.assign(state, patch);
      const reloaded = page.waitForEvent("domcontentloaded");
      await refresh();
      await reloaded;
      await page.getByText("revision-" + state.revision, { exact: true }).waitFor();
      assert.equal(await table.getByText("Settings changed", { exact: false }).count(), 0);
      await empty.waitFor();
      assert.equal(await page.evaluate(() => sessionStorage.getItem("clusterdesk.drift.legacy")), null);
      await remember.press("Enter");
      await same.waitFor();
    }
    await button(page, "Clear saved comparisons").press("Enter");
    await empty.waitFor();
    await remember.press("Enter");
    await same.waitFor();
    await page.route("**/api/v1/session", r => r.fulfill({ json: {
      authenticated: false, mode: "managed", authMethod: "password", setupRequired: false,
    } }));
    await refresh();
    await remember.waitFor({ state: "hidden" });
    await page.waitForFunction(() => !Object.keys(sessionStorage).some(key => key.endsWith(".drift.owner")));
  });

  test("CD-UI-0004 drift handles a shrinking inventory boundary without inverting the range", async t => {
    const { page, state } = await drift(t, 33);
    const pager = page.getByRole("navigation", { name: "Flux inventory pages" });
    const next = pager.getByRole("link", { name: "Next inventory page" });
    const previous = pager.getByRole("link", { name: "Previous inventory page" });
    await next.waitFor();
    state.total = 32;
    await next.press("Enter");
    await previous.waitFor();
    assert.doesNotMatch(await pager.innerText(), /33–32/);
    assert.equal(await next.count(), 0);
    await previous.press("Enter");
    await page.getByText("app-0", { exact: true }).waitFor();
    assert.equal(await pager.count(), 0);
    state.total = 0;
    await page.reload();
    await page.getByText("Flux recorded no resources on this page.").waitFor();
    assert.equal(await pager.count(), 0);
    assert.deepEqual(state.reads, [0, 32, 0, 0]);
  });

  test("CD-BUG-0056 account revalidation starts no inventory reads in the retiring document", async t => {
    const { page, state } = await drift(t);
    state.username = "qa-two";
    state.revision = "B";
    const reloaded = page.waitForEvent("domcontentloaded");
    await page.evaluate(() => {
      const request = window.fetch.bind(window);
      // Count starts, including reads cancelled by reload before reaching the server.
      sessionStorage.setItem("qa.retiringReads", "0");
      window.fetch = (input, init) => {
        const url = new URL(input instanceof Request ? input.url : input, location.href);
        if (url.pathname === "/api/v1/drift/inventory")
          sessionStorage.setItem("qa.retiringReads", String(Number(sessionStorage.getItem("qa.retiringReads")) + 1));
        return request(input, init);
      };
      window.dispatchEvent(new Event("clusterdesk-session-expired"));
    });
    await reloaded;
    await page.getByText("revision-B", { exact: true }).waitFor();
    assert.equal(await page.evaluate(() => sessionStorage.getItem("qa.retiringReads")), "0");
    assert.deepEqual(state.reads, [0, 0]);
  });
}

export default function register() {
  driftRecoveryTests(deskBrowser, () => base);
}
