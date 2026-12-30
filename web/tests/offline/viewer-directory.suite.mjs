import { test } from "node:test";
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { extensionCurrent, extensionCandidate, extensionSigner, extensionRevision, extensionTarget, extensionSignature, extensionInventory, extensionPlan, openViewers, chooseSignedFiles } from "../fixtures/viewers.mjs";

export default function register() {
  test("viewer directory recovers independently of the controller catalog and explains restricted review", async (t) => {
    const { page, calls } = await fixture(t);
    let inventoryStatus = 403;
    let inventory = {
      ...extensionInventory,
      signer: "",
      canReview: false,
      items: [],
    };
    await page.route("**/api/v1/catalog", (route) =>
      route.fulfill({ status: 500, json: { message: "Catalog could not load" } }),
    );
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({ status: inventoryStatus, json: inventory }),
    );
    await page.goto(base + "/#/marketplace");
    await page.getByText(/catalog could not load/i).waitFor();
    assert.ok(!calls.some((call) => call.path.includes("/extensions")));
    await page.getByRole("button", { name: "Resource viewers" }).click();
    await page.getByText(/viewer inventory access is denied/i).waitFor();
    inventoryStatus = 200;
    await page.getByRole("button", { name: "Refresh viewers" }).click();
    await page.getByText(/no viewer trust key configured/i).waitFor();
    await page.getByText(/no resource viewers loaded/i).waitFor();
    inventory = { ...extensionInventory, canReview: false };
    await page.getByRole("button", { name: "Refresh viewers" }).click();
    await page.getByText(/review requires.*administrator/i).waitFor();
    assert.equal(
      await page.getByRole("button", { name: "Review signed viewer" }).count(),
      0,
    );
    await page.getByRole("button", { name: "backups", exact: true }).click();
    assert.equal(
      await page.getByRole("button", { name: "Review removal" }).count(),
      0,
    );
  });

  test("curated viewer packages use the trusted offer and the same signed review", async (t) => {
    const { page } = await fixture(t);
    const previousOfferManifest = '{"name":"flux-sources","version":"1.0.0"}\n';
    const chosenOfferManifest = '{"name":"flux-sources","version":"1.1.0"}\n';
    const offers = [
      {
        name: "flux-sources",
        version: "1.0.0",
        description: "Read Flux GitRepository readiness",
        manifest: previousOfferManifest,
        signature: extensionSignature,
        signer: "9".repeat(64),
      },
      {
        name: "flux-sources",
        version: "1.1.0",
        description: "Read Flux GitRepository and OCIRepository readiness",
        manifest: chosenOfferManifest,
        signature: extensionSignature,
        signer: extensionSigner,
      },
    ];
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({ json: { ...extensionInventory, offers } }),
    );
    await page.route("**/api/v1/extensions/review", (route) => {
      assert.deepEqual(route.request().postDataJSON(), {
        action: "review",
        revision: extensionRevision,
        manifest: chosenOfferManifest,
        signature: extensionSignature,
      });
      return route.fulfill({
        json: {
          ...extensionPlan,
          action: "install",
          current: undefined,
          candidate: { ...extensionCandidate, name: "flux-sources" },
          removed: [],
          retained: ["backups"],
        },
      });
    });
    await openViewers(page);
    const offerList = page.getByRole("region", { name: "Curated viewers" });
    await offerList.getByText(/signed by a different trust key/i).waitFor();
    if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_VIEWERS_SCREENSHOT_DIR,
          "viewer-curated.png",
        ),
      });
    assert.equal(
      await offerList
        .getByRole("button", { name: "Review 1.0.0 of flux-sources" })
        .count(),
      0,
    );
    await offerList
      .getByRole("button", { name: "Review 1.1.0 of flux-sources" })
      .click();
    const dialog = page.getByRole("dialog");
    assert.equal(await dialog.getByLabel("Signed manifest").count(), 0);
    await dialog.getByRole("button", { name: "Review change" }).click();
    await dialog.getByRole("heading", { name: "Install review" }).waitFor();
  });

  test("refresh viewers updates runtime navigation after installation and removal", async (t) => {
    const { page } = await fixture(t);
    let installed = false;
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({
        json: {
          ...extensionInventory,
          items: installed ? [extensionCurrent] : [],
        },
      }),
    );
    await page.route("**/api/v1/capabilities", (route) =>
      route.fulfill({ json: { modules: installed ? ["backups"] : [] } }),
    );
    await openViewers(page);
    await page.getByText("No resource viewers loaded.").waitFor();
    const refresh = page.getByRole("button", { name: "Refresh viewers" });
    const viewerLink = page.getByRole("link", { name: "backups", exact: true });
    installed = true;
    await refresh.click();
    await page.getByRole("button", { name: "backups", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "Open resource viewer" }).waitFor();
    await page.keyboard.press("Escape");
    await viewerLink.waitFor();
    installed = false;
    await refresh.click();
    await page.getByText("No resource viewers loaded.").waitFor();
    await viewerLink.waitFor({ state: "hidden" });
  });

  for (const cause of ["new revision", "lost access"]) {
    test("refresh revokes reviewed exports after " + cause, async (t) => {
      const { page } = await fixture(t);
      let inventory = extensionInventory;
      await page.route("**/api/v1/extensions", (route) =>
        route.fulfill({ json: inventory }),
      );
      await page.route("**/api/v1/extensions/review", (route) =>
        route.fulfill({ json: extensionPlan }),
      );
      await openViewers(page);
      await page.getByRole("button", { name: "Review signed viewer" }).click();
      const dialog = page.getByRole("dialog");
      await chooseSignedFiles(page);
      await dialog.getByRole("button", { name: "Review change" }).click();
      await dialog.getByRole("button", { name: "Download values" }).waitFor();
      inventory =
        cause === "new revision"
          ? { ...extensionInventory, revision: extensionTarget }
          : { ...extensionInventory, canReview: false };
      const refresh = dialog.getByRole("button", { name: "Refresh viewers" });
      await refresh.click();
      await dialog.getByText(/review is out of date/i).waitFor();
      assert.equal(
        await dialog.getByRole("button", { name: "Download values" }).count(),
        0,
      );
      assert.equal(
        await dialog.getByRole("button", { name: "Download ConfigMap" }).count(),
        0,
      );
      inventory = extensionInventory;
      const rechecked = page.waitForResponse("**/api/v1/extensions");
      await refresh.click();
      await rechecked;
      assert.equal(
        await dialog.getByRole("button", { name: "Download values" }).count(),
        0,
      );
    });
  }

  for (const pending of [false, true]) {
    test(
      "managed viewer role change clears Marketplace " +
        (pending ? "pending review" : "reviewed exports"),
      async (t) => {
        const { page } = await fixture(t);
        let role = "administrator";
        await page.route("**/api/v1/session", (route) =>
          route.fulfill({
            json: {
              mode: "managed",
              authenticated: true,
              username: "morgan",
              role,
              writable: role === "administrator",
              allNamespaceAdmin: role === "administrator",
            },
          }),
        );
        await page.route("**/api/v1/extensions", (route) =>
          route.fulfill({
            json: { ...extensionInventory, canReview: role === "administrator" },
          }),
        );
        await page.route("**/api/v1/extensions/review", (route) => {
          if (!pending) return route.fulfill({ json: extensionPlan });
        });
        await openViewers(page);
        await page.getByRole("button", { name: "Review signed viewer" }).click();
        const dialog = page.getByRole("dialog");
        await chooseSignedFiles(page);
        const posted = page.waitForRequest("**/api/v1/extensions/review");
        await dialog.getByRole("button", { name: "Review change" }).click();
        await posted;
        const aborted = pending
          ? page.waitForEvent("requestfailed", (request) =>
              request.url().endsWith("/extensions/review"),
            )
          : undefined;
        if (!pending)
          await dialog.getByRole("button", { name: "Download values" }).waitFor();
        role = "viewer";
        await page.evaluate(() => window.dispatchEvent(new Event("focus")));
        await dialog.waitFor({ state: "hidden" });
        if (aborted)
          assert.match((await aborted).failure().errorText, /aborted/i);
        await page.getByRole("button", { name: "Installed resource viewers", exact: true }).click();
        await page.getByText(/review requires.*administrator/i).waitFor();
        assert.equal(
          await page
            .getByRole("button", { name: "Review signed viewer" })
            .count(),
          0,
        );
        assert.equal(
          await page.getByRole("button", { name: "Download values" }).count(),
          0,
        );
      },
    );
  }

  test("viewer directory keeps names and status reachable in a large inventory at phone width", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    const target = "regional-storage-backup-history-with-a-long-operator-name";
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({
        json: {
          ...extensionInventory,
          items: [
            ...Array.from({ length: 499 }, (_, i) => ({
              ...extensionCurrent,
              name: "viewer-" + i,
            })),
            { ...extensionCurrent, name: target, enabled: false },
          ],
        },
      }),
    );
    await openViewers(page);
    await page
      .getByRole("textbox", { name: "Search resource viewers" })
      .fill(target);
    const row = page.getByRole("row").filter({ hasText: target });
    assert.match(await row.innerText(), /Disabled/);
    assert.equal(
      await page.evaluate(
        () =>
          document.documentElement.scrollWidth <=
          document.documentElement.clientWidth,
      ),
      true,
    );
    await row.getByRole("button", { name: target }).press("Enter");
    await page.getByRole("dialog", { name: target }).waitFor();
  });
}
