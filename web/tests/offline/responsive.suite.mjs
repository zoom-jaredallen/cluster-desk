import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { networkFixture } from "../fixtures/network.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("RC41 split packed guest addresses and keep tools accessible on phones", async (t) => {
    const { page, vms } = await fixture(t);
    vms[0].interfaces = [
      {
        name: "net1",
        address:
          "fe80::1, 192.0.2.12, " +
          Array.from(
            { length: 9 },
            (_, i) => "2001:db8:100:200:300:400:500:" + i,
          ).join(", "),
      },
      { name: "lan", address: "192.0.2.12" },
    ];
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(base + "/#/vms");
    const vm = page.getByRole("button", { name: "pi-vm", exact: true });
    await vm.waitFor();
    const count = page.getByRole("button", { name: /View all 11 addresses/ });
    assert.equal(await count.count(), 1);
    assert.ok(
      (await vm.locator("xpath=ancestor::tr").boundingBox()).height <= 72,
    );
    await page.evaluate(() =>
      Object.defineProperty(navigator, "clipboard", {
        value: { writeText: async (ip) => (window.lastIP = ip) },
      }),
    );
    await page
      .getByRole("button", { name: "Copy 192.0.2.12", exact: true })
      .click();
    assert.equal(await page.evaluate(() => window.lastIP), "192.0.2.12");
    await count.click();
    await page
      .getByRole("dialog")
      .getByText("2001:db8:100:200:300:400:500:8", { exact: true })
      .waitFor();
    await page.keyboard.press("Escape");
    await page.setViewportSize({ width: 390, height: 844 });
    await page.waitForTimeout(180);
    // Keep the existing telemetry warning visible. Measure the list separately.
    const warning = await page.locator("details.warnings").first().boundingBox();
    const firstRow = await vm.locator("xpath=ancestor::tr").boundingBox();
    assert.ok(warning && firstRow.y < 340 + warning.height);

    assert.equal(
      await page.getByRole("button", { name: "VM pools" }).isVisible(),
      false,
    );
    await page.getByRole("button", { name: "More VM tools" }).click();
    await page.getByRole("button", { name: "VM pools" }).waitFor();
    await page.getByRole("button", { name: "Explorer", exact: true }).waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  });
  test("RC41 dashboard surfaces threshold breaches before opening checks", async (t) => {
    const { page, nodes } = await fixture(t);
    Object.assign(nodes[0], { memoryUsedGiB: 3.6, cpuUsedCores: 0.2 });
    await page.goto(base + "/#/dashboard");
    await page.getByText("Resource checks", { exact: false }).first().waitFor();
    assert.ok(
      await page
        .getByRole("button", { name: /pi5.*Memory 90.0%/ })
        .first()
        .isVisible(),
    );
    assert.equal(await page.locator(".trend-grid").count(), 0);
  });

  test("Responsive foundation keeps inventory usable from phone to 5K", async (t) => {
    const { page } = await fixture(t);
    await page.goto(base + "/#/vms");
    await page.locator(".vm-inventory tbody tr").first().waitFor();
    for (const colorScheme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme });
      let previous = 0;
      for (const [width, height] of [
        [320, 640],
        [390, 844],
        [430, 932],
        [768, 1024],
        [1024, 768],
        [1366, 768],
        [1440, 900],
        [1920, 1080],
        [2560, 1440],
        [3440, 1440],
        [3840, 2160],
        [5120, 2880],
      ]) {
        await page.setViewportSize({ width, height });
        await page.waitForTimeout(120);
        const sizes = await page.evaluate(() => {
          const table = document.querySelector(".vm-inventory .table-wrap");
          return [
            document.documentElement.scrollWidth,
            table.clientWidth,
            table.scrollWidth,
          ];
        });
        assert.ok(sizes[0] <= width, JSON.stringify(sizes));
        assert.ok(sizes[2] <= sizes[1] + 1, JSON.stringify(sizes));
        if (width >= 1920) {
          assert.ok(sizes[1] > previous, JSON.stringify(sizes));
          previous = sizes[1];
        }
      }
    }
  });

  test("Responsive foundation keeps touch filters and keyboard actions reachable", async (t) => {
    const { page } = await fixture(t, { touch: true });
    for (const view of ["disks", "workloads"]) {
      await page.goto(base + "/#/" + view);
      const filters = page.locator(".table-filters").first();
      await filters.tap();
      await page.locator(".grid-tools select").first().waitFor();
      await filters.tap();
      const row = await page.locator("tbody tr").first().boundingBox();
      assert.ok(row && row.y < 490, JSON.stringify(row));
    }
    await page.goto(base + "/#/vms");
    await page.locator(".tray-toggle").waitFor();
    await page.locator("main .search input").first().focus();
    for (let i = 0; i < 32; i++) {
      await page.keyboard.press("Tab");
      const state = await page.evaluate(() => {
        const e = document.activeElement;
        if (!e.closest("main")) return null;
        return [
          e.getBoundingClientRect().bottom,
          document.querySelector(".vm-tray").getBoundingClientRect().top,
          e.outerHTML.slice(0, 100),
        ];
      });
      if (!state) break;
      assert.ok(state[0] <= state[1] + 1, JSON.stringify(state));
    }
  });
  test("Responsive foundation supports a keyboard-adjustable explorer at 5K Retina", async (t) => {
    const { page } = await fixture(t, { deviceScaleFactor: 2 });
    await page.setViewportSize({ width: 2560, height: 1440 });
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "Explorer", exact: true }).click();
    const handle = page.getByRole("separator", { name: "Explorer width" });
    await handle.press("End");
    assert.equal((await page.locator(".vm-tree").boundingBox()).width, 480);
    await page.reload();
    await handle.waitFor();
    assert.equal(await handle.getAttribute("aria-valuenow"), "480");
    await page
      .locator(".vm-inventory tbody input[type=checkbox]")
      .first()
      .check();
    await page
      .getByRole("complementary", { name: "Selected virtual machine" })
      .waitFor();
    await handle.press("Home");
    assert.equal(await handle.getAttribute("aria-valuenow"), "210");
  });

  test("Responsive foundation keeps risk and section navigation available at 320px", async (t) => {
    const { page, reply, certificate } = await networkFixture(t, "viewer");
    await reply("certificates?*", { state: "available", items: [certificate] });
    await page.setViewportSize({ width: 320, height: 640 });
    await page.goto(base + "/#/certificates?namespace=lab");
    const risk = page.getByLabel("Certificate risk", { exact: true });
    await risk.waitFor();
    const row = await page.locator("main tbody tr").first().boundingBox();
    assert.ok(row && row.y < 520, JSON.stringify(row));
    await risk.selectOption({ index: 1 });
    assert.ok(page.url().includes("risk="));
    await page
      .getByLabel("Certificate section", { exact: true })
      .selectOption("health");
    assert.ok(page.url().includes("tab=health"));
  });
}
