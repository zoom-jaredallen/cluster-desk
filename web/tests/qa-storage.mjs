import assert from "node:assert/strict";
import { test } from "node:test";

const button = (scope, name) => scope.getByRole("button", { name, exact: true });
const policy = {
  revision: "1", activityDays: 90, taskDays: 30, backupDays: 7,
  scheduled: false, schedule: "0 2 * * *",
};
const archive = (name) => ({
  name: name + ".cdesk", mimeType: "application/octet-stream", buffer: Buffer.from(name),
});
const summary = (accounts) => ({
  ticket: "review-" + accounts, created: "2026-12-06T00:00:00Z",
  policy, profiles: 1, tasks: 2, activity: 3, accounts,
});

export function storageRecoveryTests(deskBrowser, base) {
  async function settings(t, section, width = 1366, colorScheme = "light") {
    const { page } = await deskBrowser(t);
    await page.setViewportSize({ width, height: width < 600 ? 640 : 768 });
    await page.emulateMedia({ colorScheme });
    await page.goto(base() + "/#/settings?section=" + section);
    return page;
  }

  async function openRestore(page) {
    await button(page, "Restore").press("Enter");
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Encrypted archive").setInputFiles(archive("accounts"));
    await button(dialog, "Verify and review").press("Enter");
    await dialog.getByRole("heading", { name: /Verified archive/ }).waitFor();
    return dialog;
  }

  test("CD-BUG-0010 archive review explains account replacement and sign-out before confirmation", async (t) => {
    const page = await settings(t, "backups");
    let accounts = 28;
    await page.route("**/desk/restore/review", r => r.fulfill({ json: summary(accounts) }));
    const dialog = await openRestore(page);
    const text = await dialog.innerText();
    assert.match(text, /replace.*28 built-in accounts/i);
    for (const term of ["passwords", "identities", "grants", "signs everyone out"])
      assert.ok(text.toLowerCase().includes(term), term);
    const confirm = dialog.getByLabel(/Type RESTORE/);
    await confirm.fill("RESTORE");
    const apply = button(dialog, "Restore configuration");
    assert.ok(await apply.isEnabled());

    accounts = 0;
    await dialog.getByLabel("Encrypted archive").setInputFiles(archive("settings-only"));
    assert.equal(await apply.count(), 0);
    await button(dialog, "Verify and review").click();
    await confirm.waitFor();
    assert.equal(await confirm.inputValue(), "");
    assert.ok(await apply.isDisabled());
    assert.match(await dialog.innerText(), /preserve.*current.*accounts/i);
    assert.match(await dialog.innerText(), /signs everyone out/i);
  });

  test("CD-BUG-0011 a rejected restore requires a new review and fresh confirmation", async (t) => {
    const page = await settings(t, "backups");
    let count = 0;
    const tickets = [];
    await page.route("**/desk/restore/review", r => r.fulfill({ json: summary(++count) }));
    await page.route("**/desk/restore/apply", r => {
      tickets.push(r.request().headers()["x-desk-review"]);
      return tickets.length === 1
        ? r.fulfill({ status: 409, json: { message: "Review the same archive again." } })
        : r.abort("connectionreset");
    });
    const dialog = await openRestore(page);
    const confirm = dialog.getByLabel(/Type RESTORE/);
    const apply = button(dialog, "Restore configuration");
    await confirm.fill("RESTORE");
    await apply.click();
    const alert = dialog.getByRole("alert");
    await alert.waitFor();
    assert.match(await alert.innerText(), /Review the same archive/);
    assert.equal(await apply.count(), 0);
    const verify = button(dialog, "Verify and review");
    assert.ok(await verify.isEnabled());
    assert.equal(await dialog.getByLabel("Encrypted archive").evaluate(input => input.files[0].name), "accounts.cdesk");
    await verify.press("Enter");
    await confirm.waitFor();
    assert.equal(await confirm.inputValue(), "");
    assert.ok(await apply.isDisabled());
    await confirm.fill("RESTORE");
    await apply.click();
    await alert.waitFor();
    assert.match(await alert.innerText(), /outcome unknown/i);
    assert.equal(await apply.count(), 0);
    assert.deepEqual(tickets, ["review-1", "review-2"]);
  });

  test("CD-A11Y-0002 verification focuses the summary and keeps keyboard recovery in the drawer", async (t) => {
    const page = await settings(t, "backups", 320, "dark");
    const opener = button(page, "Restore");
    await opener.focus();
    const dialog = await openRestore(page);
    const heading = dialog.getByRole("heading", { name: /Verified archive/ });
    const focused = locator => locator.evaluate(el => el === document.activeElement);
    assert.ok(await focused(heading), "Verification should focus the verified archive heading");
    await page.keyboard.press("Tab");
    assert.ok(await focused(dialog.getByLabel(/Type RESTORE/)));
    await page.keyboard.press("Shift+Tab");
    // WebKit may skip file controls with keyboard navigation disabled.
    assert.ok(await dialog.evaluate(el => el.contains(document.activeElement)));
    assert.ok(await button(dialog, "Restore configuration").isDisabled());
    await page.keyboard.press("Escape");
    await dialog.waitFor({ state: "hidden" });
    assert.ok(await focused(opener));
  });

  test("CD-BUG-0019 pending retention and schedule values stay locked until acknowledgement", async (t) => {
    const page = await settings(t, "storage");
    const started = Promise.withResolvers(), reply = Promise.withResolvers();
    await page.route("**/desk/settings", async route => {
      if (route.request().method() === "GET") return route.fallback();
      started.resolve(route.request().postDataJSON());
      await reply.promise;
      await route.fulfill({ status: 400, json: { message: "Check the schedule." } });
    });
    await button(page, "Edit retention").click();
    const dialog = page.getByRole("dialog");
    const days = dialog.getByLabel("Activity retention (days)");
    await days.fill("84");
    await button(dialog, "Save settings").click();
    try {
      assert.equal((await started.promise).activityDays, 84);
      assert.ok(await button(dialog, "Save settings").isDisabled());
      assert.equal(await days.isEditable(), false);
      assert.equal(await dialog.getByLabel("Schedule in UTC").isEditable(), false);
      assert.ok(await dialog.getByLabel("Create automatic backups").isDisabled());
    } finally {
      reply.resolve();
    }
    await dialog.getByRole("alert").waitFor();
    assert.equal(await days.inputValue(), "84");
    assert.ok(await days.isEditable());
    assert.ok(await dialog.getByLabel("Schedule in UTC").isEditable());
    assert.ok(await dialog.getByLabel("Create automatic backups").isEnabled());
  });
}
