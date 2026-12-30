import { immutable } from "../fixtures/immutable.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";
import { current, local, openFleet, respond, west } from "./fleet.suite.mjs";

import { prepare, report as release, reviewed } from "./promotion.suite.mjs";

const promotions = "**/api/v1/namespaces/lab/promotions/**";
const focused = locator => locator.evaluate(el => document.activeElement === el);
async function openReceipt(page) {
  await tab(page, "History").press("Enter");
  await page.getByRole("textbox", { name: "Request ID" }).fill("first");
  await button(page, "Look up receipt").press("Enter");
  await button(page, "Open restore workspace").waitFor();
}

const button = (page, name) => page.getByRole("button", { name, exact: true });
const sitePicker = page => page.getByRole("combobox", { name: "Installation view" });
const tab = (page, name) => page.getByRole("tab", { name, exact: true });
const report = immutable({ ...current, name: "monthly-report", uid: "monthly", namespace: "media" });

function registerFleetRegressions(helpers) {
  test("CD-BUG-0057 installation refresh retains the applied application query", async t => {
    const { page } = await openFleet(t, helpers, { localOnly: true, apps: () => [report] });
    const input = page.getByRole("searchbox", { name: "Find application" });
    await input.fill("monthly");
    await page.locator(".fleet-search-form").getByLabel("Namespace").fill("media");
    await button(page, "Search").click();
    await page.getByText(report.name, { exact: true }).waitFor();
    await input.fill("unsubmitted");
    const [request] = await Promise.all([
      page.waitForRequest("**/fleet/search?*"),
      button(page, "Refresh installations").click(),
    ]);
    const query = new URL(request.url()).searchParams;
    assert.equal(query.get("q"), "monthly");
    assert.equal(query.get("namespace"), "media");
    await page.getByText(report.name, { exact: true }).waitFor();
  });

  test("CD-BUG-0058 partial search coverage belongs to the displayed continuation", async t => {
    const { page } = await openFleet(t, helpers, {
      localOnly: true, apps: () => [report],
      async read(url, route) {
        if (!url.searchParams.has("cursor")) return;
        await respond(route, { localId: local.id, partial: true,
          sites: [{ ...local, partial: true, message: "Deployment evidence incomplete.", applications: [] }] });
        return false;
      },
    });
    await button(page, "Next results").click();
    const results = page.locator(".fleet-results");
    await results.getByText("Reading more results…").waitFor({ state: "hidden" });
    assert.match(await results.innerText(), /Deployment evidence incomplete/);
    await button(page, "Previous results").click();
    await results.getByText(current.name, { exact: true }).waitFor();
    assert.doesNotMatch(await results.innerText(), /Deployment evidence incomplete/);
  });

  test("CD-BUG-0059 single installation excludes unrelated coverage failures", async t => {
    const { page } = await openFleet(t, helpers, {
      installations: [{ ...local, state: "offline", partial: true }, west],
    });
    const warning = page.getByText("Partial coverage", { exact: true });
    await warning.waitFor();
    await sitePicker(page).selectOption(west.id);
    await page.getByText("1 of 1 reporting", { exact: true }).waitFor();
    assert.equal(await warning.count(), 0);
    await sitePicker(page).selectOption("");
    await warning.waitFor();
  });

  test("CD-UI-0006 long installation options stay inside the switcher", async t => {
    const { page } = await openFleet(t, helpers, { width: 320,
      installations: [local, { ...west, label: "north-warehouse-production-observability-installation", id: "b".repeat(32) }] });
    const select = sitePicker(page);
    await select.locator("option").nth(2).waitFor({ state: "attached" });
    for (const width of [320, 821, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      assert.ok(await select.evaluate(el => el.offsetWidth <= el.parentElement.clientWidth));
    }
  });

  test("CD-UI-0007 request ID and namespace stay readable in split panels", async t => {
    const { page } = await openFleet(t, helpers);
    await tab(page, "History").click();
    const input = page.getByRole("textbox", { name: "Request ID" });
    await input.fill("b".repeat(36));
    for (const width of [390, 820, 821, 830, 1024, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      assert.ok(await input.evaluate(el => {
        const id = el.getBoundingClientRect();
        const ns = el.form.querySelectorAll("input")[1].getBoundingClientRect();
        return id.width >= 100 && (id.bottom <= ns.top || id.right <= ns.left);
      }), "fields at " + width);
    }
  });

  test("CD-BUG-0060 unconfirmed requests cannot replay an expired review", async t => {
    let requestId, sends = 0;
    const { page } = await openFleet(t, helpers, { configure: page =>
      page.route(promotions, route => {
        if (route.request().url().endsWith("/review")) return respond(route, reviewed);
        if (route.request().method() === "POST") {
          ++sends;
          requestId = route.request().postDataJSON().requestId;
        }
        return respond(route, { ...release, phase: "unconfirmed", requestId });
      }),
    });
    await page.clock.install({ time: new Date() });
    await prepare(page);
    await page.getByLabel("Destination confirmation").fill("ea-73/lab");
    await button(page, "Confirm promotion").click();
    const check = button(page, "Check receipt");
    const retry = button(page, "Retry original request");
    await check.click();
    await retry.waitFor();
    await page.clock.fastForward(125_000);
    await Promise.all([page.waitForResponse("**/operations/*"), check.click()]);
    await page.getByRole("heading", { name: "Outcome unconfirmed" }).waitFor();
    assert.equal(await retry.isVisible() && await retry.isEnabled(), false);
    await page.getByText(/review expired/i).waitFor();
    await button(page, "Compare another release").click();
    await button(page, "Review promotion").waitFor();
    assert.equal(sends, 1);
  });

  test("CD-BUG-0061 shell refresh revalidates the open receipt before offering restore", async t => {
    let reads = 0;
    const { page } = await openFleet(t, helpers, { configure: page =>
      page.route(promotions, route => respond(route, { ...release, requestId: "first",
        phase: "verified", canReverse: ++reads === 1, message: "Observation " + reads })),
    });
    await openReceipt(page);
    await Promise.all([page.waitForResponse("**/fleet/peers*"), button(page.locator(".topbar"), "Refresh").click()]);
    await page.getByText("Observation 2").waitFor({ timeout: 3000 });
    assert.equal(await button(page, "Open restore workspace").count(), 0);
    assert.equal(reads, 2);
  });

  test("CD-BUG-0062 receipts are only offered in the matching container or global history", async t => {
    let requestId;
    const { page } = await openFleet(t, helpers, {
      apps: () => [{ ...current, container: "worker" }],
      configure: page => page.route(promotions, route => {
        if (route.request().url().endsWith("/review")) return respond(route, reviewed);
        requestId = route.request().postDataJSON().requestId;
        return respond(route, { ...release, phase: "verified", requestId });
      }),
    });
    await prepare(page);
    await page.getByLabel("Destination confirmation").fill("ea-73/lab");
    await button(page, "Confirm promotion").click();
    await page.getByRole("heading", { name: "Verified", exact: true }).waitFor();
    const reference = button(page, requestId);
    await reference.waitFor();
    await button(page, "Choose another destination").click();
    await button(page, "Select fieldnotes · worker").click();
    await button(page, "Choose source release").waitFor();
    assert.equal(await reference.count(), 0);
    await tab(page, "History").click();
    await reference.waitFor();
  });

  test("CD-A11Y-0006 recovery and remote comparison preserve workspace focus", async t => {
    const { page } = await openFleet(t, helpers, { configure: page =>
      page.route(promotions, route => respond(route, { ...release, requestId: "first",
        phase: "verified", canReverse: true, uid: "unavailable" })),
    });
    await openReceipt(page);
    await button(page, "Open restore workspace").press("Enter");
    await page.getByText("The Deployment in this receipt is unavailable.").waitFor();
    assert.ok(await focused(page.getByRole("heading", { name: "Restore destination" })));
    await page.keyboard.press("Tab");
    assert.ok(await focused(button(page, "Back to history")));
    await page.keyboard.press("Enter");
    await page.getByRole("heading", { name: "Promotion history" }).waitFor();
    assert.ok(await focused(tab(page, "History")) || await focused(page.getByRole("heading", { name: "Promotion history" })));
    await tab(page, "Clusters").press("Enter");
    await sitePicker(page).selectOption("");
    await button(page, "Inspect Harbour · we-41").press("Enter");
    await button(page, "Compare fieldnotes · web").press("Enter");
    assert.ok(await focused(page.getByRole("heading", { name: "Continue on Harbour" })));
    await page.keyboard.press("Tab");
    assert.ok(await focused(button(page, "Choose another destination")));
    await page.keyboard.press("Enter");
    assert.ok(await focused(page.getByRole("heading", { name: "Choose a destination" })));
  });

  test("CD-A11Y-0007 restore drawer focus returns to the opener or the submission result", async t => {
    const { page } = await openFleet(t, helpers, { configure: page =>
      page.route(promotions, route => {
        if (route.request().method() === "GET") return respond(route, { ...release,
          requestId: "first", phase: "verified", canReverse: true });
        if (route.request().url().endsWith("/review")) return respond(route, { ...reviewed, source: undefined });
        return route.abort("failed");
      }),
    });
    await openReceipt(page);
    await button(page, "Open restore workspace").press("Enter");
    const opener = button(page, "Review restore");
    await opener.press("Enter");
    const dialog = page.getByRole("dialog");
    await button(dialog, "Cancel").press("Enter");
    await dialog.waitFor({ state: "detached" });
    const cancelled = await focused(opener);
    await opener.press("Enter");
    const input = page.getByLabel("Destination confirmation");
    await input.fill("ea-73/lab");
    await input.press("Enter");
    const result = page.getByRole("heading", { name: "Acknowledgement lost" });
    await result.waitFor();
    await dialog.waitFor({ state: "detached" });
    const submitted = await focused(result);
    await page.keyboard.press("Tab");
    const next = await focused(button(page, "Check receipt"));
    assert.deepEqual({ cancelled, submitted, next }, { cancelled: true, submitted: true, next: true });
  });
}

export default function register() {
  registerFleetRegressions({fixture,base:()=>base});
}
