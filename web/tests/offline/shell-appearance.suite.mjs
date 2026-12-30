import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { deskBrowser } from "../fixtures/storage.mjs";

export default function register() {
  test("administration appearance follows system changes, saves explicit choices and spans pages", async (t) => {
    const { page } = await deskBrowser(t, false);
    await page.emulateMedia({ colorScheme: "dark" });
    await page.goto(base + "/#/disks");
    const picker = page.getByRole("combobox", { name: "Colour theme" });
    await picker.waitFor();
    const scheme = async (dark) =>
      page.waitForFunction(
        (d) => document.documentElement.classList.contains("vm-dark") === d,
        dark,
      );
    await scheme(true);
    await page.emulateMedia({ colorScheme: "light" });
    await scheme(false);
    const saved = () =>
      page.waitForResponse(
        (r) =>
          r.url().endsWith("/desk/profile") && r.request().method() === "PUT",
      );
    await Promise.all([saved(), picker.selectOption("dark")]);
    await scheme(true);
    await page.goto(base + "/#/settings");
    await page.getByRole("radio", { name: "Dark", exact: true }).waitFor();
    assert.ok(
      await page.getByRole("radio", { name: "Dark", exact: true }).isChecked(),
    );
    await Promise.all([
      saved(),
      page.getByRole("radio", { name: "Light", exact: true }).check(),
    ]);
    await scheme(false);
    assert.equal(await picker.inputValue(), "light");
    await page.emulateMedia({ colorScheme: "dark" });
    await scheme(false);
    await page.reload();
    await picker.waitFor();
    assert.equal(await picker.inputValue(), "light");
  });
  test("administration appearance preserves explicit legacy light and dark preferences", async (t) => {
    const { page } = await deskBrowser(t, false);
    let dark = false;
    await page.route("**/api/v1/desk/profile", (r) =>
      r.fulfill({
        json: { revision: "0", columns: [], views: [], favourites: [], dark },
      }),
    );
    await page.emulateMedia({ colorScheme: "dark" });
    await page.goto(base + "/#/disks");
    const picker = page.getByRole("combobox", { name: "Colour theme" });
    assert.equal(await picker.inputValue(), "light");
    dark = true;
    await page.emulateMedia({ colorScheme: "light" });
    await page.reload();
    assert.equal(await picker.inputValue(), "dark");
  });
  test("administration appearance stays usable when browser storage is unavailable", async (t) => {
    const { page } = await fixture(t);
    await page.addInitScript(() =>
      Object.defineProperty(window, "localStorage", {
        get() {
          throw new Error("Unavailable");
        },
      }),
    );
    await page.goto(base + "/#/dashboard");
    const picker = page.getByRole("combobox", { name: "Colour theme" });
    await picker.selectOption("dark");
    assert.ok(
      await page.locator("html").evaluate((x) => x.classList.contains("vm-dark")),
    );
    await page.goto(base + "/#/disks");
    assert.equal(await picker.inputValue(), "dark");
  });

  test("administration appearance on a shared login is scoped to this browser, actor and cluster", async (t) => {
    const { page } = await deskBrowser(t, false);
    let clusterName = "Sydney",
      username = "operator",
      writes = 0;
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "managed",
          authenticated: true,
          preferences: true,
          profileID: username,
          username,
          clusterName,
          role: "viewer",
          writable: false,
        },
      }),
    );
    page.on("request", (r) => {
      if (r.method() === "PUT" && r.url().endsWith("/desk/profile")) writes++;
    });
    await page.goto(base + "/#/disks");
    const picker = page.getByRole("combobox", { name: "Colour theme" });
    await picker.selectOption("dark");
    await page.reload();
    assert.equal(await picker.inputValue(), "dark");
    clusterName = "Melbourne";
    await page.reload();
    assert.equal(await picker.inputValue(), "system");
    clusterName = "Sydney";
    username = "reader";
    await page.reload();
    assert.equal(await picker.inputValue(), "system");
    assert.equal(writes, 0);
  });
}
