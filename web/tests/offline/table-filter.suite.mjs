import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

// The host facet displays an uppercase architecture. Observe that conversion
// separately from normalizing its result for search in this disposable page.
async function pickerCounts(page) {
  await page.addInitScript(() => {
    let display = 0, match = 0;
    const upper = String.prototype.toUpperCase, lower = String.prototype.toLowerCase;
    String.prototype.toUpperCase = function () {
      if (/^pick-\d+$/.test(this)) display++;
      return upper.call(this);
    };
    String.prototype.toLowerCase = function () {
      if (/^PICK-\d+$/.test(this)) match++;
      return lower.call(this);
    };
    window.takePickerCounts = () => {
      const counts = { display, match };
      display = match = 0;
      return counts;
    };
  });
  return () => page.evaluate(() => window.takePickerCounts());
}

export default function register() {
  for (const [width, colorScheme] of [[1440, "light"], [390, "dark"]]) {
    test("5000-option facet matches only an open search at " + width, async t => {
      const { page, nodes } = await fixture(t);
      await page.setViewportSize({ width, height: 900 });
      await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
      const counts = await pickerCounts(page);
      const host = nodes.pop();
      for (let i = 0; i < 5000; i++)
        nodes.push({ ...host, name: "node-" + i, arch: "pick-" + i });
      await page.goto(base);
      const trigger = page.getByRole("button", { name: /^Filter host architecture,/ });
      const picker = page.getByRole("dialog", { name: "Filter host architecture" });
      const input = picker.getByRole("searchbox");
      await trigger.waitFor();
      const cold = await counts();
      // Badge labels also use uppercase, but only for the visible host page.
      await page.getByLabel("Rows per page for dashboard hosts").selectOption("25");
      const closed = await counts();
      await trigger.click();
      await picker.getByText("1–10 of 5000", { exact: true }).waitFor();
      const open = await counts();
      await input.fill("   ");
      const blank = await counts();
      await picker.getByRole("button", { name: "Next" }).click();
      await picker.getByText("11–20 of 5000", { exact: true }).waitFor();
      const paged = await counts();
      await input.fill("  Pick-4999  ");
      await picker.getByText("1–1 of 1", { exact: true }).waitFor();
      const filtered = await counts();
      t.diagnostic(JSON.stringify({ cold, closed, open, blank, paged, filtered }));
      assert.equal(cold.match, 0);
      assert.equal(closed.match, 0);
      assert.ok(closed.display <= 25);
      for (const step of [open, blank, paged])
        assert.deepEqual(step, { display: 10, match: 0 });
      assert.deepEqual(filtered, { display: 5001, match: 5000 });
      await input.dispatchEvent("keydown", { key: "Enter", isComposing: true });
      assert.ok(await picker.isVisible());
      await input.press("Escape");
      // Chromium clears a non-empty search field before cancelling the dialog.
      assert.equal(await input.inputValue(), "");
      await input.press("Escape");
      await picker.waitFor({ state: "hidden" });
      assert.ok(await trigger.evaluate(el => document.activeElement === el));
      await trigger.click();
      assert.equal(await input.inputValue(), "");
      await picker.getByText("1–10 of 5000", { exact: true }).waitFor();
      await input.fill("pick-4999");
      await input.press("Enter");
      assert.ok(!await picker.isVisible(), "choosing a single match closes the dialog");
      assert.equal(await trigger.innerText(), "PICK-4999");
      const hosts = page.getByRole("table", { name: "dashboard hosts" });
      assert.deepEqual(await hosts.locator("tbody .resource-name").allInnerTexts(), ["node-4999"]);
      await counts();
      nodes.pop();
      await page.getByRole("button", { name: "Refresh", exact: true }).click();
      await page.getByText("No resources match these filters.").waitFor();
      assert.equal((await counts()).match, 0);
      assert.equal(await trigger.innerText(), "PICK-4999");
      await trigger.click();
      await picker.getByText("1–10 of 5000", { exact: true }).waitFor();
      await picker.getByRole("button", { name: "All architectures" }).click();
      assert.equal(await hosts.locator("tbody tr").count(), 25);
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    });
  }
}
