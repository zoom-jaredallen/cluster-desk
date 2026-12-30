import { test } from "node:test";
import assert from "node:assert/strict";
import { access } from "../fixtures/access.mjs";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";
import { checkViewport } from "../fixtures/viewport.mjs";

export default function register() {
  test("custom-resources handles partial discovery, 500 instances and identity changes", async t => {
    const { page } = await fixture(t);
    await access(page, "viewer");
    const descriptor = {
      typeId: "type-a", group: "garden.example.test", kind: "Widget", resource: "widgets",
      versions: ["v1", "v1beta1"], preferredVersion: "v1", scope: "Namespaced",
      confirmed: true, conditions: true, viewer: "custom-widget",
    };
    let expired = false, replaced = false;
    const reads = [];
    await page.route("**/operations/custom-resource-types?*", route => {
      reads.push("discovery");
      return route.fulfill({ json: { items: [descriptor], warnings: ["One API is unavailable."] } });
    });
    await page.route("**/namespaces/lab/custom-resources/**", route => {
      const { pathname, searchParams } = new URL(route.request().url());
      const version = searchParams.get("version");
      const item = index => ({
        name: "relay-" + String(index).padStart(3, "0"), uid: "uid-" + index, version,
        createdAt: "2026-01-01T00:00:00Z",
        conditions: [{ type: "Ready", status: "False", transitionTime: "2026-01-02T00:00:00Z" }],
      });
      if (pathname.endsWith("/relay-499")) {
        reads.push("detail");
        assert.equal(searchParams.get("uid"), "uid-499");
        return replaced ? route.fulfill({ status: 409, json: { message: "Resource replaced." } })
          : route.fulfill({ json: { item: item(499) } });
      }
      const start = Number(searchParams.get("cursor"));
      reads.push(version + "/" + start);
      if (expired && start) return route.fulfill({ status: 410, json: { message: "Continuation expired." } });
      return route.fulfill({ json: {
        items: Array.from({ length: 100 }, (_, i) => item(start + i)),
        total: 500, nextCursor: start < 400 ? String(start + 100) : undefined,
      } });
    });
    const row = name => page.getByRole("button", { name, exact: true });
    const search = page.getByLabel("Search instances", { exact: true });
    await page.goto(base + "/#/custom-resources?namespace=lab");
    await row("relay-000").waitFor();
    await page.getByText("One API is unavailable.").waitFor();
    assert.deepEqual(reads, ["discovery", "v1/0"]);
    assert.match(await page.getByRole("link", { name: "Open custom-widget" }).getAttribute("href"), /module\/custom-widget/);
    await search.fill("relay-499");
    const target = row("relay-499");
    await target.waitFor();
    assert.equal(reads.length, 6);
    await target.press("Enter");
    const inspector = page.getByRole("region", { name: "Instance details" });
    await inspector.getByText("Not ready", { exact: true }).waitFor();
    assert.equal(await inspector.getByText("Ready · False").count(), 0, "Readiness appears once");
    await inspector.getByText(/Last transition/).waitFor();
    if (process.env.DESK_SCREENSHOTS) await page.screenshot({path: process.env.DESK_SCREENSHOTS + "/resources.png"});
    await page.keyboard.press("Escape");
    await page.waitForFunction(() => document.activeElement?.textContent === "relay-499");
    await page.setViewportSize({ width: 390, height: 844 });
    await target.click();
    await inspector.getByText("Not ready", { exact: true }).waitFor();
    await checkViewport(page);
    await row("Back to instances").click();
    replaced = true;
    await target.click();
    await page.getByText("Selection cleared").waitFor();
    await target.waitFor();
    await page.getByLabel("Version", { exact: true }).selectOption("v1beta1");
    await row("relay-000").waitFor();
    expired = true;
    await search.fill("relay-499");
    await page.getByText("Showing previously loaded instances.").waitFor();
    expired = false;
    await row("Return to first page").click();
    await row("relay-000").waitFor();
    descriptor.versions = ["v1"];
    const beforeRefresh = reads.length;
    await row("Refresh discovery").click();
    await page.getByText(/previous definition or version is no longer available/).waitFor();
    await row("relay-000").waitFor();
    assert.deepEqual(reads.slice(beforeRefresh), ["discovery", "v1/0"]);
    await page.goto(base + "/#/dashboard");
    await page.locator(".custom-resources").waitFor({ state: "detached" });
    const count = reads.length;
    await page.waitForTimeout(250);
    assert.equal(reads.length, count);
  });
}
