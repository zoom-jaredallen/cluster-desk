import { test } from "node:test";
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { extensionCurrent, extensionCandidate, extensionSigner, extensionManifest, extensionSignature, extensionInventory, extensionPlan, openViewers, chooseSignedFiles } from "../fixtures/viewers.mjs";

export default function register() {
  test("Marketplace discovery filters applications and shows a standalone setup handoff", async (t) => {
    const { page } = await fixture(t);
    const cert = {
      id: "cert-manager",
      moduleId: "certificates",
      name: "cert-manager",
      version: "v1.21.3",
      publisher: "cert-manager maintainers",
      description:
        "Issue and renew TLS certificates through Kubernetes resources.",
      checks: [],
      state: "not-detected",
    };
    await page.route("**/api/v1/catalog", (route) =>
      route.fulfill({
        json: {
          entries: [
            cert,
            {
              id: "flux",
              name: "Flux",
              version: "v2.10.1",
              moduleId: "gitops",
              publisher: "Flux maintainers",
              description:
                "Reconcile Kubernetes configuration and Helm releases from Git.",
              checks: [],
              state: "detected",
            },
          ],
        },
      }),
    );
    await page.route("**/api/v1/catalog/cert-manager/plan", (route) =>
      route.fulfill({
        json: {
          package: "cert-manager",
          version: cert.version,
          owner: "Operator-managed standalone profile",
          state: "standalone-review",
          summary: "Review the standalone setup.",
          checks: [],
          effects: ["Creates cluster-wide roles."],
          recovery: [],
          digest: "sha256:fixture",
        },
      }),
    );
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base + "/#/marketplace");
    await page.getByText("Preview sample repositories").click();
    await page.getByText("cluster-config", { exact: true }).waitFor();
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 844 });
      assert.equal(
        await page.evaluate(() => document.body.scrollWidth <= innerWidth),
        true,
      );
      if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
        await page.screenshot({
          animations: "disabled",
          path: resolve(
            process.env.DESK_VIEWERS_SCREENSHOT_DIR,
            `apps-${width}.png`,
          ),
        });
    }
    const search = page.getByRole("searchbox", { name: "Search apps" });
    await search.fill("certificates");
    assert.equal(
      await page.getByRole("button", { name: /View package/ }).count(),
      1,
    );
    await page
      .getByRole("button", { name: "View package: cert-manager" })
      .press("Enter");
    await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
    await page.getByText("Set up cert-manager with Helm").click();
    await page.getByText(/lifecycle.py ensure/).waitFor();
    assert.equal(
      await page
        .getByRole("button", { name: "Download GitOps manifest" })
        .count(),
      0,
    );
    await page.keyboard.press("Escape");
    assert.equal(await search.inputValue(), "certificates");
  });

  test("Marketplace confirms cert-manager once, follows progress and opens Certificates only after verification", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    const cert = {
      id: "cert-manager",
      moduleId: "certificates",
      name: "cert-manager",
      version: "v1.21.3",
      publisher: "cert-manager maintainers",
      description: "Issue and renew TLS certificates.",
      checks: [],
      state: "not-detected",
    };
    await page.route("**/api/v1/catalog", (route) =>
      route.fulfill({ json: { entries: [cert] } }),
    );
    const review = {
      state: "review",
      message: "Create the cert-manager namespace and install the controller.",
      review: "one-use",
      clusterUID: "lab-id",
      expiresAt: new Date(Date.now() + 300000).toISOString(),
    };
    await page.route("**/api/v1/catalog/cert-manager/plan", (route) =>
      route.fulfill({
        json: {
          package: cert.id,
          version: cert.version,
          owner: "Operator-managed standalone profile",
          state: "standalone-review",
          summary: "Inspect the release.",
          checks: [],
          effects: ["Creates controller roles and admission webhooks."],
          recovery: [],
          digest: "sha256:fixture",
          standaloneAvailable: false,
          installation: review,
          publicValues: "crds:\n  enabled: true\n  keep: true\n",
        },
      }),
    );
    let writes = 0,
      reads = 0;
    await page.route("**/api/v1/catalog/cert-manager/installation", (route) => {
      const request = route.request();
      if (request.method() === "POST") {
        writes++;
        assert.equal(request.headers()["x-clusterdesk-request"], "1");
        assert.deepEqual(request.postDataJSON(), {
          review: "one-use",
          confirmName: "cert-manager",
          approveClusterScope: true,
        });
        return route.fulfill({
          status: 202,
          json: { state: "running", id: "operation", message: "Preparing Helm" },
        });
      }
      reads++;
      return route.fulfill({
        json: {
          state: reads > 1 ? "ready" : "running",
          id: "operation",
          message: reads > 1 ? "Controller verified" : "Checking the webhook",
        },
      });
    });
    await page.goto(base + "/#/marketplace");
    await page
      .getByRole("button", { name: /View package: cert-manager/ })
      .click();
    const dialog = page.getByRole("dialog");
    await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
    const apply = dialog.getByRole("button", {
      name: "Install cert-manager",
      exact: true,
    });
    await apply.waitFor({ timeout: 3500 });
    await dialog.getByText("Signed Helm values").click({timeout:2000});
    assert.match(await dialog.locator(".helm-surface pre").textContent(),/keep: true/);
    assert.equal(await dialog.locator(".helm-surface textarea").count(),0);
    assert.equal(await apply.isDisabled(), true);
    await dialog.getByRole("checkbox", { name: /cluster-wide/ }).check();
    assert.equal(await apply.isDisabled(), false);
    assert.equal(await dialog.getByLabel("Type cert-manager to confirm").count(), 0);
    assert.equal(writes, 0);
    if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_VIEWERS_SCREENSHOT_DIR,
          "installer-confirm.png",
        ),
      });
    await apply.click();
    await dialog.getByText("Checking the webhook").waitFor();
    assert.equal(
      await dialog.getByRole("button", { name: "Open Certificates" }).count(),
      0,
    );
    await dialog.getByRole("button", { name: "Open Certificates" }).click();
    assert.match(page.url(), /certificates/);
    assert.equal(writes, 1);
    assert.equal(reads, 2);
  });

  test("Marketplace never replays a lost install and reconnects only to the reviewed job", async (t) => {
    const { page } = await fixture(t);
    const entry = {
      id: "cert-manager",
      name: "cert-manager",
      moduleId: "certificates",
      version: "v1.21.3",
      checks: [],
      state: "not-detected",
    };
    await page.route("**/api/v1/catalog", (route) =>
      route.fulfill({ json: { entries: [entry] } }),
    );
    let writes = 0;
    const plan = {
      package: entry.id,
      version: entry.version,
      owner: "Standalone",
      state: "standalone-review",
      summary: "Review setup.",
      checks: [],
      effects: ["Creates cluster-wide roles."],
      recovery: [],
      digest: "sha256:fixture",
      standaloneAvailable: false,
    };
    await page.route("**/api/v1/catalog/cert-manager/plan", (route) =>
      route.fulfill({
        json: {
          ...plan,
          installation: writes
            ? { state: "running", id: "original", message: "Verifying rollout" }
            : {
                state: "review",
                review: "single-use",
                clusterUID: "fixture",
                expiresAt: new Date(Date.now() + 300000).toISOString(),
                message: "Install into cert-manager.",
              },
        },
      }),
    );
    await page.route("**/api/v1/catalog/cert-manager/installation", (route) => {
      if (route.request().method() === "POST") {
        writes++;
        return route.abort("connectionreset");
      }
      return route.fulfill({
        json: {
          state: "ready",
          id: "other",
          message: "Unrelated successful installation",
        },
      });
    });
    await page.goto(base + "/#/marketplace");
    await page
      .getByRole("button", { name: /View package: cert-manager/ })
      .click();
    const dialog = page.getByRole("dialog");
    await page.getByRole("button", { name: "Refresh lifecycle report" }).waitFor();
    await dialog.getByRole("checkbox", { name: /cluster-wide/ }).check();
    assert.equal(await dialog.getByLabel("Type cert-manager to confirm").count(), 0);
    await dialog.getByRole("button", { name: "Install cert-manager" }).click();
    await dialog.getByText(/response was lost/).waitFor();
    await dialog.getByRole("button", { name: "Refresh plan" }).click();
    await dialog.getByText(/Progress unavailable/).waitFor();
    assert.equal(
      await dialog.getByRole("button", { name: "Open Certificates" }).count(),
      0,
    );
    assert.equal(
      await dialog.getByText(/Unrelated successful installation/).count(),
      0,
    );
    assert.equal(writes, 1);
  });

  test("Marketplace updates show only newer offers and repositories expose signer trust", async (t) => {
    const { page } = await fixture(t);
    const offer = {
      name: "backups",
      description: "Backups",
      manifest: extensionManifest,
      signature: extensionSignature,
      signer: extensionSigner,
    };
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({
        json: {
          ...extensionInventory,
          items: [{ ...extensionCurrent, version: "1.9.0" }],
          offers: ["1.8.0", "1.9.0", "1.10.0"].map((version) => ({
            ...offer,
            version,
          })),
        },
      }),
    );
    await page.goto(base + "/#/marketplace");
    await page.getByRole("button", { name: "Updates", exact: true }).click();
    await page
      .getByRole("button", { name: "Review 1.10.0 of backups" })
      .waitFor();
    assert.equal(
      await page.getByRole("button", { name: /of backups/ }).count(),
      1,
    );
    await page.getByRole("button", { name: "Repositories", exact: true }).click();
    await page.getByText("Offline packages", { exact: true }).waitFor();
    assert.equal(
      await page.getByRole("button", { name: /of backups/ }).count(),
      3,
    );
  });

  test("signed app review checks dependencies on demand and preserves the draft on retry", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.route("**/api/v1/extensions", (route) =>
      route.fulfill({ json: extensionInventory }),
    );
    const requirements = ["Certificate", "Issuer"].map((kind) => ({
      group: "cert-manager.io",
      version: "v1",
      kind,
      resource: kind.toLowerCase() + "s",
      state: "missing",
      controller: "cert-manager",
    }));
    await page.route("**/api/v1/extensions/review", (route) =>
      route.fulfill({
        json: {
          ...extensionPlan,
          action: "install",
          current: undefined,
          candidate: {
            ...extensionCandidate,
            name: "lab-tls",
            permissions: requirements.map((r) => ({
              ...r,
              verb: "list",
              columns: { Ready: "condition.Ready" },
            })),
          },
          dependencies: requirements,
          warnings: [],
        },
      }),
    );
    let checks = 0;
    await page.route("**/api/v1/catalog/cert-manager/plan", (route) => {
      assert.equal(route.request().method(), "GET");
      checks++;
      if (checks === 1)
        return route.fulfill({
          status: 503,
          json: { message: "Discovery unavailable" },
        });
      return route.fulfill({
        json: {
          package: "cert-manager",
          version: "v1.21.3",
          owner: "Flux after Git review",
          state: "review",
          summary: "Review the change in Git.",
          digest: "sha256:fixture",
          checks: [],
          effects: ["Creates cluster-wide webhooks."],
          recovery: [],
          filename: "cert-manager.yaml",
          manifest: "kind: HelmRelease\n",
        },
      });
    });
    await openViewers(page);
    await page.getByRole("button", { name: "Review signed viewer" }).click();
    await chooseSignedFiles(page);
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("button", { name: "Review change" }).click();
    const setup = dialog.getByRole("button", {
      name: "Check cert-manager setup",
    });
    await setup.waitFor({ timeout: 3500 });
    assert.equal(checks, 0);
    await setup.press("Enter");
    await dialog.getByText(/Discovery unavailable/).waitFor();
    await dialog
      .getByRole("button", { name: "Check again", exact: true })
      .click();
    await dialog
      .getByRole("button", { name: "Download GitOps manifest" })
      .waitFor();
    assert.equal(checks, 2);
    assert.equal(await page.getByRole("dialog").count(), 1);
    assert.equal(
      await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth),
      true,
    );
    if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_VIEWERS_SCREENSHOT_DIR,
          "dependency-review.png",
        ),
      });
  });
}
