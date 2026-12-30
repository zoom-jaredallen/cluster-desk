import { test } from "node:test";
import assert from "node:assert/strict";
import { base } from "../fixtures/runtime.mjs";
import { deskBrowser } from "../fixtures/storage.mjs";

export default function register() {
  test("RC20 saves personal preferences, scopes settings and restores favourites after reload", async (t) => {
    const { page } = await deskBrowser(t, false);
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByRole("button", { name: "Add to favourites" }).click();
    await page.getByRole("button", { name: "Remove from favourites" }).waitFor();
    await page.goto(base + "/#/settings");
    await page.getByRole("link", { name: "Virtual machines / lab" }).waitFor();
    assert.equal(
      await page.getByRole("link", { name: "Backup & restore" }).count(),
      0,
    );
    const saved = page.waitForResponse(
      (r) => r.url().endsWith("/desk/profile") && r.request().method() === "PUT",
    );
    await page.getByLabel("Compact inventory rows").check();
    await saved;
    await page.reload();
    await page.getByLabel("Compact inventory rows").waitFor();
    assert.ok(await page.getByLabel("Compact inventory rows").isChecked());
  });
  test("RC20 application storage checks and reviewed encrypted restore fit phone width", async (t) => {
    const { page } = await deskBrowser(t);
    await page.goto(base + "/#/settings?section=storage");
    await page.getByRole("button", { name: "Check integrity" }).click();
    await page.getByText("Storage integrity check passed.").waitFor();
    await page.getByRole("link", { name: "Backup & restore" }).click();
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByRole("button", { name: "Create backup" }).waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    const applies = [];
    await page.route("**/desk/restore/apply", route => {
      const headers = route.request().headers();
      applies.push([headers["x-desk-review"], headers["x-desk-confirm"]]);
      return route.fulfill({ json: { message: "Configuration restored." } });
    });
    await page.getByRole("button", { name: "Restore", exact: true }).click();
    await page.getByLabel("Encrypted archive").setInputFiles({
      name: "sample.cdesk",
      mimeType: "application/octet-stream",
      buffer: Buffer.from("fixture"),
    });
    await page.getByRole("button", { name: "Verify and review" }).click();
    const confirm = page.getByRole("button", { name: "Restore configuration" });
    await confirm.waitFor();
    assert.ok(await confirm.isDisabled());
    await page.getByLabel(/Type RESTORE/).fill("RESTORE");
    assert.ok(await confirm.isEnabled());
    await Promise.all([page.waitForEvent("load"), confirm.press("Enter")]);
    await page.getByText("Configuration restored.", { exact: true }).waitFor();
    assert.equal(await page.getByRole("dialog").count(), 0);
    assert.deepEqual(applies, [["review", "RESTORE"]]);
  });
  test("RC20 submits a single background batch and reads the server task after reload", async (t) => {
    const { page, writes } = await deskBrowser(t);
    await page.clock.install();
    let interrupted = false;
    await page.route("**/desk/tasks?recent=true", r => {
      if (!writes() || interrupted) return r.fallback();
      interrupted = true;
      return r.fulfill({ contentType: "application/json", body: '{"items":[' });
    });
    await page.goto(base + "/#/vms?namespace=lab");
    await page.getByLabel("Select lab/pi-vm").check();
    await page.getByRole("button", { name: "Stop", exact: true }).click();
    await page.getByRole("button", { name: "Stop 1 VM", exact: true }).click();
    await page.getByRole("button", { name: "Done" }).click();
    // The POST was accepted. Losing its first follow-up read must only
    // retry observation, even though no prior GET contained the queued task.
    await page.locator(".tray-toggle").getByText("Task updates delayed").waitFor({ state: "attached" });
    const retried = page.waitForResponse("**/desk/tasks?recent=true");
    await page.clock.fastForward(6500);
    await retried;
    await page.locator(".tray-toggle").getByText("1 pending", { exact: true }).first().waitFor({ state: "attached" });
    assert.equal(writes(), 1);
    await page.reload();
    await page.getByRole("button", { name: /Recent tasks · 1/ }).click();
    await page.locator(".task-row").getByText("Queued").waitFor();
    await page.getByRole("link", { name: "Task history" }).click();
    await page.getByRole("heading", { name: "My VM operations" }).waitFor();
    assert.equal(writes(), 1);
  });

  test("RC21 separates local archives from S3 recovery evidence and edits remote retention on mobile", async (t) => {
    const name = "desk-20261206T020000Z-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.cdesk";
    const remote = {
      destination: "https://minio.example.org:9000/archives/kubelab/",
      policy: { revision: "one", retentionDays: 30, verifyDays: 7 },
      checkedAt: "2026-12-06T02:01:00Z",
      verifiedAt: "2026-12-06T02:02:00Z",
      verifiedFile: name,
      nextVerification: "2026-12-13T02:02:00Z",
      busy: false,
      error: "",
      count: 1,
      backups: [{ name, created: "2026-12-06T02:00:00Z", bytes: 108000 }],
    };
    const { page } = await deskBrowser(t, true, remote);
    page.setDefaultTimeout(6000);
    const button = (name) => page.getByRole("button", { name, exact: true });
    await page.goto(base + "/#/settings?section=backups");
    await button("Remote (1)").click();
    assert.equal(
      await page
        .getByRole("link", { name: "Download", exact: true })
        .getAttribute("href"),
      "/api/v1/desk/remote/" + name,
    );
    await page.setViewportSize({ width: 390, height: 844 });
    const order = await page.getByLabel("Order remote-backups").boundingBox();
    assert.ok(order && order.width > 240, "Mobile sort labels need a full row");
    await button("Edit remote policy").click();
    await page.getByLabel("Remote retention (days)").fill("0");
    assert.ok(await button("Save remote policy").isDisabled());
    await page.getByLabel("Remote retention (days)").fill("45");
    await page.getByLabel("Verify every (days)").fill("2");
    await button("Save remote policy").click();
    await page.getByText("Remote policy saved.").waitFor();
    assert.equal(remote.policy.retentionDays, 45);
    assert.equal(remote.policy.verifyDays, 2);
    await button("Verify now").click();
    await page.getByText(/Test restore failed/).waitFor();
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
  });
}
