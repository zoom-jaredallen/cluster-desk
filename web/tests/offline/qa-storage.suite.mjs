import { immutable } from "../fixtures/immutable.mjs";
import { base } from "../fixtures/runtime.mjs";
import { deskBrowser } from "../fixtures/storage.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const button = (scope, name) => scope.getByRole("button", { name, exact: true });
const policy = immutable({
  revision: "1", activityDays: 90, taskDays: 30, backupDays: 7,
  scheduled: false, schedule: "0 2 * * *",
});
const archive = (name) => ({
  name: name + ".cdesk", mimeType: "application/octet-stream", buffer: Buffer.from(name),
});
const summary = (accounts) => ({
  ticket: "review-" + accounts, created: "2026-12-06T00:00:00Z",
  policy, profiles: 1, tasks: 2, activity: 3, accounts,
});

function storageRecoveryTests(deskBrowser, base) {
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
    const page = await settings(t, "backups", 1440);
    let count = 0, reads = 0;
    const reply = Promise.withResolvers();
    const focused = locator => locator.evaluate(el => el === document.activeElement);
    const tickets = [];
    await page.route("**/desk/restore/review", r => r.fulfill({ json: summary(++count) }));
    await page.route("**/desk/settings", route => {
      if (tickets.length === 2 && ++reads === 1) return route.abort("connectionreset");
      return route.fallback();
    });
    await page.route("**/desk/restore/apply", r => {
      tickets.push(r.request().headers()["x-desk-review"]);
      return tickets.length === 1
        ? r.fulfill({ status: 409, json: { message: "Review the same archive again." } })
        : reply.promise.then(() => r.abort("connectionreset"));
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
    const file = dialog.getByLabel("Encrypted archive");
    assert.ok(await focused(file));
    assert.equal(await file.evaluate(input => input.files[0].name), "accounts.cdesk");
    await verify.press("Enter");
    await confirm.waitFor();
    assert.equal(await confirm.inputValue(), "");
    assert.ok(await apply.isDisabled());
    await confirm.fill("RESTORE");
    try {
      await apply.press("Enter");
      await page.keyboard.press("Enter");
      assert.ok(await verify.isDisabled());
    } finally {
      reply.resolve();
    }
    const retry = button(dialog, "Check again");
    await retry.waitFor({ timeout: 5000 });
    assert.match(await alert.innerText(), /outcome unknown/i);
    assert.ok(await focused(retry));
    assert.ok(await verify.isDisabled());
    assert.equal(await apply.count(), 0);
    await retry.press("Enter");
    await alert.filter({ hasText: /Check current settings and sign-in access/ }).waitFor();
    assert.ok(await focused(file));
    assert.ok(await verify.isEnabled());
    assert.equal(reads, 2);
    assert.equal(count, 2);
    await verify.press("Enter");
    await confirm.waitFor();
    assert.equal(await confirm.inputValue(), "");
    assert.ok(await apply.isDisabled());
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

  test("CD-BUG-0019 a 409 keeps the draft locked through failed readback and retry", async t => {
    const page = await settings(t, "storage");
    await button(page, "Edit retention").click();
    const release = Promise.withResolvers();
    let puts = 0, reads = 0;
    await page.route("**/desk/settings", async route => {
      if (route.request().method() === "PUT") {
        ++puts;
        return route.fulfill({ status: 409, json: { message: "Settings changed." } });
      }
      if (++reads === 1) {
        await release.promise;
        return route.abort("connectionreset");
      }
      return route.fulfill({ json: {
        policy: { ...policy, revision: "two" }, backups: [], keyReady: true,
      } });
    });
    const days = page.getByLabel("Activity retention (days)");
    const save = button(page, "Save settings");
    await days.fill("84");
    const read = page.waitForRequest(r => r.url().endsWith("/desk/settings") && r.method() === "GET");
    await save.click();
    try {
      await read;
      assert.ok(await save.isDisabled());
      assert.equal(await days.inputValue(), "84");
      assert.equal(puts, 1);
    } finally {
      release.resolve();
    }
    const retry = button(page.getByRole("dialog"), "Check again");
    await retry.waitFor();
    assert.ok(await save.isDisabled());
    assert.equal(await days.inputValue(), "84");
    assert.equal(puts, 1);
    await retry.press("Enter");
    await page.locator("dialog input[type=number]:enabled").first().waitFor();
    await page.getByRole("alert").filter({ hasText: "Settings changed." }).waitFor();
    assert.ok(await save.isDisabled());
    assert.equal(await days.inputValue(), "84");
    assert.equal(puts, 1);
    assert.equal(reads, 2);
  });

  test("CD-BUG-0019 reopening during a refresh uses the acknowledged policy revision", async t => {
    const page = await settings(t, "storage");
    const edit = button(page, "Edit retention");
    await edit.click();
    const writes = [];
    const release = Promise.withResolvers();
    await page.route("**/desk/settings", async route => {
      if (route.request().method() === "PUT") {
        writes.push(route.request().postDataJSON());
        return route.fulfill({ json: { ...writes.at(-1), revision: String(writes.length + 1) } });
      }
      await release.promise;
      return route.fulfill({ json: {
        policy: { ...writes.at(-1), revision: String(writes.length + 1) }, backups: [], keyReady: true,
      } });
    });
    const days = page.getByLabel("Activity retention (days)");
    const save = button(page, "Save settings");
    await days.fill("84");
    const read = page.waitForRequest(r => r.url().endsWith("/desk/settings") && r.method() === "GET");
    await save.click();
    try {
      await read;
      await edit.click();
      assert.equal(await days.inputValue(), "84");
      await days.fill("75");
      assert.equal(writes.length, 1);
    } finally {
      release.resolve();
    }
    const submitted = page.waitForRequest(r => r.url().endsWith("/desk/settings") && r.method() === "PUT");
    await save.click();
    assert.deepEqual((await submitted).postDataJSON(), { ...policy, activityDays: 75, revision: "2" });
    await page.getByRole("dialog").waitFor({ state: "hidden" });
    assert.equal(writes.length, 2);
  });

  test("CD-BUG-0019 a denied post-save read clears cached settings through retry", async t => {
    for (const status of [401, 403]) {
      const page = await settings(t, "storage");
      await button(page, "Edit retention").click();
      const release = Promise.withResolvers();
      let writes = 0, reads = 0;
      await page.route("**/desk/settings", async route => {
        if (route.request().method() === "PUT") {
          writes++;
          return route.fulfill({ json: { ...route.request().postDataJSON(), revision: "two" } });
        }
        if (++reads === 1)
          return route.fulfill({ status, json: { message: "Settings access denied." } });
        await release.promise;
        return route.fulfill({ status: 503, json: { message: "Refresh failed." } });
      });
      const hidden = async () => {
        assert.equal(await button(page, "Check integrity").count(), 0);
        assert.equal(await button(page, "Edit retention").count(), 0);
        assert.equal(await page.getByText(/84 days · Up to/).count(), 0);
      };
      await page.getByLabel("Activity retention (days)").fill("84");
      await button(page, "Save settings").click();
      await page.getByText(/Settings access denied/).waitFor();
      await hidden();
      const read = page.waitForRequest("**/desk/settings");
      try {
        await button(page, "Refresh").click();
        await read;
        await hidden();
      } finally {
        release.resolve();
      }
      await page.getByText(/Refresh failed/).waitFor();
      await hidden();
      assert.equal(writes, 1);
      assert.equal(reads, 2);
    }
  });

  test("CD-BUG-0019 a retired settings response cannot expire the next session", async t => {
    const page = await settings(t, "storage");
    await button(page, "Edit retention").click();
    const release = Promise.withResolvers();
    const settled = Promise.withResolvers();
    for (const name of ["requestfinished", "requestfailed"])
      page.on(name, request => {
        if (request.method() === "PUT" && request.url().endsWith("/desk/settings")) settled.resolve();
      });
    await page.route("**/desk/settings", async route => {
      if (route.request().method() !== "PUT") return route.fallback();
      await release.promise;
      await route.fulfill({ status: 401, json: { message: "Expired" } });
    });
    const write = page.waitForRequest(r => r.url().endsWith("/desk/settings") && r.method() === "PUT");
    await button(page, "Save settings").click();
    try {
      await write;
      // Refresh the same account with a new grant scope. A different account
      // would reload the whole document and mask the stale expiry event.
      await page.route("**/api/v1/session", route => route.fulfill({ json: {
        mode: "local", authenticated: true, preferences: true, profileID: "demo", role: "administrator", applicationAdmin: true,
      } }));
      await page.evaluate(() => {
        window.dispatchEvent(new Event("clusterdesk-session-expired"));
        window.expirations = 0;
        window.addEventListener("clusterdesk-session-expired", () => window.expirations++);
      });
      await page.getByRole("dialog").waitFor({ state: "hidden" });
      await button(page, "Edit retention").waitFor();
    } finally {
      release.resolve();
    }
    await settled.promise;
    assert.equal(await page.evaluate(() => window.expirations), 0);
  });

  async function interrupted(t, section, committed) {
    const page = await settings(t, section);
    let current = policy, backups = [], attempts = 0, failedRead = false;
    await page.route("**/desk/settings", route => {
      if (route.request().method() === "PUT") {
        ++attempts;
        if (committed) current = { ...route.request().postDataJSON(), revision: "next" };
        return route.abort("connectionreset");
      }
      if (!committed && attempts && !failedRead) {
        failedRead = true;
        return route.abort("connectionreset");
      }
      return route.fulfill({ json: {
        policy: current, driver: "bbolt", bytes: 100, schema: "1", keyReady: true,
        backups, profiles: 1, tasks: 2, activity: 3, lastBackup: "", backupError: "",
      } });
    });
    await page.route("**/desk/backups", route => {
      ++attempts;
      if (committed) backups = [{ name: "new.cdesk", bytes: 42, created: "2026-12-06T00:00:00Z" }];
      return route.abort("connectionreset");
    });
    return { page, attempts: () => attempts };
  }

  test("CD-BUG-0020 a failed poll during backup preserves read-only recovery after reply loss", async t => {
    const remote = {
      destination: "archives", policy: { revision: "one", retentionDays: 30, verifyDays: 7 },
      checkedAt: "2026-12-06T02:01:00Z", busy: false, error: "", count: 0, backups: [],
    };
    const { page } = await deskBrowser(t, true, remote);
    await page.clock.install();
    await page.goto(base() + "/#/settings?section=backups");
    const create = button(page, "Create backup");
    await create.waitFor();
    const release = Promise.withResolvers();
    const requests = [];
    await page.route("**/desk/backups", async route => {
      requests.push(route.request().method());
      await release.promise;
      return route.abort("connectionreset");
    });
    await page.route("**/desk/settings", route => {
      requests.push(route.request().method());
      if (requests.length === 4) return route.fallback();
      return route.fulfill({ status: 503, json: { message: requests.length === 2
        ? "Poll unavailable." : "Readback unavailable." } });
    });
    const started = page.waitForRequest("**/desk/backups");
    await create.click();
    try {
      await started;
      await page.clock.fastForward(15_100);
      await page.getByText(/Poll unavailable/).waitFor();
    } finally {
      release.resolve();
    }
    const retry = button(page, "Check again");
    await retry.waitFor();
    assert.match(await page.locator(".ds-alert").innerText(), /outcome unknown/i);
    assert.ok(await create.isDisabled());
    assert.deepEqual(requests, ["POST", "GET", "GET"]);
    await retry.press("Enter");
    await page.getByText(/Check the refreshed local history/).waitFor();
    assert.ok(await create.isEnabled());
    assert.deepEqual(requests, ["POST", "GET", "GET", "GET"]);
  });

  test("CD-BUG-0020 a lost archive reply triggers history verification without a replay", async (t) => {
    const { page, attempts } = await interrupted(t, "backups", true);
    await button(page, "Create backup").click();
    const alert = page.locator(".ds-alert");
    await alert.waitFor();
    assert.match(await alert.innerText(), /outcome unknown/i);
    await page.getByText("1 retained", { exact: true }).waitFor();
    assert.equal(attempts(), 1);
  });

  test("CD-BUG-0020 a lost settings reply checks current policy before retry", async (t) => {
    for (const committed of [true, false]) {
      const { page, attempts } = await interrupted(t, "storage", committed);
      await button(page, "Edit retention").click();
      const days = page.getByLabel("Activity retention (days)");
      await days.fill("84");
      const save = button(page, "Save settings");
      await save.click();
      if (committed) {
        await page.getByText(/current settings match/i).waitFor();
        await page.getByText(/84 days · Up to/).waitFor();
        assert.equal(await save.count(), 0);
      } else {
        const retry = button(page, "Check again");
        await retry.waitFor();
        assert.ok(await save.isDisabled());
        await retry.click();
        await page.getByText(/review your draft/i).waitFor();
        assert.equal(await days.inputValue(), "84");
        assert.ok(await save.isEnabled());
      }
      assert.equal(attempts(), 1);
    }
  });

  test("CD-BUG-0008 a conflict blocks preference edits until a successful reload", async (t) => {
    const page = await settings(t, "personal", 320, "dark");
    const tree = page.getByLabel("Show inventory explorer");
    const compact = page.getByLabel("Compact inventory rows");
    await tree.waitFor();
    let writes = 0, failRead = true;
    const peer = { revision: "2", dense: true, views: [], columns: [], favourites: [] };
    await page.route("**/desk/profile", route => {
      if (route.request().method() === "PUT") {
        if (++writes === 1) return route.fulfill({ status: 409, json: { message: "Profile changed." } });
        return route.fulfill({ json: { ...route.request().postDataJSON(), revision: "3" } });
      }
      return failRead ? route.abort("connectionreset") : route.fulfill({ json: peer });
    });
    await tree.press("Space");
    const alert = page.getByRole("alert").filter({ hasText: "Preferences were not saved" });
    await alert.waitFor();
    await page.getByText("Saving…", { exact: true }).waitFor({ state: "hidden" });
    assert.equal(await page.getByText("Saved across sessions", { exact: true }).count(), 0);
    assert.ok(await tree.isDisabled());
    assert.ok(await compact.isDisabled());
    await page.evaluate(() => scrollTo(0, 0));
    const top = await page.locator("header.topbar").boundingBox();
    const warning = await alert.boundingBox();
    assert.ok(warning.y + warning.height <= top.y || warning.y >= top.y + top.height);
    await button(alert, "Reload").press("Enter");
    const unavailable = page.getByRole("alert").filter({ hasText: "Could not load preferences" });
    await unavailable.waitFor();
    assert.equal(writes, 1);
    failRead = false;
    await button(unavailable, "Reload").press("Enter");
    await compact.waitFor();
    assert.ok(await compact.isChecked());
    const saved = page.waitForRequest(req => req.url().endsWith("/desk/profile") && req.method() === "PUT");
    await tree.press("Space");
    const next = (await saved).postDataJSON();
    assert.equal(next.revision, peer.revision);
    assert.equal(next.dense, true);
    assert.equal(next.tree, true);
  });

  test("CD-BUG-0032 private favourites survive a shared profile outage without uploading", async (t) => {
    const { page } = await deskBrowser(t);
    await page.setViewportSize({ width: 320, height: 640 });
    await page.emulateMedia({ colorScheme: "dark" });
    let offline = true, writes = 0;
    await page.route("**/api/v1/session", r => r.fulfill({ json: {
      authenticated: true, mode: "managed", username: "operator",
      preferences: true, profileID: "shared", writable: false,
    } }));
    await page.route("**/desk/profile", r => {
      if (r.request().method() === "PUT") ++writes;
      return offline ? r.fulfill({ status: 503, json: {} })
        : r.fulfill({ json: { revision: "1", views: [], columns: [], favourites: [] } });
    });
    const target = "#/disks?namespace=lab";
    await page.goto(base() + "/" + target);
    await page.getByRole("alert").filter({ hasText: "Could not load preferences" }).waitFor();
    await button(page, "Add to favourites").first().press("Enter");
    await button(page, "Remove from favourites").first().waitFor();
    await page.goto(base() + "/#/favourites?namespace=lab");
    const link = page.locator(".desk-library a[href='" + target + "']");
    await link.waitFor();
    await page.reload();
    await link.waitFor();
    offline = false;
    await page.reload();
    const sharing = page.getByLabel("Shared with this login");
    await sharing.waitFor();
    assert.ok(!await sharing.isChecked());
    assert.equal(await link.count(), 1);
    await sharing.check();
    await page.getByText("No favourites yet").waitFor();
    await sharing.uncheck();
    assert.equal(await link.count(), 1);
    assert.equal(writes, 0);
  });
}

export default function register() {
  storageRecoveryTests(deskBrowser, () => base);
}
