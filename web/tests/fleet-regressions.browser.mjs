import assert from "node:assert/strict";
import { test } from "node:test";
import { current, local, openFleet, respond, west } from "./fleet.browser.mjs";

const button = (page, name) => page.getByRole("button", { name, exact: true });
const sitePicker = page => page.getByRole("combobox", { name: "Installation view" });
const tab = (page, name) => page.getByRole("tab", { name, exact: true });
const report = { ...current, name: "monthly-report", uid: "monthly", namespace: "media" };

export function registerFleetRegressions(helpers) {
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
}
