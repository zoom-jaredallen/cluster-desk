import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageReview } from "../fixtures/storage.mjs";

export default function register() {
  test("resource workspace keeps the filtered disk route and refuses a replacement", async (t) => {
    const { page, disks, calls } = await fixture(t);
    await page.goto(base + "/#/disks?namespace=lab");
    await page.getByLabel("Search resources").fill("root");
    // Wait for Playwright to observe the history.replaceState event before
    // capturing the return URL. The input event can arrive first on Linux.
    await page.waitForURL((url) =>
      new URLSearchParams(url.hash.split("?")[1]).get("q") === "root",
    );
    const original = page.url();
    await page.getByRole("button", { name: "root", exact: true }).click();
    await page.getByRole("heading", { level: 1, name: "root" }).waitFor();
    assert.match(page.url(), /uid=disk-root/);
    assert.equal(await page.getByRole("dialog").count(), 0);
    await page.reload();
    await page.getByRole("button", { name: "Attach to VM" }).waitFor();
    await page
      .getByRole("navigation", { name: "Breadcrumb" })
      .getByRole("link", { name: "Back to Disks" })
      .click();
    await page.waitForURL(original);
    assert.equal(await page.getByLabel("Search resources").inputValue(), "root");
    await page.goBack();
    disks[0].uid = "different";
    await page.reload();
    await page.getByRole("heading", { name: "Resource unavailable" }).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Attach to VM" }).count(),
      0,
    );
    assert.equal(calls.filter((c) => c.method !== "GET").length, 0);
  });

  test("Host nodes compare usage without treating missing readings as zero", async (t) => {
    const { page, nodes } = await fixture(t);
    nodes.push({
      ...nodes[0], name: "worker", cpuUsedCores: 0, memoryUsedGiB: 5,
      capacityBasis: "allocatable",
    });
    await page.goto(base + "/#/nodes");
    const host = page.getByRole("row").filter({ hasText: "worker" });
    await host.waitFor();
    assert.match(await host.innerText(), /125%/);
    assert.match(await host.innerText(), /\b0%/);
    const missing = page.getByRole("row").filter({ hasText: "pi5" });
    assert.doesNotMatch(await missing.innerText(), /0%/);
    assert.match(await missing.innerText(), /Unavailable/);
    await page.getByRole("button", { name: "worker", exact: true }).click();
    await page.getByRole("heading", { name: "worker" }).waitFor();
    assert.match(await page.locator("main").innerText(), /allocatable/i);
    assert.match(await page.locator("main").innerText(), /125%/);
  });

  test("resource workspace links hosts and guests while retaining namespace scope", async (t) => {
    const { page } = await fixture(t, { touch: true });
    await page.goto(base + "/#/nodes?namespace=lab");
    await page.getByRole("button", { name: "pi5", exact: true }).click();
    await page.getByRole("heading", { level: 1, name: "pi5" }).waitFor();
    await page.getByRole("main").getByRole("link", { name: /pi-vm/ }).click();
    assert.match(page.url(), /uid=vm-running/);
    assert.match(page.url(), /namespace=lab/);
    await page.goBack();
    await page.getByRole("heading", { level: 1, name: "pi5" }).waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  });

  test("resource workspace preserves module kind filters and checks UID, kind and scope before displaying an item", async (t) => {
    const { page, calls } = await fixture(t, { writable: false });
    const item = {
      namespace: "lab",
      kind: "Deployment",
      name: "worker",
      uid: "deployment-v1",
      status: "Ready",
      detail: "Original deployment",
      fields: {},
    };
    await page.route("**/api/v1/modules/workloads*", (r) =>
      r.fulfill({ json: { module: "workloads", warnings: [], items: [item] } }),
    );
    const parent = base + "/#/workloads?namespace=lab&kind=Deployment";
    await page.goto(parent);
    await page.getByRole("button", { name: "worker", exact: true }).click();
    await page.getByRole("heading", { level: 1, name: "worker" }).waitFor();
    const url = page.url();
    assert.match(url, /itemKind=Deployment/);
    await page.getByRole("link", { name: "Back to Workloads" }).click();
    await page.waitForURL(parent);
    for (const changed of [
      url.replace("target=lab", "target=other"),
      url.replace("itemKind=Deployment", "itemKind=Pod"),
      url.replace("uid=deployment-v1", "uid=stale"),
    ]) {
      await page.goto(changed);
      await page.getByRole("heading", { name: "Resource unavailable" }).waitFor();
      assert.equal(await page.getByText("Original deployment").count(), 0);
    }
    assert.equal(calls.filter((c) => c.method !== "GET").length, 0);
  });
  test("resource workspace preserves a failed expansion in a focused drawer and closes on success", async (t) => {
    const { page, disks } = await fixture(t, { touch: true });
    Object.assign(disks[0], { claimRequest: "24Gi", provisioningNode: "pi5" });
    let writes = 0;
    await page.route("**/disks/root/management**", (r) => {
      if (r.request().method() === "GET")
        return r.fulfill({ json: storageReview });
      assert.equal(r.request().postDataJSON().capacityGiB, 30);
      return ++writes === 1
        ? r.fulfill({
            status: 422,
            json: { message: "Review requested capacity" },
          })
        : r.fulfill({ status: 202, json: {} });
    });
    await page.goto(
      base + "/#/disks?namespace=lab&item=root&target=lab&uid=disk-root",
    );
    await page.getByRole("button", { name: "Expand claim" }).waitFor();
    assert.match(
      await page.getByRole("link", { name: /View claim/ }).getAttribute("href"),
      /scope=lab&claim=root/,
    );
    assert.match(
      await page
        .getByRole("link", { name: "pi5", exact: true })
        .getAttribute("href"),
      /item=pi5/,
    );
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    assert.ok(await page.getByRole("button",{name:"Create VM from disk"}).evaluate(el=>el.scrollWidth<=el.clientWidth));
    if (process.env.RESOURCE_SHOTS) {
      for (const width of [320, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        await page.screenshot({
          path: process.env.RESOURCE_SHOTS + "-" + width + ".png",
          fullPage: true,
        });
      }
      await page.setViewportSize({ width: 320, height: 720 });
    }
    await page.getByRole("button", { name: "Expand claim" }).click();
    const d = page.getByRole("dialog", { name: "Expand claim" });
    await d.getByLabel(/New claim size/).fill("30");
    await d.getByRole("button", { name: "Request expansion" }).click();
    await d.getByText("Review requested capacity").waitFor();
    assert.equal(await d.getByLabel(/New claim size/).inputValue(), "30");
    await d.getByRole("button", { name: "Request expansion" }).click();
    await d.waitFor({ state: "detached" });
    await page.getByText(/Expansion requested/).waitFor();
    await page.getByRole("button", { name: "Expand claim" }).waitFor();
    assert.equal(writes, 2);
  });

  test("workload edits retain the draft after input validation fails", async (t) => {
    const { page } = await fixture(t);
    const item = {
      namespace: "lab",
      kind: "Deployment",
      name: "worker",
      uid: "deployment-v1",
      status: "Ready",
      detail: "Original deployment",
      fields: {},
    };
    await page.route("**/api/v1/modules/workloads*", (r) =>
      r.fulfill({ json: { module: "workloads", warnings: [], items: [item] } }),
    );
    await page.route("**/workloads/deployments/worker", (r) =>
      r.fulfill({
        json: {
          ...item,
          resourceVersion: "1",
          actions: ["scale"],
          containers: [],
          replicas: 1,
          revisions: [],
        },
      }),
    );
    await page.route("**/workloads/deployments/worker/actions", (r) =>
      r.fulfill({
        status: 422,
        json: { message: "Choose a smaller replica count." },
      }),
    );
    await page.goto(base + "/#/workloads?namespace=lab");
    await page.getByRole("button", { name: "worker", exact: true }).click();
    await page.getByRole("button", { name: "Scale", exact: true }).click();
    const d = page.getByRole("dialog");
    await d.getByLabel("Desired replicas").fill("99");
    await d.getByRole("button", { name: "Confirm scale" }).click();
    await d
      .getByRole("alert")
      .filter({ hasText: "Choose a smaller replica count." })
      .waitFor();
    assert.equal(await d.getByLabel("Desired replicas").inputValue(), "99");
  });
  test("inventory presentation persists per table and explicit URL order wins", async (t) => {
    const { page } = await fixture(t);
    await page.goto(base + "/#/disks?namespace=lab");
    const settings = page.getByRole("button", {
      name: "Table settings for disks",
    });
    await settings.click({ timeout: 3000 });
    await page.getByLabel("Compact rows").check();
    await page.getByLabel("Show Storage class").uncheck();
    await page.getByLabel("Capacity width").selectOption("240");
    await page.getByRole("button", { name: "Move Capacity earlier" }).click();
    await page.getByLabel("Group rows by").selectOption("status");
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Sort by Capacity" }).click();
    await page.goto(base + "/#/nodes");
    await page.getByRole("button", { name: "Table settings for nodes" }).click();
    assert.equal(await page.getByLabel("Compact rows").isChecked(), false);
    await page.keyboard.press("Escape");
    await page.goto(base + "/#/disks?namespace=lab");
    await page.locator('th[aria-sort="ascending"]').waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Sort by Storage class" }).count(),
      0,
    );
    assert.match(await page.locator("thead th:has(button)").nth(1).innerText(), /Capacity/);
    await settings.click();
    assert.ok(await page.getByLabel("Compact rows").isChecked());
    assert.equal(await page.getByLabel("Capacity width").inputValue(), "240");
    assert.equal(await page.getByLabel("Group rows by").inputValue(), "status");
    await page.keyboard.press("Escape");
    await page.goto(base + "/#/disks?sort=capacity:desc");
    await page.locator('th[aria-sort="descending"]').waitFor();
    await settings.click();
    await page.getByRole("button", { name: "Reset view" }).click();
    assert.ok(await page.getByLabel("Show Storage class").isChecked());
    assert.equal(await page.getByLabel("Capacity width").inputValue(), "0");
    assert.equal(await page.getByLabel("Group rows by").inputValue(), "");
    await page.keyboard.press("Escape");
    assert.equal(await page.locator("th[aria-sort]").count(), 0);
  });

  test("VM bulk review excludes selected rows outside the page until explicitly included", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].status = "Stopped";
    const writes = [];
    await page.route("**/vms/*/start", (r) => {
      writes.push(r.request().headers()["x-clusterdesk-vm-uid"]);
      return r.fulfill({ status: 202 });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByLabel("Select VMs on this page").check();
    await page.getByLabel("Search resources").fill("debian-test");
    await page
      .getByRole("button", { name: "Show selected" })
      .click({ timeout: 3000 });
    await page
      .getByRole("dialog")
      .getByText("lab/pi-vm", { exact: true })
      .waitFor();
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Start", exact: true }).click();
    await page.getByText("1 eligible · 1 skipped").waitFor();
    const include = page.getByLabel("Include 1 selected VM outside this page");
    await include.check();
    await page.getByText("2 eligible · 0 skipped").waitFor();
    await include.uncheck();
    await page.getByRole("button", { name: "Start 1 VM", exact: true }).click();
    await page.getByText("Accepted", { exact: true }).waitFor();
    assert.deepEqual(writes, ["vm-stopped"]);
  });

  test("VM inventories keep optional navigation and display defaults without keeping selections", async (t) => {
    const { page, vms } = await fixture(t);
    for (let i = 0; i < 19; i++)
      vms.push({ ...vms[0], name: "node-" + i, uid: "node-" + i });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Explorer", exact: true }).click();
    await page
      .getByRole("complementary", { name: "VM inventory explorer" })
      .waitFor();
    await page.getByRole("button", { name: "Collapse inventory" }).click();
    await page
      .getByLabel("Rows per page for virtual machines")
      .selectOption("10");
    await page
      .getByRole("button", { name: "Table settings for virtual machines" })
      .click();
    await page.getByLabel("Show Guest architecture").uncheck();
    await page.getByLabel("Compact rows").check();
    await page.getByRole("button", { name: "Done", exact: true }).click();
    await page.getByRole("button", { name: /Stopped 1/ }).click();
    await page.getByLabel("Select lab/debian-test").check();
    await page.goto(base + "/#/vms?namespace=lab");
    await page.reload();
    await page.getByText("Page 1 of 3").waitFor();
    assert.equal(
      await page.getByRole("group", { name: "VM actions" }).count(),
      0,
    );
    assert.equal(
      await page
        .getByRole("button", { name: "Sort by Guest architecture" })
        .count(),
      0,
    );
    assert.equal(await page.locator(".resource-grid.table-dense").count(), 1);
    await page
      .getByRole("button", { name: "Open guest settings" })
      .first()
      .focus();
    await page.getByRole("tooltip").getByText("lab/pi-vm").waitFor();
    await page.keyboard.press("Escape");
    assert.equal(await page.getByRole("tooltip").count(), 0);
  });

  test("a favourite follows the active scope without losing its resource identity", async t=>{
   const {page}=await fixture(t);
   await page.goto(base+"/#/disks");
   await page.getByRole("button",{name:"Favourite resource",exact:true}).first().click();
   await page.goto(base+"/#/favourites?namespace=lab");
   const link=page.locator("main").getByRole("link",{name:/root/});
   await link.click();
   await page.waitForURL(/item=root/);
   const q=new URLSearchParams(page.url().split("?")[1]);
   assert.equal(q.get("namespace"),"lab");
   assert.equal(q.get("uid"),"disk-root");
   await page.goto(base+"/#/favourites?namespace=other");
   await page.getByText("Unavailable in this scope").waitFor();
   assert.equal(await page.locator("main").getByRole("link",{name:/root/}).count(),0);
  });
}
