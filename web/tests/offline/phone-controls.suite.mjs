import { test } from "node:test";
import assert from "node:assert/strict";
import { access, adminReport, administration } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";

export default function register() {
  test("VM power controls expose pause directly and describe it before any write", async (t) => {
    const { page } = await fixture(t);
    await access(page, "administrator");
    const writes = await administration(page, {
      ...adminReport,
      name: "pi-vm",
      uid: "vm-running",
      instanceUID: "running-boot",
      instanceVersion: "24",
      actions: ["pause", "restart"],
    });
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "pi-vm", exact: true }).click();
    const bar = page.getByRole("group", { name: "VM actions" });
    const pause = bar.getByRole("button", { name: "Pause", exact: true });
    await page.setViewportSize({ width: 320, height: 720 });
    await pause.waitFor();
    const positions = await bar
      .locator("button:visible")
      .evaluateAll((buttons) =>
        buttons.map((b) => Math.round(b.getBoundingClientRect().top)),
      );
    assert.equal(new Set(positions).size, 1);
    await pause.focus();
    await page.getByRole("tooltip").getByText("Pause", { exact: true }).waitFor();
    assert.equal(await pause.innerText(), "");
    await page.keyboard.press("Escape");
    assert.equal(await page.getByRole("tooltip").count(), 0);
    await pause.click();
    await page.getByRole("button", { name: "Pause 1 VM" }).waitFor();
    assert.equal(writes.length, 0);
  });
  test("icon tools show names on focus and touch hold without activating", async (t) => {
    const { page } = await fixture(t, { touch: true });
    await access(page, "administrator");
    await page.goto(base + "/#/disks");
    const add = page.getByRole("button", { name: "Create blank disk" });
    await add.focus();
    await page.getByRole("tooltip").getByText("Create blank disk").waitFor();
    await page.keyboard.press("Escape");
    await add.blur();
    assert.ok((await add.boundingBox()).height >= 44);
    const box = await add.boundingBox();
    const touch = await page.context().newCDPSession(page);
    await touch.send("Input.dispatchTouchEvent", {
      type: "touchStart",
      touchPoints: [{ x: box.x + 15, y: box.y + 15 }],
    });
    await page.getByRole("tooltip").waitFor();
    await touch.send("Input.dispatchTouchEvent", {
      type: "touchEnd",
      touchPoints: [],
    });
    assert.equal(await page.getByRole("dialog").count(), 0);
    await add.tap();
    await page.getByRole("dialog").waitFor();
  });

  test("short phones keep claim paging visible and move filters into a drawer", async (t) => {
    const { page, reply } = await storageFixture(t);
    await page.setViewportSize({ width: 320, height: 640 });
    await reply("storage/claims*", {
      state: "available",
      items: Array.from({ length: 30 }, (_, i) => ({
        uid: String(i), namespace: "lab", name: "claim-" + i,
        phase: i === 5 ? "Pending" : "Bound", storageClass: "local",
        requested: "1Gi", capacity: "1Gi",
      })),
    });
    await page.goto(base + "/#/storage");
    const filters = page.getByRole("button", { name: "Filters", exact: true });
    await filters.waitFor({timeout: 4000});
    await page.waitForFunction(() => {
      const pager = document.querySelector(".pager");
      const tray = document.querySelector(".vm-tray");
      return pager && pager.getBoundingClientRect().bottom <= (tray?.getBoundingClientRect().top ?? innerHeight);
    }, undefined, {timeout: 4000});
    await filters.click();
    const drawer = page.getByRole("dialog");
    await drawer.getByLabel("Status", { exact: true }).selectOption("Pending");
    await drawer.getByRole("button", { name: "Done" }).click();
    await page.getByRole("link", { name: "claim-5", exact: true }).waitFor();
    await page.getByRole("button", { name: "Filters (1)" }).click();
    await page.setViewportSize({ width: 1366, height: 800 });
    await drawer.waitFor({ state: "hidden" });
    assert.equal(await page.getByLabel("Status", { exact: true }).inputValue(), "Pending");
  });
}
