import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import assert from "node:assert/strict";
import { test } from "node:test";

const button = (ui, name) => ui.getByRole("button", { name, exact: true });

function deliveryRegressionTests({ fixture, base }) {
  async function open(t, width, colorScheme) {
    const { page } = await fixture(t, { touch: width === 320 });
    await page.setViewportSize({ width, height: width === 320 ? 720 : 900 });
    await page.emulateMedia({ colorScheme });
    const reply = (path, json) => page.route("**/api/v1/" + path, route => route.fulfill({ json }));
    await reply("session", {
      mode: "managed", authenticated: true, role: "administrator", writable: true,
      writeNamespaces: ["lab"], fluxReconcile: true,
    });
    await reply("capabilities*", { modules: ["gitops", "workloads"], features: ["gitops", "workloads"] });
    return { page, reply };
  }

  for (const width of [320, 1440]) for (const theme of ["light", "dark"]) {
    test(`CD-BUG-0018 closing a submitted Flux request refreshes live status at ${width} ${theme}`, async t => {
      const { page } = await open(t, width, theme);
      const submitted = Promise.withResolvers();
      const release = Promise.withResolvers();
      const stamp = "2026-12-27T05:01:00Z";
      let writes = 0;
      await page.route("**/delivery/Kustomization/lab-apps**", async route => {
        if (route.request().method() === "GET") return route.fulfill({ json: {
          remote: false, item: { name: "lab-apps", namespace: "lab", kind: "Kustomization",
            uid: "qa-flux", resourceVersion: writes ? "12" : "11", health: "ready", generation: 1 },
          dependencies: [], dependenciesTruncated: false, reconcileAllowed: !writes,
          requestState: writes ? "pending" : "none", requestedAt: writes ? stamp : undefined,
        } });
        const body = route.request().postDataJSON();
        if (!body.confirm) return route.fulfill({ json: {
          state: "review", token: "a".repeat(64), requestedAt: stamp, expires: Math.floor(Date.now() / 1000) + 90,
        } });
        writes++;
        submitted.resolve();
        await release.promise;
        await route.fulfill({ status: 202, json: { state: "accepted", requestedAt: stamp } }).catch(async error => {
          if (!await route.request().failure()) throw error;
        });
      });
      try {
        await page.goto(base() + "/#/gitops?namespace=lab&scope=lab&kind=Kustomization&name=lab-apps&uid=qa-flux");
        await page.getByText("No active manual request", { exact: true }).waitFor();
        await button(page, "Review reconcile").click();
        const dialog = page.getByRole("dialog");
        await button(dialog, "Run admission review").click();
        await dialog.getByLabel("Type lab-apps to confirm").fill("lab-apps");
        await button(dialog, "Request reconciliation").click();
        await submitted.promise;
        await button(dialog, "Cancel").click();
        await dialog.waitFor({ state: "hidden" });
        await page.getByText("Pending controller acknowledgement", { exact: true }).waitFor({ timeout: 3000 });
        assert.equal(await button(page, "Review reconcile").count(), 0);
        assert.equal(writes, 1);
      } finally {
        release.resolve();
      }
    });
  }
}

export default function register() {
  deliveryRegressionTests({ fixture, base: () => base });
}
