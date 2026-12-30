import { test } from "node:test";
import assert from "node:assert/strict";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("table sorting survives reload, filters combine, and VM selections stay bound", async (t) => {
    const { page } = await fixture(t);
    await page.goto(base + "/#/vms?namespace=lab");
    const sort = page.getByRole("button", {
      name: "Sort by Virtual machine",
      exact: true,
    });
    await page.getByLabel("Select lab/pi-vm", { exact: true }).check();
    await sort.click();
    assert.equal(await page.locator('th[aria-sort="ascending"]').count(), 1);
    assert.equal(
      await page.locator("tbody .resource-name").first().innerText(),
      "debian-test",
    );
    assert(
      await page.getByLabel("Select lab/pi-vm", { exact: true }).isChecked(),
    );
    await sort.click();
    await page.reload();
    await page.locator('th[aria-sort="descending"]').waitFor();
    assert.equal(
      await page.locator("tbody .resource-name").first().innerText(),
      "pi-vm",
    );
    await page.getByRole("button", { name: "Filters", exact: true }).click();
    await page.getByLabel("Host architecture filter").selectOption("arm64");
    await page.getByLabel("Search resources").fill("running root");
    assert.equal(await page.locator("tbody tr").count(), 1);
    await page.getByLabel("Filter status").selectOption("Stopped");
    await page.getByText("No resources match these filters.").waitFor();
    await page.getByRole("button", { name: "Clear filters" }).click();
    assert.equal(await page.locator("tbody tr").count(), 2);
  });
  test("disk sizes sort by capacity and mobile retains all fields and ordering", async (t) => {
    const { page, disks } = await fixture(t);
    for (const [name, capacity] of [
      ["small", "512Mi"],
      ["large", "1Ti"],
      ["unknown", ""],
    ])
      disks.push({ ...disks[0], name, uid: name, capacity });
    await page.goto(base + "/#/disks?namespace=lab");
    await page
      .getByRole("button", { name: "Sort by Capacity", exact: true })
      .click();
    const names = () => page.locator("tbody .resource-name").allInnerTexts();
    assert.deepEqual(await names(), ["small", "root", "large", "unknown"]);
    await page.setViewportSize({ width: 320, height: 844 });
    const heights = await page
      .locator(".page-actions button")
      .evaluateAll((buttons) => buttons.map((button) => button.offsetHeight));
    assert.equal(new Set(heights).size, 1);
    assert.ok(heights[0] >= 44);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByRole("button", { name: "Filters", exact: true }).click();
    await page.getByLabel("Order disks").selectOption("capacity:desc");
    assert.deepEqual(await names(), ["large", "root", "small", "unknown"]);
    assert(
      await page
        .locator("tbody tr")
        .first()
        .getByText("longhorn", { exact: true })
        .isVisible(),
    );
    assert(
      await page
        .locator(".table-wrap")
        .evaluate((e) => e.scrollWidth <= e.clientWidth),
    );
  });

  test("dashboard sorts the entire host inventory before paging and keeps storage independent", async (t) => {
    const { page, nodes } = await fixture(t);
    for (let n = 1; n <= 12; n++)
      nodes.push({ ...nodes[0], name: "host-" + n, cpuUsedCores: n });
    await page.goto(base);
    const hosts = page.getByRole("table", { name: "dashboard hosts" });
    const cpu = hosts.getByRole("button", { name: "Sort by CPU", exact: true });
    await cpu.press("Enter");
    await cpu.press("Space");
    assert.equal(
      await hosts.locator("tbody .resource-name").first().innerText(),
      "host-12",
    );
    await page.getByLabel("Rows per page for dashboard hosts").selectOption("25");
    assert.equal(await hosts.locator("tbody tr").count(), 13);
    assert.equal(
      await hosts.locator("tbody .resource-name").last().innerText(),
      "pi5",
    );
    await page.getByLabel("Search dashboard hosts").fill("host-12");
    await page.getByLabel("Search storage classes").fill("missing");
    assert.equal(await hosts.locator("tbody tr").count(), 1);
    assert.equal(
      await page
        .getByRole("table", { name: "storage classes" })
        .locator("tbody tr")
        .count(),
      0,
    );
  });
  test("platform tables combine access and status filters and keep details on mobile", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const items = ["release-10", "release-2"].map((name, i) => ({
      name,
      uid: name,
      resourceVersion: "1",
      status: "Ready",
      chart: "podinfo",
      version: "6.9.2",
      detail: "",
      actions: i ? ["update"] : [],
    }));
    await page.route("**/management/helmreleases*", (r) =>
      r.fulfill({ json: { canCreate: true, items } }),
    );
    await page.goto(base + "/#/helmreleases?namespace=lab");
    await page.getByRole("button", { name: "Sort by Name", exact: true }).click();
    assert.equal(
      await page.locator("tbody .resource-name").first().innerText(),
      "release-2",
    );
    await page.getByLabel("Filter access").selectOption("Manage");
    await page.getByLabel("Filter status").selectOption("Ready");
    await page.getByLabel("Search Helm releases").fill("podinfo 6.9");
    await page.setViewportSize({ width: 375, height: 812 });
    assert.equal(await page.locator("tbody tr").count(), 1);
    await page.getByText("podinfo 6.9.2", { exact: true }).waitFor();
    assert(
      await page
        .locator(".table-wrap")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
    );
  });

  test("large filters are searchable and long workload details stay available on desktop and mobile", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const items = Array.from({ length: 180 }, (_, i) => ({
      namespace: "production",
      name: "payments-worker-" + i,
      kind: "Deployment",
      status: "Condition " + i,
      detail:
        "Containers compute · Node worker-06 · Owner " +
        "reconciliation-controller-".repeat(6) +
        i,
      fields: {},
    }));
    await page.route("**/api/v1/modules/workloads*", (r) =>
      r.fulfill({ json: { module: "workloads", warnings: [], items } }),
    );
    await page.goto(base + "/#/workloads");
    const trigger = page.getByRole("button", { name: /Filter status,/ });
    await trigger.waitFor();
    const kind = page.locator(".resource-kind").first();
    assert.ok(
      await kind.evaluate(
        (el) =>
          el.clientHeight <= parseFloat(getComputedStyle(el).lineHeight) * 1.1,
      ),
    );
    await page.setViewportSize({ width: 375, height: 812 });
    await page.getByRole("button", { name: /^Filters/ }).click();
    await trigger.click();
    const drawer = page.getByRole("dialog");
    assert.equal(await drawer.locator(".ns-option").count(), 11);
    await drawer.getByRole("searchbox").fill("Condition 179");
    await drawer.getByRole("searchbox").press("Enter");
    await page.waitForURL(/status=Condition\+179/);
    await page.reload();
    await page.getByRole("button", { name: "payments-worker-179" }).click();
    await page.getByRole("article").getByText(items[179].detail, { exact: true }).waitFor();
    assert.ok(await page.getByRole("article").evaluate((el) => el.scrollWidth <= el.clientWidth));
    await page.getByRole("link",{name:"Back to Workloads"}).click();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await page.getByRole("button", { name: /^Filters/ }).click();
    await trigger.click();
    await drawer.getByText("All statuses", { exact: true }).click();
    await trigger.focus();
    await page.locator(".grid-foot [role=status]").filter({ hasText: /of 180$/ }).waitFor();
    await page.locator(".pager").getByRole("button", { name: "Next" }).click();
    await page.getByText(/Page 2 of /).waitFor();
  });
}
