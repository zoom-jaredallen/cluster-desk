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
    await button(page, "Restore").click();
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
}
