import { test } from "node:test";
import assert from "node:assert/strict";
import { dnsFixture } from "../fixtures/dns.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { opButton } from "../fixtures/navigation.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";

export default function register() {
  test("rollout paging stays above Recent tasks with a stable namespace control", async (t) => {
    const { page } = await fixture(t);
    await page.goto(base + "/#/dashboard");
    await page.waitForFunction(() => sessionStorage.getItem("clusterdesk.vm.tasks.cluster"));
    await page.evaluate(() => {
      const key = "clusterdesk.vm.tasks.cluster";
      const { scope } = JSON.parse(sessionStorage.getItem(key));
      sessionStorage.setItem(key, JSON.stringify({ scope, rows: [{
        action: "start", state: "Completed", name: "guest", namespace: "lab",
        uid: "one", id: "first", at: Date.now(), finished: Date.now(),
      }] }));
    });
    await page.reload();
    await page.route("**/api/v1/operations/rollouts*", (route) =>
      route.fulfill({ json: {
        state: "available", sources: [],
        items: Array.from({ length: 152 }, (_, i) => ({
          namespace: "lab", kind: "Deployment", name: "service-" + i,
          uid: String(i), health: "Ready", ready: 1, desired: 1,
        })),
      }}),
    );
    const next = page.locator(".grid-foot .pager").getByRole("button", { name: "Next" });
    const tray = page.locator(".vm-tray");
    const scope = page.locator(".topbar button.scope");
    const notice = page.locator(".grid-foot").getByText(/Page 1 of /);
    const size = page.getByLabel("Rows per page for Rollouts");
    const counts = [];
    for (const [width, height] of [[1440, 800], [1024, 768], [820, 900], [390, 844], [320, 640], [2560, 1440]]) {
      await page.setViewportSize({ width, height });
      await page.goto(base + "/#/rollouts?namespace=cdi");
      await notice.waitFor();
      await tray.waitFor();
      const first = await scope.boundingBox();
      await page.goto(base + "/#/rollouts?namespace=long-namespace-name-for-a-large-project");
      await page.getByRole("button", { name: "long-namespace-name-for-a-large-project", exact: true }).first().waitFor();
      await notice.waitFor();
      assert.deepEqual(await scope.boundingBox(), first, "Stable namespace width at " + width);
      const bar = await tray.boundingBox();
      const side = await page.locator(".sidebar").boundingBox();
      assert.equal(bar.x, width > 760 ? side.x + side.width : 0);
      assert.equal(Math.round(bar.y + bar.height), height);
      assert.equal(await size.inputValue(), "auto");
      counts.push(await page.locator("tbody tr").count());
      const pager = await next.boundingBox();
      assert.ok(pager.y >= 0 && pager.y + pager.height <= bar.y, "Next above Recent tasks at " + width);
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      assert.ok(await page.locator(".grid-foot select, .grid-tools select").evaluateAll(
        (fields) => fields.every((field) => parseFloat(getComputedStyle(field).paddingInlineEnd) >= 30),
      ));
    }
    assert.ok(counts[5] > counts[0] && counts[0] > counts[3], String(counts));
    await size.selectOption("50");
    await page.getByText("Page 1 of 4").waitFor();
    const wrap = page.locator(".resource-grid .table-wrap").first();
    await wrap.evaluate((el) => { el.scrollTop = el.scrollHeight; });
    assert.ok(await wrap.evaluate((el) => el.scrollTop > 0));
    await next.click();
    await page.getByText("Page 2 of 4").waitFor();
    assert.equal(await wrap.evaluate((el) => el.scrollTop), 0);
    await page.route("**/api/v1/operations/rollouts/lab/Deployment/*", r =>
      r.fulfill({ status: 403, json: { message: "No access" } }));
    const workload = page.locator('[data-rollout="53"]');
    await workload.click();
    await page.getByRole("link", { name: "Back to Rollouts" }).click();
    await page.getByText("Page 2 of 4").waitFor();
    await page.waitForFunction(() => document.activeElement?.dataset.rollout === "53");
    await size.selectOption("auto");
    await page.reload();
    await notice.waitFor();
    assert.equal(await size.inputValue(), "auto");
    await page.locator(".compact-toggle").click();
    await page.waitForFunction(() =>
      document.querySelector(".vm-tray").getBoundingClientRect().left ===
        document.querySelector(".sidebar").getBoundingClientRect().right);
    const filter = page.getByLabel("Search rollouts");
    await filter.fill("service");
    await next.click();
    await page.getByText(/Page 2 of /).waitFor();
    await scope.click();
    await page.locator(".ns-option").filter({ hasText: /^lab$/ }).first().click();
    await page.waitForURL(/namespace=lab/);
    await notice.waitFor();
    assert.equal(await filter.inputValue(), "service");
    assert.equal(await page.locator("[data-rollout]").first().textContent(), "service-0");
    await page.emulateMedia({ forcedColors: "active" });
    assert.notEqual(await size.evaluate(el => getComputedStyle(el).appearance), "none");
  });

  test("Enter prefers a valid typed namespace over a sole substring during incomplete discovery", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].namespace = "staging-prod";
    await page.route("**/api/v1/managed-namespaces*", r =>
      r.fulfill({ status: 403, json: { message: "Restricted" } }));
    await page.goto(base + "/#/vms");
    await page.locator(".topbar .scope").click();
    const search = page.getByRole("searchbox", { name: "Search namespaces" });
    await search.fill("staging");
    await page.getByRole("button", { name: "staging-prod", exact: true }).first().waitFor();
    const manual = page.getByRole("button", { name: "staging", exact: true });
    await manual.waitFor();
    assert.equal(await manual.getAttribute("aria-description"), "Open by name");
    await search.press("Enter");
    await page.waitForURL(/namespace=staging$/);
  });

  test("ready external DNS separates provider status from controller diagnostics", async (t) => {
    const { page } = await dnsFixture(t, { external: true, mode: "git", count: 0 });
    await page.goto(base + "/#/dns");
    await page.getByText(/Provider publication has not been checked/).waitFor();
    const diagnostic = page.getByText("Watching all namespaces", { exact: false });
    assert.equal(await diagnostic.isVisible(), false);
    await page.getByText("Controller details", { exact: true }).click();
    await diagnostic.waitFor();
    await page.locator(".dns-records a").first().click();
    await page.waitForURL(/tab=domains/);
  });

  test("phone rollouts surface off-page failures and retain clear scope and pagination", async (t) => {
    const { page } = await fixture(t);
    await page.route("**/api/v1/operations/rollouts*", (r) =>
      r.fulfill({ json: {
        state: "available", sources: [],
        items: Array.from({ length: 152 }, (_, i) => ({
          namespace: "monitoring", kind: "Deployment", name: "service-" + i,
          uid: String(i), health: i === 151 ? "Failed" : "Ready", ready: i === 151 ? 0 : 1, desired: 1,
        })),
      }}),
    );
    await page.setViewportSize({ width: 320, height: 640 });
    await page.goto(base + "/#/rollouts");
    await page.locator("[data-rollout]").first().waitFor();
    assert.ok(await page.locator("tbody tr").count() >= 3, "Show three short workloads at 320px");
    const scope = page.locator(".topbar button.scope");
    assert.equal((await scope.innerText()).trim(), "All namespaces");
    assert.ok((await page.locator("[data-rollout]").first().boundingBox()).height >= 44);
    const failed = page.getByRole("button", { name: "1 failed" });
    await failed.click();
    assert.equal(await page.locator("[data-rollout]").count(), 1);
    await page.locator('[data-rollout="151"]').waitFor();
    assert.equal(await failed.getAttribute("aria-pressed"), "true");
    await failed.click();
    await page.locator(".table-filters").click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Health").selectOption("Failed");
    await dialog.getByRole("button", { name: "Done" }).click();
    await page.locator('[data-rollout="151"]').waitFor();
    await failed.click();
    await page.goto(base + "/#/rollouts?namespace=long-namespace-with-a-common-prefix-prod");
    const picker = page.getByLabel("Colour theme", { exact: true });
    await picker.selectOption("dark");
    assert.ok(await picker.evaluate((field) =>
      field.parentElement.scrollWidth <= field.parentElement.clientWidth
    ));
    const refresh = page.locator(".page-actions").getByRole("button", { name: "Refresh" });
    assert.equal(await refresh.innerText(), "");
    await refresh.focus();
    await page.getByRole("tooltip").getByText(/^Read /).waitFor();
    await page.keyboard.press("Escape");
    assert.equal(await page.getByRole("tooltip").count(), 0);
    const suffix = scope.getByText(/-prod$/, { exact: true }).last();
    await suffix.waitFor();
    assert.ok(await suffix.evaluate((el) => el.scrollWidth <= el.clientWidth));
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  });

  test("interrupted rollout confirmation makes the uncertainty explicit and discards the token", async (t) => {
    const { page, reply } = await storageFixture(t);
    const workload = {
      namespace: "lab", kind: "Deployment", name: "web", uid: "web-id",
      generation: 3, observedGeneration: 3, strategy: "RollingUpdate",
      health: "Ready", desired: 1, ready: 1, available: 1, updated: 1,
    };
    await reply("operations/rollouts/lab/Deployment/web*", {
      workload, restart: true, revisions: [], pods: [],
      historyState: "available", podState: "available",
    });
    const writes = [];
    await page.route("**/namespaces/lab/operations/rollouts/Deployment/web", (route) => {
      const draft = route.request().postDataJSON();
      writes.push(draft);
      if (draft.confirm) return route.abort("failed");
      return route.fulfill({ json: {
        state: "review", token: "review-" + writes.length, impact: ["Replace Pods"],
        expires: Math.floor(Date.now() / 1000) + 300,
      }});
    });
    await page.goto(base + "/#/rollouts?scope=lab&kind=Deployment&workload=web");
    await opButton(page, "Review restart").click();
    await opButton(page, "Run admission review").click();
    await page.getByLabel("Type web to confirm").fill("web");
    await opButton(page, "Confirm restart").click();
    await page.getByText(/Outcome unknown.*check its generation/).waitFor();
    assert.equal(await page.getByLabel("Type web to confirm").count(), 0);
    await opButton(page, "Run admission review").click();
    assert.equal(await page.getByLabel("Type web to confirm").inputValue(), "");
    assert.equal(writes.length, 3);
    assert.equal(writes[2].confirm, undefined);
    await page.keyboard.press("Escape");
    await page.getByRole("dialog").waitFor({ state: "hidden" });
  });
}
