import { test } from "node:test";
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("Activity links verified recovery to the interrupted installation without reporting a failure", async (t) => {
    const { page } = await fixture(t);
    const events = [
      ["Marketplace installation reconciled: ready", 200],
      ["Marketplace installation unknown", 502],
      ["Marketplace installation started", 202],
    ];
    await page.route("**/api/v1/activity?limit=100", (route) =>
      route.fulfill({
        json: {
          items: events.map(([action, status], i) => ({
            namespace: "cert-manager",
            resource: "cert-manager",
            actor: "local",
            requestId: "same-operation",
            action,
            status,
            time: `2026-12-12T05:00:0${3 - i}Z`,
          })),
        },
      }),
    );
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base + "/#/activity");
    const list = page.locator(".activity-list");
    await list
      .getByText("Installation verified after interruption", { exact: true })
      .waitFor({ timeout: 4000 });
    assert.equal(await list.getByText("Failed", { exact: true }).count(), 0);
    assert.equal(await list.getByText("Interrupted", { exact: true }).count(), 1);
    await page.getByLabel("Filter outcome").selectOption("Succeeded");
    assert.equal(await list.getByRole("listitem").count(), 1);
    await list.getByText("Request details").click();
    await list.getByText("same-operation", { exact: true }).waitFor();
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      true,
    );
    if (process.env.DESK_VIEWERS_SCREENSHOT_DIR)
      await page.screenshot({
        animations: "disabled",
        path: resolve(
          process.env.DESK_VIEWERS_SCREENSHOT_DIR,
          "recovered-activity.png",
        ),
      });
  });

  test("activity distinguishes accepted and rejected requests and respects namespace filters", async (t) => {
    const { page } = await fixture(t);
    const row = {
      time: "2026-12-03T00:00:00Z",
      actor: "operator",
      resource: "guest",
      action: "POST /api/v1/namespaces/{ns}/vms/{name}/start",
      namespace: "lab",
      requestId: "request-1",
      status: 202,
    };
    await page.route("**/api/v1/activity?limit=100&namespace=lab", (r) =>
      r.fulfill({
        json: {
          items: [
            row,
            { ...row, status: 403, requestId: "request-2" },
            {
              ...row,
              namespace: "other",
              resource: "vms/other",
              requestId: "request-3",
            },
          ],
        },
      }),
    );
    await page.goto(base + "/#/activity?namespace=lab");
    await page.getByRole("list").getByText("Accepted", { exact: true }).waitFor();
    await page.getByRole("list").getByText("Denied", { exact: true }).waitFor();
    assert.equal(await page.getByRole("listitem").count(), 2);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByLabel("Filter outcome").selectOption("Denied");
    await page.getByText("Start VM", { exact: true }).waitFor();
    await page.getByText("Request details").click();
    await page.getByText("request-2", { exact: true }).waitFor();
    await page.getByText(row.action, { exact: true }).waitFor();
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      ),
      true,
    );
    await page.getByLabel("Search activity").fill("request-1");
    await page.getByText("No requests match these filters.").waitFor();
  });

  test("activity keeps unclassified operations accurate and the original route searchable", async (t) => {
    const { page } = await fixture(t);
    const action = "POST /api/v1/managed-namespaces";
    await page.route("**/api/v1/activity?limit=100", (r) =>
      r.fulfill({
        json: {
          items: [
            {
              time: "2026-12-03T00:00:00Z",
              actor: "operator",
              resource: "lab",
              action,
              requestId: "id-1",
              status: 403,
            },
          ],
        },
      }),
    );
    await page.goto(base + "/#/activity");
    await page.getByLabel("Search activity").fill(action);
    await page.getByText("Namespace request", { exact: true }).waitFor();
    assert.equal(
      await page.getByText(action, { exact: true }).isVisible(),
      false,
    );
    await page.getByText("Request details").click();
    await page.getByText(action, { exact: true }).waitFor();
  });

  test("Activity distinguishes a viewer review from activation and exposes the read change", async (t) => {
    const { page } = await fixture(t);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.route("**/api/v1/activity?limit=100", (route) =>
      route.fulfill({
        json: {
          items: [
            {
              time: "2026-12-05T00:00:00Z",
              actor: "operator",
              namespace: "",
              resource: "flux-sources",
              action: "POST /api/v1/extensions/review",
              requestId: "review-1",
              status: 200,
              extension: {
                action: "remove",
                signer: "a".repeat(64),
                baseRevision: "b".repeat(64),
                targetRevision: "c".repeat(64),
                current: {
                  name: "flux-sources",
                  version: "1.1.0",
                  digest: "d".repeat(64),
                  enabled: true,
                  verified: true,
                  permissions: [
                    {
                      verb: "list",
                      group: "source.toolkit.fluxcd.io",
                      version: "v1",
                      resource: "gitrepositories",
                      columns: { Ready: "condition.Ready" },
                    },
                  ],
                },
              },
            },
          ],
        },
      }),
    );
    await page.goto(base + "/#/activity");
    await page.getByText("Request details").click();
    assert.equal(await page.getByText("Viewer change review").count(), 1);
    await page.getByText(/gitrepositories.source.toolkit.fluxcd.io/).waitFor();
    await page.getByText(/condition.Ready/).waitFor();
    const details = page.locator(".activity-list details[open]");
    assert.ok(
      await details.evaluate(
        (el) => el.clientWidth > 0.8 * el.parentElement.clientWidth,
      ),
    );
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      true,
    );
  });
}
