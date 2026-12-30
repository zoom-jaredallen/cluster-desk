import { test } from "node:test";
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { extensionCurrent, extensionCandidate, extensionRevision, extensionTarget, extensionManifest, extensionSignature, extensionConfigMap, extensionValues, extensionInventory, extensionPlan, openViewers, chooseSignedFiles, downloadContents } from "../fixtures/viewers.mjs";

export default function register() {
  test("signed viewer review preserves exact uploaded bytes and exports the GitOps change", async (t) => {
    const { page } = await fixture(t);
    let reads = 0;
    await page.route("**/api/v1/extensions", (route) => {
      reads++;
      return route.fulfill({
        json: {
          ...extensionInventory,
          items: [
            extensionCurrent,
            { ...extensionCurrent, name: "snapshots", enabled: false },
          ],
        },
      });
    });
    await page.route("**/api/v1/extensions/review", (route) => {
      assert.equal(route.request().method(), "POST");
      assert.equal(route.request().headers()["x-clusterdesk-request"], "1");
      assert.deepEqual(route.request().postDataJSON(), {
        action: "review",
        revision: extensionRevision,
        manifest: extensionManifest,
        signature: extensionSignature,
      });
      return route.fulfill({ json: extensionPlan });
    });
    await page.goto(base);
    await page.getByRole("button", { name: "pi5" }).waitFor();
    assert.equal(reads, 0);
    await page.getByRole("link", { name: "Marketplace" }).click();
    await page.getByRole("button", { name: "View package" }).waitFor();
    // Discover and Installed share one inventory read.
    assert.equal(reads, 1);
    await page.getByRole("button", { name: "Resource viewers" }).press("Enter");
    await page.getByRole("button", { name: "backups", exact: true }).waitFor();
    assert.equal(reads, 1);
    if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_VIEWERS_SCREENSHOT_DIR,
          "viewer-directory.png",
        ),
      });
    await page
      .getByRole("button", { name: "backups", exact: true })
      .press("Enter");
    const dialog = page.getByRole("dialog");
    assert.match(await dialog.innerText(), /1\.0\.0[\s\S]*velero\.io/);
    assert.match(await dialog.innerText(), /Namespaced[\s\S]*\.status\.phase/);
    await page.keyboard.press("Escape");
    assert.equal(
      await page.evaluate(() => document.activeElement.textContent),
      "backups",
    );
    await page
      .getByRole("button", { name: "Review signed viewer" })
      .press("Enter");
    assert.equal(
      await page.getByRole("button", { name: "Download values" }).count(),
      0,
    );
    await chooseSignedFiles(page);
    await dialog.getByRole("button", { name: "Review change" }).press("Enter");
    await dialog.getByRole("heading", { name: "Upgrade review" }).waitFor();
    assert.equal(
      await page.evaluate(() => document.activeElement.textContent),
      "Upgrade review",
    );
    const report = await dialog.innerText();
    assert.match(
      report,
      /Current viewer[\s\S]*1\.0\.0[\s\S]*Proposed viewer[\s\S]*1\.1\.0/,
    );
    assert.match(
      report,
      /Added permissions[\s\S]*\.status\.errors[\s\S]*Removed permissions[\s\S]*\.status\.phase/,
    );
    assert.match(report, /snapshots/);
    assert.match(report, /Review startup compatibility/);
    await dialog.getByText("Identity and reads").nth(1).click();
    await dialog.getByText(extensionCandidate.digest).waitFor();
    await dialog.getByText("Identity and reads").nth(1).click();
    assert.match(report, /public\.pem/);
    assert.match(report, /grants no RBAC/i);
    assert.match(report, new RegExp(extensionTarget));
    if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_VIEWERS_SCREENSHOT_DIR,
          "viewer-upgrade-desktop.png",
        ),
      });
    assert.equal(
      await downloadContents(page, "Download ConfigMap"),
      extensionConfigMap,
    );
    assert.equal(
      await downloadContents(page, "Download values"),
      extensionValues,
    );
  });

  test("signed viewer rejects oversized files and preserves the draft through invalid and stale reviews", async (t) => {
    const { page } = await fixture(t);
    let revision = extensionRevision;
    let submissions = 0;
    let unavailable = false;
    await page.route("**/api/v1/extensions", (route) =>
      unavailable
        ? route.fulfill({
            status: 503,
            json: { message: "Temporarily unavailable" },
          })
        : route.fulfill({ json: { ...extensionInventory, revision } }),
    );
    await page.route("**/api/v1/extensions/review", (route) => {
      submissions++;
      assert.equal(route.request().postDataJSON().manifest, extensionManifest);
      if (submissions === 1) {
        assert.equal(route.request().postDataJSON().revision, extensionRevision);
        return route.fulfill({
          status: 400,
          json: { message: "Invalid signature" },
        });
      }
      if (submissions === 2) {
        revision = extensionTarget;
        unavailable = true;
        return route.fulfill({
          status: 409,
          json: { message: "Viewer inventory changed. Refresh and try again." },
        });
      }
      assert.equal(route.request().postDataJSON().revision, extensionTarget);
      return route.fulfill({ json: { ...extensionPlan, action: "rollback" } });
    });
    await openViewers(page);
    await page.getByRole("button", { name: "Review signed viewer" }).click();
    const dialog = page.getByRole("dialog");
    const submit = dialog.getByRole("button", { name: "Review change" });
    await chooseSignedFiles(page, "é".repeat(32 * 1024 + 1));
    await submit.click();
    assert.match(await dialog.getByRole("alert").innerText(), /64 KiB/);
    await chooseSignedFiles(page, extensionManifest, "x".repeat(257));
    await submit.click();
    assert.match(await dialog.getByRole("alert").innerText(), /256 bytes/);
    await chooseSignedFiles(page, Buffer.from([0xc0, 0xaf]));
    await submit.click();
    assert.match(await dialog.getByRole("alert").innerText(), /valid UTF-8/);
    await chooseSignedFiles(page);
    await submit.click();
    assert.match(await dialog.getByRole("alert").innerText(), /invalid/i);
    await submit.click();
    await dialog.getByText(/inventory changed/i).waitFor();
    assert.equal(
      await dialog.getByRole("button", { name: "Download values" }).count(),
      0,
    );
    await page.setViewportSize({ width: 390, height: 844 });
    if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_VIEWERS_SCREENSHOT_DIR,
          "viewer-stale-phone.png",
        ),
      });
    assert.ok(await submit.isDisabled());
    const refresh = dialog.getByRole("button", { name: "Refresh viewers" });
    await refresh.click();
    await dialog.getByText(/unable to refresh the loaded viewers/i).waitFor();
    assert.ok(await submit.isDisabled());
    unavailable = false;
    await refresh.click();
    await submit.click();
    await dialog.getByRole("heading", { name: "Rollback review" }).waitFor();
  });

  test("signed viewer removal of the final viewer exports clearing values at phone width", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({ json: extensionInventory }),
    );
    const emptyValues = '{"modulesConfigMap":""}\n';
    await page.route("**/api/v1/extensions/review", (route) => {
      assert.deepEqual(route.request().postDataJSON(), {
        action: "remove",
        name: "backups",
        revision: extensionRevision,
      });
      return route.fulfill({
        json: {
          ...extensionPlan,
          action: "remove",
          candidate: undefined,
          retained: [],
          added: [],
          configMap: "",
          values: emptyValues,
          warnings: [],
        },
      });
    });
    await openViewers(page);
    await page.getByRole("button", { name: "backups", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "Review removal" }).click();
    await dialog.getByRole("button", { name: "Review change" }).click();
    await dialog.getByRole("heading", { name: "Removal review" }).waitFor();
    assert.match(await dialog.innerText(), /underlying Kubernetes resources/i);
    assert.equal(
      await dialog.getByRole("button", { name: "Download ConfigMap" }).count(),
      0,
    );
    assert.equal(await downloadContents(page, "Download values"), emptyValues);
    assert.equal(
      await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth),
      true,
    );
    assert.equal(
      await dialog
        .locator(".drawer-body")
        .evaluate((el) => el.scrollWidth <= el.clientWidth),
      true,
    );
    if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_VIEWERS_SCREENSHOT_DIR,
          "viewer-removal-phone.png",
        ),
      });
  });
}
