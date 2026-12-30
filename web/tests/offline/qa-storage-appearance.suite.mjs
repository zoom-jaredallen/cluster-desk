import { immutable } from "../fixtures/immutable.mjs";
import { base } from "../fixtures/runtime.mjs";
import { deskBrowser } from "../fixtures/storage.mjs";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const presets = immutable(JSON.parse(readFileSync(
  new URL("../../../internal/app/appearance-presets.json", import.meta.url),
)));
const themes = immutable(Array.from({ length: 8 }, (_, i) => ({
  ...presets[0], id: "custom-03ad6461-acde-4fa3-ae5d-b8b58a12345" + i, name: "Night Shift " + (i + 1),
})));

function appearanceRecoveryTests(deskBrowser, base) {
  async function appearance(t) {
    const { page } = await deskBrowser(t);
    await page.setViewportSize({ width: 320, height: 640 });
    await page.emulateMedia({ colorScheme: "dark" });
    const config = {
      revision: "1", defaultId: "classic", name: "Test Console", themes,
      approved: presets.map(theme => theme.id),
    };
    await page.route("**/api/v1/session", r => r.fulfill({ json: {
      mode: "local", authenticated: true, preferences: true, profileID: "demo", applicationAdmin: true,
      appearanceRevision: "1", writable: true, persistentState: true,
    } }));
    await page.route("**/desk/appearance", r => r.fulfill({ json: config }));
    await page.route("**/desk/appearance/admin", r => r.fulfill({ json: config }));
    const writes = [];
    page.on("request", r => {
      if (r.url().includes("/desk/appearance") && r.method() !== "GET") writes.push(r.method());
    });
    t.after(() => assert.deepEqual(writes, []));
    await page.goto(base() + "/#/settings?section=appearance");
    const root = page.locator(".aa-admin");
    await root.getByRole("heading", { name: "Shared themes" }).waitFor();
    const role = (kind, name) => root.getByRole(kind, { name, exact: true });
    return { page, root, button: name => role("button", name), tab: name => role("tab", name),
      input: name => role("textbox", name) };
  }

  test("CD-A11Y-0004 theme cancel, rename and unchanged save restore the updated editor button", async t => {
    const { page, input, button } = await appearance(t);
    const name = input("Theme name");
    const before = button("Edit Night Shift 8");
    async function returned(target) {
      await target.waitFor();
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
      assert.ok(await target.evaluate(el => document.activeElement === el));
    }
    await before.press("Enter");
    await button("Cancel").press("Enter");
    await returned(before);
    await before.press("Enter");
    await name.fill("Evening Watch");
    await button("Save draft").press("Enter");
    const renamed = button("Edit Evening Watch");
    await returned(renamed);
    await renamed.press("Enter");
    await button("Save draft").press("Enter");
    await returned(renamed);
  });

  test("CD-A11Y-0005 invalid appearance names reference and then release the correction", async t => {
    const { root, input, tab, button } = await appearance(t);
    const linked = [];
    async function check(field, save) {
      const el = input(field);
      await el.fill("<");
      const warning = root.getByRole("alert").filter({ hasText: "plain text characters" });
      await warning.waitFor();
      assert.ok(await button(save).isDisabled());
      assert.equal(await el.getAttribute("aria-invalid"), "true");
      linked.push(await warning.evaluate((alert, id) => !!id && document.getElementById(id) === alert,
        await el.getAttribute("aria-describedby")));
      await el.fill("Corrected");
      await warning.waitFor({ state: "hidden" });
      assert.equal(await el.getAttribute("aria-describedby"), null);
      assert.ok(await button(save).isEnabled());
    }
    await tab("Branding").press("Enter");
    await check("Display name", "Review changes");
    await button("Discard changes").press("Enter");
    await tab("Themes").press("Enter");
    await button("Edit Night Shift 8").press("Enter");
    await check("Theme name", "Save draft");
    assert.deepEqual(linked, [true, true]);
  });

  test("CD-UI-0005 discard clears failed uploads and restores the published logo and favicon states", async t => {
    const { page, root, tab, button } = await appearance(t);
    const png = size => page.evaluate(n => {
      const canvas = document.createElement("canvas");
      canvas.width = canvas.height = n;
      return canvas.toDataURL().split(",")[1];
    }, size);
    const valid = { name: "ok.png", mimeType: "image/png", buffer: Buffer.from(await png(64), "base64") };
    const invalid = { ...valid, name: "invalid.png", buffer: Buffer.from("invalid") };
    const warnings = root.getByRole("alert").filter({ hasText: "Choose a complete static PNG image" });
    for (const published of [false, true]) {
      if (published) {
        const data = await png(48);
        await page.route("**/desk/appearance/admin", r => r.fulfill({ json: {
          revision: "2", defaultId: "classic", name: "Test Console", themes,
          approved: ["classic"], logo: data, icon: data,
        } }));
        await page.reload();
      }
      await tab("Branding").press("Enter");
      for (const label of ["Logo", "Favicon"]) {
        const input = root.getByLabel(label, { exact: true });
        await input.setInputFiles(valid);
        const preview = root.getByText(label + " · 64 × 64 px", { exact: true });
        await preview.waitFor();
        await input.setInputFiles(invalid);
        await warnings.nth(label === "Logo" ? 0 : 1).waitFor();
        assert.ok(await preview.isVisible());
      }
      await button("Discard changes").press("Enter");
      await root.getByText(/64 × 64 px/).first().waitFor({ state: "hidden" });
      assert.equal(await warnings.count(), 0);
      for (const label of ["Logo", "Favicon"]) {
        assert.equal(await button("Reset " + label.toLowerCase()).isEnabled(), published);
        if (published) await root.getByText(label + " · 48 × 48 px", { exact: true }).waitFor();
      }
    }
  });
}

export default function register() {
  appearanceRecoveryTests(deskBrowser, () => base);
}
