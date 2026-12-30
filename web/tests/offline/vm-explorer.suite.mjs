import { test } from "node:test";
import assert from "node:assert/strict";
import { adminReport, administration } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { vmTab } from "../fixtures/vm.mjs";

export default function register() {
  test("RC19 explorer, saved views, inspector, direct links and stale identities", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].application = "edge-gateway-qualification-long-name";
    vms[0].interfaces = [{ name: "default", address: "192.0.2.11" }];
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "Explorer", exact: true }).click();
    await page.getByRole("button", { name: "Toggle lab" }).click();
    await page.locator(".vm-app").filter({ hasText: "edge" }).click();
    await page.getByRole("button", { name: "Saved views", exact: true }).click();
    await page.getByLabel("View name").fill("Edge guests");
    await page.getByRole("button", { name: "Save current view" }).click();
    await page.getByRole("link", { name: "Edge guests" }).click();
    await page.getByRole("button", { name: "Inspector", exact: true }).click();
    await page.getByText(/Single visible ARM64 host/).waitFor();
    await page.setViewportSize({ width: 320, height: 760 });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.getByRole("link", { name: "Full page" }).click();
    await vmTab(page, "Hardware");
    await page.reload();
    await page.getByRole("heading", { name: "Compute and placement" }).waitFor();
    assert.match(page.url(), /uid=vm-running/);
    vms[0].uid = "replacement";
    await page.getByRole("button", { name: "Refresh", exact: true }).click();
    await page.getByText(/no longer available under that identity/).waitFor();
    assert.equal(await page.locator(".vm-tabs").count(), 0);
  });
  test("RC19 restart stays requested until a ready replacement is observed across navigation", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].ready = true;
    const writes = await administration(page, {
      ...adminReport,
      instanceUID: "running-boot",
      instanceVersion: "21",
      actions: ["restart"],
    });
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select VMs on this page").check();
    await page.getByRole("button", { name: "Restart", exact: true }).click();
    await page.getByText("1 eligible · 1 skipped").waitFor();
    await page.getByRole("button", { name: "Restart 1 VM" }).click();
    await page.getByRole("button", { name: "Done", exact: true }).click();
    await page.getByRole("button", { name: /Recent tasks/ }).click();
    await page
      .locator(".task-row")
      .getByText("Requested", { exact: true })
      .waitFor();
    await page
      .locator(".sidebar")
      .getByRole("link", { name: "Dashboard" })
      .click();
    await page.reload();
    await page.getByRole("button", { name: /Recent tasks/ }).click();
    await page
      .locator(".task-row")
      .getByText("Requested", { exact: true })
      .waitFor();
    vms[0].instanceUID = "new-boot";
    await page
      .locator(".task-row")
      .getByText("Observed", { exact: true })
      .waitFor({ timeout: 16000 });
    assert.equal(writes.length, 1);
  });
  test("RC19 bulk permission refusal and explicit embedded console on mobile", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.route("**/permissions/stop**", (r) =>
      r.fulfill({
        json: { allowed: false, state: "denied", reason: "Stop denied here" },
      }),
    );
    await page.goto(base + "/#/vms");
    await page.getByLabel("Select lab/pi-vm").check();
    await page.getByRole("button", { name: "Stop", exact: true }).click();
    await page.getByText("Stop denied here").waitFor();
    assert.ok(
      await page.getByRole("button", { name: "Stop 0 VMs" }).isDisabled(),
    );
    await page.getByRole("button", { name: "Cancel", exact: true }).click();
    await page.getByRole("button", { name: "Console", exact: true }).click();
    assert.equal(await page.locator("iframe").count(), 0);
    await page.route("**/console.html?**", (r) =>
      r.fulfill({ contentType: "text/html", body: "Console fixture" }),
    );
    await page.getByRole("button", { name: "Open serial" }).click();
    assert.match(
      await page.locator("iframe").getAttribute("src"),
      /instanceUID=running-boot/,
    );
    await vmTab(page, "Overview");
    await page.locator("iframe").waitFor({ state: "detached" });
    assert.equal(await page.locator("iframe").count(), 0);
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  });

  test("RC19 honors disabled devices on the running instance in both console menus", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].graphicsDisabled = true;
    const url =
      base + "/#/vms?namespace=lab&vm=pi-vm&uid=vm-running&pane=Console";
    await page.goto(url);
    await page
      .getByText("Graphical access is disabled on this instance.")
      .waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Open graphical" }).count(),
      0,
    );
    await page.getByRole("button", { name: "Open serial" }).waitFor();
    await page.getByRole("button", { name: "Connect", exact: true }).click();
    await page.getByRole("link", { name: /Serial console/ }).waitFor();
    assert.equal(
      await page.getByRole("link", { name: /Graphical console/ }).count(),
      0,
    );
    await page.getByRole("button", { name: "Native viewer and virtctl" }).click();
    await page.getByText("virtctl console -n lab pi-vm").waitFor();
    assert.equal(await page.getByText(/virtctl vnc/).count(), 0);
    vms[0].serialDisabled = true;
    await page.reload();
    await page.getByText("Serial access is disabled on this instance.").waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Open serial" }).count(),
      0,
    );
    assert.equal(await page.locator("iframe").count(), 0);
  });
}
